// Design: docs/architecture/fleet-config.md -- first start of a managed client

//go:build ze_core

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/managed"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/pki"
	resolveDNS "github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	bootClient       = "edge-01"
	bootToken        = "edge-01-secret-of-at-least-32-chars"
	bootConfig       = "bgp { router-id 192.0.2.1; }\n"
	bootRootValidity = 48 * time.Hour
)

// bootStore creates an empty live store for one test.
func bootStore(t *testing.T) storage.Storage {
	t.Helper()
	store, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test cleanup
	return store
}

func writeKey(t *testing.T, store storage.Storage, key, value string) {
	t.Helper()
	if err := store.WriteKey(key, []byte(value)); err != nil {
		t.Fatalf("write %s: %v", key, err)
	}
}

// bootHub starts a real managed server that issues its certificate from a
// fresh authority and serves bootConfig to bootClient. It returns the hub's
// address and its authority.
func bootHub(t *testing.T) (string, *pki.Root) {
	t.Helper()
	return bootHubReading(t, func(string) ([]byte, error) { return []byte(bootConfig), nil })
}

// bootHubReading is bootHub whose answer to a config-fetch is what
// readConfig returns, when it returns.
func bootHubReading(t *testing.T, readConfig func(string) ([]byte, error)) (string, *pki.Root) {
	t.Helper()
	root, err := pki.LoadOrGenerateRootFor(bootStore(t), bootRootValidity)
	if err != nil {
		t.Fatalf("hub authority: %v", err)
	}
	srv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority:  root,
		Listeners:  []managedhub.ManagedListener{{Addr: "127.0.0.1:0", Clients: map[string]string{bootClient: bootToken}}},
		ReadConfig: readConfig,
	})
	if err != nil {
		t.Fatalf("NewManagedServer: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(srv.Stop)
	return srv.Addrs()[0].String(), root
}

// TestManagedBootstrapReadsWhatInitStored: the first start takes the hub
// address, the client name and the secret from the keys ze init --managed
// wrote, with no flag and no environment.
func TestManagedBootstrapReadsWhatInitStored(t *testing.T) {
	store := bootStore(t)
	writeKey(t, store, zefs.KeyManagedHubAddress.Pattern, "10.0.0.1:1791")
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	writeKey(t, store, zefs.KeyManagedHubToken.Pattern, bootToken)

	boot, err := readManagedBootstrap(store)
	if err != nil {
		t.Fatalf("readManagedBootstrap: %v", err)
	}
	if boot.server != "10.0.0.1:1791" || boot.name != bootClient || boot.token != bootToken {
		t.Errorf("bootstrap = %+v", boot)
	}
	if missing := boot.missing(); missing != nil {
		t.Errorf("a complete bootstrap reports something missing: %v", missing)
	}
	if boot.root != nil || boot.firstUse {
		t.Errorf("no trust was stored, got root=%v firstUse=%v", boot.root != nil, boot.firstUse)
	}
}

// TestManagedBootstrapFlagsWin: --server, --name and --token replace what the
// store holds, each alone.
func TestManagedBootstrapFlagsWin(t *testing.T) {
	store := bootStore(t)
	writeKey(t, store, zefs.KeyManagedHubAddress.Pattern, "10.0.0.1:1791")
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	writeKey(t, store, zefs.KeyManagedHubToken.Pattern, bootToken)
	setManagedOverride(t, "ze.managed.server", "192.0.2.9:1799")

	boot, err := readManagedBootstrap(store)
	if err != nil {
		t.Fatalf("readManagedBootstrap: %v", err)
	}
	if boot.server != "192.0.2.9:1799" || boot.name != bootClient || boot.token != bootToken {
		t.Errorf("bootstrap = %+v", boot)
	}
}

// TestManagedBootstrapNamesWhatIsMissing: a first start that cannot connect
// names the value it lacks and the command that gives it, one at a time.
func TestManagedBootstrapNamesWhatIsMissing(t *testing.T) {
	for _, tc := range []struct {
		name string
		boot managedBootstrap
		fix  string
	}{
		{"no hub", managedBootstrap{name: bootClient, token: bootToken}, "--server"},
		{"no name", managedBootstrap{server: "10.0.0.1:1791", token: bootToken}, "--name"},
		{"no secret", managedBootstrap{server: "10.0.0.1:1791", name: bootClient}, "--token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			missing := tc.boot.missing()
			if missing == nil {
				t.Fatal("an incomplete bootstrap reports nothing missing")
			}
			if !strings.Contains(missing.Error(), tc.fix) {
				t.Errorf("%q does not name %s", missing.Error(), tc.fix)
			}
		})
	}
}

// TestManagedBootstrapTrust: a stored root is the anchor and first use is
// then not asked for, whatever the trust key says; with no root the trust key
// decides.
func TestManagedBootstrapTrust(t *testing.T) {
	_, root := bootHub(t)

	t.Run("stored root", func(t *testing.T) {
		store := bootStore(t)
		writeKey(t, store, zefs.KeyManagedHubCA.Pattern, string(root.CertificatePEM()))
		writeKey(t, store, zefs.KeyManagedHubTrust.Pattern, zefs.ManagedHubTrustFirstUse)
		boot, err := readManagedBootstrap(store)
		if err != nil {
			t.Fatalf("readManagedBootstrap: %v", err)
		}
		if boot.root == nil || boot.firstUse {
			t.Errorf("root=%v firstUse=%v, want the stored root and no first use", boot.root != nil, boot.firstUse)
		}
	})
	t.Run("first use", func(t *testing.T) {
		store := bootStore(t)
		writeKey(t, store, zefs.KeyManagedHubTrust.Pattern, zefs.ManagedHubTrustFirstUse)
		boot, err := readManagedBootstrap(store)
		if err != nil {
			t.Fatalf("readManagedBootstrap: %v", err)
		}
		if boot.root != nil || !boot.firstUse {
			t.Errorf("root=%v firstUse=%v, want first use", boot.root != nil, boot.firstUse)
		}
	})
	t.Run("a root that is not a certificate", func(t *testing.T) {
		store := bootStore(t)
		writeKey(t, store, zefs.KeyManagedHubCA.Pattern, "not a certificate")
		if _, err := readManagedBootstrap(store); err == nil {
			t.Error("an unreadable stored root was accepted")
		}
	})
}

// TestFirstStartAgainstAHubWithItsOwnAuthority is the first start, end to
// end against a real hub that serves a certificate from its own authority.
//
// Method, four first starts against the same hub:
//   - with the hub's root stored (ze init --hub-ca): the config is fetched and
//     nothing is kept, because nothing was learned;
//   - with ANOTHER authority's root stored: refused, which is the impostor
//     case, and the control for the first;
//   - with first use asked for: the config is fetched and the authority kept
//     is the hub's own root, byte for byte;
//   - with neither: refused, because the system pool does not know the hub.
func TestFirstStartAgainstAHubWithItsOwnAuthority(t *testing.T) {
	addr, root := bootHub(t)
	_, other := bootHub(t)
	boot := managedBootstrap{server: addr, name: bootClient, token: bootToken}

	t.Run("stored root", func(t *testing.T) {
		with := boot
		with.root = root.Certificate()
		data, kept, err := fetchInitialConfig(with)
		if err != nil {
			t.Fatalf("fetchInitialConfig: %v", err)
		}
		if string(data) != bootConfig {
			t.Errorf("config = %q", data)
		}
		if kept != nil {
			t.Error("a connection anchored on a stored root kept an authority")
		}
	})
	t.Run("another authority's root", func(t *testing.T) {
		with := boot
		with.root = other.Certificate()
		if _, _, err := fetchInitialConfig(with); err == nil {
			t.Fatal("a hub the stored root did not issue was accepted")
		}
	})
	t.Run("first use", func(t *testing.T) {
		with := boot
		with.firstUse = true
		data, kept, err := fetchInitialConfig(with)
		if err != nil {
			t.Fatalf("fetchInitialConfig: %v", err)
		}
		if string(data) != bootConfig {
			t.Errorf("config = %q", data)
		}
		if kept == nil {
			t.Fatal("first use kept no authority")
		}
		if !kept.Equal(root.Certificate()) {
			t.Errorf("first use kept %q, want the hub's root %q", kept.Subject, root.Certificate().Subject)
		}
	})
	t.Run("no trust", func(t *testing.T) {
		if _, _, err := fetchInitialConfig(boot); err == nil {
			t.Fatal("a hub with its own authority was accepted with no root and no first use")
		}
	})
}

// TestFirstBootFetchOutlivesConnectTimeout proves that at first boot
// ze.managed.connect.timeout bounds reaching the hub and not the fetch: a hub
// that authenticates the client at once and answers its config-fetch only
// after more than the connect bound gives the client its configuration.
//
// VALIDATES: OD-6 and AC-6 at first boot. fetchInitialConfig answers the hub's
// configuration when its answer comes later than the connect bound, and well
// within the fetch's own bound (managed configFetchTimeout).
// PREVENTS: a first boot that can never fetch a configuration the hub takes
// longer than 5 seconds to send, a large one on an ordinary link.
//
// MUTATION: bound the context of managed.FetchConfig in fetchInitialConfig with
// ze.managed.connect.timeout: the fetch fails on the connect deadline.
func TestFirstBootFetchOutlivesConnectTimeout(t *testing.T) {
	const connectBound = 500 * time.Millisecond
	if err := env.Set("ze.managed.connect.timeout", connectBound.String()); err != nil {
		t.Fatalf("set ze.managed.connect.timeout: %v", err)
	}
	t.Cleanup(func() {
		if err := env.Set("ze.managed.connect.timeout", ""); err != nil {
			t.Errorf("clear ze.managed.connect.timeout: %v", err)
		}
	})
	addr, root := bootHubReading(t, func(string) ([]byte, error) {
		// The hub's answer comes three connect bounds after the fetch: the
		// scenario is a hub slower than the connect bound, not a wait for state.
		time.Sleep(3 * connectBound)
		return []byte(bootConfig), nil
	})
	boot := managedBootstrap{server: addr, name: bootClient, token: bootToken, root: root.Certificate()}

	data, kept, err := fetchInitialConfig(boot)
	if err != nil {
		t.Fatalf("a first fetch answered after the connect bound failed: %v", err)
	}
	if string(data) != bootConfig {
		t.Errorf("config = %q, want %q", data, bootConfig)
	}
	if kept != nil {
		t.Error("a connection anchored on a stored root kept an authority")
	}
}

// TestKeptHubRootAnchorsTheNextConnection: the authority a first-use
// connection kept is stored, read back as the client's hub root, and
// authenticates the hub on a connection that asks for no first use. A
// different hub is then refused against it: first use happens once.
func TestKeptHubRootAnchorsTheNextConnection(t *testing.T) {
	addr, _ := bootHub(t)
	otherAddr, _ := bootHub(t)
	store := bootStore(t)
	boot := managedBootstrap{server: addr, name: bootClient, token: bootToken, firstUse: true}

	_, kept, err := fetchInitialConfig(boot)
	if err != nil {
		t.Fatalf("first use: %v", err)
	}
	if err := keepHubRoot(store, kept); err != nil {
		t.Fatalf("keepHubRoot: %v", err)
	}

	stored := storedHubRoot(store)
	if stored == nil {
		t.Fatal("the kept authority is not in the store")
	}
	block, _ := pem.Decode(mustRead(t, store, zefs.KeyManagedHubCA.Pattern))
	if block == nil {
		t.Fatal("the stored authority is not PEM")
	}
	if _, parseErr := x509.ParseCertificate(block.Bytes); parseErr != nil {
		t.Fatalf("the stored authority is not a certificate: %v", parseErr)
	}

	again, err := readManagedBootstrap(store)
	if err != nil {
		t.Fatalf("readManagedBootstrap: %v", err)
	}
	if again.firstUse {
		t.Error("a client holding a root still asks for first use")
	}
	next := managedBootstrap{server: addr, name: bootClient, token: bootToken, root: stored}
	if _, _, fetchErr := fetchInitialConfig(next); fetchErr != nil {
		t.Errorf("the kept authority does not authenticate its own hub: %v", fetchErr)
	}
	next.server = otherAddr
	if _, _, fetchErr := fetchInitialConfig(next); fetchErr == nil {
		t.Error("a second hub was accepted against the authority kept from the first")
	}
}

func mustRead(t *testing.T, store storage.Storage, key string) []byte {
	t.Helper()
	data, err := store.ReadFile(key)
	if err != nil {
		t.Fatalf("read %s: %v", key, err)
	}
	return data
}

// TestFirstUseRefusesAHubThatPresentsNoAuthority: first use keeps an
// authority, so a hub that presents its certificate alone gives nothing to
// keep and is refused, before the secret is sent.
func TestFirstUseRefusesAHubThatPresentsNoAuthority(t *testing.T) {
	root, err := pki.LoadOrGenerateRootFor(bootStore(t), bootRootValidity)
	if err != nil {
		t.Fatalf("authority: %v", err)
	}
	leaf, err := root.IssueLeaf("ze-managed-hub", []string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("IssueLeaf: %v", err)
	}
	parsed, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatalf("parse leaf: %v", err)
	}

	conf, kept := managed.FirstUseTLSConfig("127.0.0.1:1791")
	state := tlsStateWith(parsed)
	if verifyErr := conf.VerifyConnection(state); !errors.Is(verifyErr, managed.ErrHubPresentedNoAuthority) {
		t.Errorf("err = %v, want managed.ErrHubPresentedNoAuthority", verifyErr)
	}
	if kept() != nil {
		t.Error("an authority was kept from a refused handshake")
	}
}

// tlsStateWith is the connection state of a hub that presented chain.
func tlsStateWith(chain ...*x509.Certificate) tls.ConnectionState {
	return tls.ConnectionState{PeerCertificates: chain}
}

// TestBaselineWrittenOnFirstStart proves that the first start records the
// device's baseline: it fetches the configuration from a real hub as the first
// start does and caches it with the function the first start calls.
//
// VALIDATES: AC-2. meta/managed/base-version holds the hash of the cached
// configuration, read back from the store, before any managed client runs.
// PREVENTS: a device whose first reconnect finds no baseline, or one taken
// from the fetched bytes and never checked against what the store holds.
//
// MUTATION: drop RecordActiveAsBaseline from cacheFirstConfig and this fails:
// the baseline is not recorded.
func TestBaselineWrittenOnFirstStart(t *testing.T) {
	addr, root := bootHub(t)
	store := bootStore(t)
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	fetched, _, err := fetchInitialConfig(managedBootstrap{server: addr, name: bootClient, token: bootToken, root: root.Certificate()})
	if err != nil {
		t.Fatalf("fetchInitialConfig: %v", err)
	}

	if cacheErr := cacheFirstConfig(store, bootClient+".conf", fetched); cacheErr != nil {
		t.Fatalf("cacheFirstConfig: %v", cacheErr)
	}

	baseline, err := managed.BaselineVersion(store)
	if err != nil {
		t.Fatalf("BaselineVersion: %v", err)
	}
	if !baseline.Recorded() {
		t.Fatal("the first start recorded no baseline")
	}
	active, err := managed.ActiveVersion(store)
	if err != nil {
		t.Fatalf("ActiveVersion: %v", err)
	}
	if baseline != active {
		t.Errorf("baseline %q is not the hash of the active configuration %q", baseline.Hash(), active.Hash())
	}
	if want := fleet.VersionHash([]byte(bootConfig)); baseline.Hash() != want {
		t.Errorf("baseline %q, want the hash of the hub's configuration %q", baseline.Hash(), want)
	}
}

// TestBaselineStableAcrossRestart proves that a device nobody changed is not
// diverged after a restart: it caches a first configuration, lets the boot
// record version it as a stored-source daemon does (storage.EnsureActiveVersion),
// closes the store, opens it again and compares the two hashes.
//
// VALIDATES: A-1 and AC-3. The hash of the active configuration equals the
// baseline in the reopened store, and the start path gives the managed client
// it builds from that store its baseline access, so the client compares the
// two and applies what its hub sends.
// PREVENTS: a device that holds after every restart.
func TestBaselineStableAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	configName := bootClient + ".conf"
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	if cacheErr := cacheFirstConfig(store, configName, []byte(managedClientConfigText)); cacheErr != nil {
		t.Fatalf("cacheFirstConfig: %v", cacheErr)
	}
	booted, err := storage.ReadActiveConfig(store, configName)
	if err != nil {
		t.Fatalf("ReadActiveConfig: %v", err)
	}
	if _, _, ensureErr := storage.EnsureActiveVersion(store, configName, booted, time.Now()); ensureErr != nil {
		t.Fatalf("EnsureActiveVersion: %v", ensureErr)
	}
	if closeErr := store.Close(); closeErr != nil {
		t.Fatalf("close store: %v", closeErr)
	}

	reopened, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { reopened.Close() }) //nolint:errcheck // test cleanup

	active, err := managed.ActiveVersion(reopened)
	if err != nil {
		t.Fatalf("ActiveVersion: %v", err)
	}
	baseline, err := managed.BaselineVersion(reopened)
	if err != nil {
		t.Fatalf("BaselineVersion: %v", err)
	}
	if !baseline.Recorded() {
		t.Fatal("the baseline did not survive the restart")
	}
	if managed.Diverged(active, baseline) {
		t.Errorf("an unchanged device is diverged after a restart: active %q, baseline %q", active.Hash(), baseline.Hash())
	}
	clientCfg, err := extractManagedClientConfig(reopened, configName)
	if err != nil {
		t.Fatalf("the start path built no managed client from a configuration that names a hub: %v", err)
	}
	if clientCfg.Baseline == nil {
		t.Error("the start path built a managed client with no baseline access, so it would not hold")
	}
	if clientCfg.Chain == nil {
		t.Error("the start path built a managed client with no chain access")
	}
}

// chainBootHub starts a minimal TLS 1.3 hub answering one request handler per
// admitted session and returns its address and CA root.
func chainBootHub(t *testing.T, onFetch func(fleet.ConfigFetchRequest) fleet.ConfigFetchResponse, onUnexpected func(method string)) (string, *pki.Root) {
	t.Helper()
	root, err := pki.LoadOrGenerateRootFor(bootStore(t), bootRootValidity)
	if err != nil {
		t.Fatalf("hub authority: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, issueErr := root.IssueLeaf("ze-managed-hub", []string{"127.0.0.1"})
			return &cert, issueErr
		},
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func() {
				defer conn.Close() //nolint:errcheck // test cleanup
				if _, readErr := readAuthLine(conn, 512); readErr != nil {
					return
				}
				if _, writeErr := conn.Write([]byte("#0 ok\n")); writeErr != nil {
					return
				}
				rc := rpc.NewConn(conn, conn)
				for {
					req, reqErr := rc.ReadRequest(context.Background())
					if reqErr != nil {
						return
					}
					if req.Method != fleet.VerbConfigFetch {
						if onUnexpected != nil {
							onUnexpected(req.Method)
						}
						_ = rc.SendOK(context.Background(), req.ID)
						continue
					}
					var fetchReq fleet.ConfigFetchRequest
					if jsonErr := json.Unmarshal(req.Params, &fetchReq); jsonErr != nil {
						return
					}
					_ = rc.SendResult(context.Background(), req.ID, onFetch(fetchReq))
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
	})
	return ln.Addr().String(), root
}

// failingWriteStore wraps storage.Storage and fails WriteFile to prove a failed
// bootstrap cache persists neither baseline nor chain anchor.
type failingWriteStore struct {
	storage.Storage
}

func (f failingWriteStore) WriteFile(string, []byte, fs.FileMode) error {
	return errors.New("simulated write failure")
}

// TestFirstBootPersistsInitialChainAnchor proves AC-3:
//   - fetchInitialConfig verifies Version and ChainHash == FoldFull(data)
//     before closing the bootstrap connection and sends no bootstrap config-ack.
//   - cacheFirstConfig persists both meta/managed/base-version and
//     meta/managed/chain-state = {V1, FoldFull(B)}, and persists neither if
//     caching fails.
//   - On the first steady-state connection, the client sends V1 and FoldFull(B),
//     converges on Status=="current" with matching ChainHash, and sends no ack.
//
// VALIDATES: spec-fleet-10 AC-3 (first-boot anchor verification, persistence,
// failure atomicity, and steady-state current convergence without ack).
// PREVENTS: first boot dropping the initial chain anchor or accepting corrupt
// bootstrap bytes without verifying Version and FoldFull.
func TestFirstBootPersistsInitialChainAnchor(t *testing.T) {
	v1Bytes := []byte(managedClientConfigText)
	v1 := fleet.VersionHash(v1Bytes)
	c1 := fleet.FoldFull(v1Bytes)

	t.Run("rejects mismatched version and chain hash before returning", func(t *testing.T) {
		badVerAddr, badVerRoot := chainBootHub(t, func(fleet.ConfigFetchRequest) fleet.ConfigFetchResponse {
			return fleet.ConfigFetchResponse{
				Version:   "0000000000000000",
				Config:    base64.StdEncoding.EncodeToString(v1Bytes),
				ChainHash: c1,
			}
		}, nil)
		_, _, err := fetchInitialConfig(managedBootstrap{server: badVerAddr, name: bootClient, token: bootToken, root: badVerRoot.Certificate()})
		if err == nil || !strings.Contains(err.Error(), "version mismatch") {
			t.Fatalf("expected version mismatch error, got %v", err)
		}

		badChainAddr, badChainRoot := chainBootHub(t, func(fleet.ConfigFetchRequest) fleet.ConfigFetchResponse {
			return fleet.ConfigFetchResponse{
				Version:   v1,
				Config:    base64.StdEncoding.EncodeToString(v1Bytes),
				ChainHash: strings.Repeat("a", fleet.ChainHashLen),
			}
		}, nil)
		_, _, err = fetchInitialConfig(managedBootstrap{server: badChainAddr, name: bootClient, token: bootToken, root: badChainRoot.Certificate()})
		if err == nil || !strings.Contains(err.Error(), "chain hash mismatch") {
			t.Fatalf("expected chain hash mismatch error, got %v", err)
		}
	})

	t.Run("cache failure persists neither baseline nor chain anchor", func(t *testing.T) {
		store := bootStore(t)
		writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
		if err := cacheFirstConfig(failingWriteStore{Storage: store}, bootClient+".conf", v1Bytes); err == nil {
			t.Fatal("expected cacheFirstConfig to fail on WriteFile error")
		}
		baseline, err := managed.BaselineVersion(store)
		if err != nil {
			t.Fatalf("BaselineVersion: %v", err)
		}
		if baseline.Recorded() {
			t.Error("baseline was persisted despite cache write failure")
		}
		_, present, err := managed.NewChainAccess(store).Read()
		if err != nil {
			t.Fatalf("NewChainAccess.Read: %v", err)
		}
		if present {
			t.Error("chain state was persisted despite cache write failure")
		}
	})

	t.Run("first boot caches anchor and steady-state current converges with no ack", func(t *testing.T) {
		var unexpectedRPC atomic.Int32
		var steadyFetch atomic.Pointer[fleet.ConfigFetchRequest]
		steadySeen := make(chan struct{}, 1)

		addr, root := chainBootHub(t, func(req fleet.ConfigFetchRequest) fleet.ConfigFetchResponse {
			if req.Version == "" {
				return fleet.ConfigFetchResponse{
					Mode:      fleet.FetchModeFull,
					Version:   v1,
					Config:    base64.StdEncoding.EncodeToString(v1Bytes),
					ChainHash: c1,
				}
			}
			copied := req
			steadyFetch.Store(&copied)
			select {
			case steadySeen <- struct{}{}:
			default:
			}
			return fleet.ConfigFetchResponse{
				Status:    "current",
				ChainHash: c1,
			}
		}, func(method string) {
			if method == fleet.VerbConfigAck {
				unexpectedRPC.Add(1)
			}
		})

		fetched, _, err := fetchInitialConfig(managedBootstrap{
			server: addr,
			name:   bootClient,
			token:  bootToken,
			root:   root.Certificate(),
		})
		if err != nil {
			t.Fatalf("fetchInitialConfig: %v", err)
		}
		if !bytes.Equal(fetched, v1Bytes) {
			t.Fatalf("fetched config bytes differ from hub bytes")
		}
		if unexpectedRPC.Load() != 0 {
			t.Fatalf("bootstrap connection sent %d unexpected config-ack RPCs", unexpectedRPC.Load())
		}

		store := bootStore(t)
		configName := bootClient + ".conf"
		writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
		writeKey(t, store, zefs.KeyInstanceManaged.Pattern, "true\n")
		if err := cacheFirstConfig(store, configName, fetched); err != nil {
			t.Fatalf("cacheFirstConfig: %v", err)
		}

		st, present, err := managed.NewChainAccess(store).Read()
		if err != nil {
			t.Fatalf("NewChainAccess.Read: %v", err)
		}
		if !present {
			t.Fatal("cacheFirstConfig did not persist meta/managed/chain-state")
		}
		if st.Version != v1 || st.Chain != c1 {
			t.Fatalf("chain state = %+v, want {Version:%s Chain:%s}", st, v1, c1)
		}

		clientCfg, err := extractManagedClientConfig(store, configName)
		if err != nil {
			t.Fatalf("extractManagedClientConfig: %v", err)
		}
		clientCfg.Server = addr
		clientCfg.SourceAddress = "auto"
		clientCfg.Token = bootToken
		clientCfg.CA = ""
		clientCfg.HubRoot = root.Certificate()
		inSync := make(chan managed.ChainStatus, 4)
		clientCfg.OnChainState = func(cs managed.ChainStatus) {
			if cs.ChainState == managed.ChainStateInSync {
				select {
				case inSync <- cs:
				default:
				}
			}
		}

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			managed.RunManagedClient(ctx, clientCfg)
		}()
		t.Cleanup(func() {
			cancel()
			<-done
		})

		select {
		case <-steadySeen:
		case <-time.After(5 * time.Second):
			t.Fatal("steady-state client did not fetch from hub")
		}
		select {
		case cs := <-inSync:
			if cs.ChainHash != c1 {
				t.Fatalf("in-sync chain hash = %s, want %s", cs.ChainHash, c1)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("steady-state client did not report chain-state in-sync")
		}

		req := steadyFetch.Load()
		if req == nil || req.Version != v1 || req.ChainHash != c1 {
			t.Fatalf("steady-state fetch = %+v, want version=%s chain=%s", req, v1, c1)
		}
		if unexpectedRPC.Load() != 0 {
			t.Fatalf("steady-state current fetch sent %d unexpected config-ack RPCs", unexpectedRPC.Load())
		}
	})
}

// bootWaitBound bounds each wait of a first-start test for a state. It covers
// the two delays a refused reconnect costs, about 3 seconds, on a loaded machine.
const bootWaitBound = 20 * time.Second

// waitHub is a TLS hub that admits every client and answers nothing itself: the
// test drives each session it admitted.
type waitHub struct {
	addr       string
	root       *pki.Root
	handshakes *atomic.Int32
	sessions   chan *rpc.MuxConn
}

// startWaitHub starts a waitHub. present answers the chain of each handshake,
// counted from 1. Nil presents a certificate of the hub's authority followed by
// that authority, as a real hub does.
func startWaitHub(t *testing.T, present func(handshake int32, root *pki.Root) (*tls.Certificate, error)) waitHub {
	t.Helper()
	root, err := pki.LoadOrGenerateRootFor(bootStore(t), bootRootValidity)
	if err != nil {
		t.Fatalf("hub authority: %v", err)
	}
	if present == nil {
		present = func(_ int32, root *pki.Root) (*tls.Certificate, error) { return hubChain(root, true) }
	}
	hub := waitHub{root: root, handshakes: &atomic.Int32{}, sessions: make(chan *rpc.MuxConn, 4)}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return present(hub.handshakes.Add(1), root)
		},
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	hub.addr = ln.Addr().String()
	var opened []net.Conn // Written by the accept worker only; read after it joined.
	done := make(chan struct{})
	go func() { // The accept worker: it ends when the cleanup closes the listener.
		defer close(done)
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			opened = append(opened, conn)
			_ = conn.SetDeadline(time.Now().Add(bootWaitBound))
			if _, readErr := readAuthLine(conn, 512); readErr != nil {
				_ = conn.Close() // The client refused the certificate.
				continue
			}
			if _, writeErr := conn.Write([]byte("#0 ok\n")); writeErr != nil {
				_ = conn.Close()
				continue
			}
			_ = conn.SetDeadline(time.Time{})
			hub.sessions <- rpc.NewMuxConn(rpc.NewConn(conn, conn))
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
		for _, conn := range opened {
			_ = conn.Close()
		}
	})
	return hub
}

// hubChain is a certificate root issues for the test hub, followed by root when
// withRoot is set.
func hubChain(root *pki.Root, withRoot bool) (*tls.Certificate, error) {
	leaf, err := root.IssueLeaf("ze-managed-hub", []string{"127.0.0.1"})
	if err != nil {
		return nil, err
	}
	leaf.Certificate = leaf.Certificate[:1]
	if withRoot {
		leaf.Certificate = append(leaf.Certificate, root.Certificate().Raw)
	}
	return &leaf, nil
}

// nextSession waits for the next client the hub admits.
func (h waitHub) nextSession(t *testing.T) *rpc.MuxConn {
	t.Helper()
	select {
	case session := <-h.sessions:
		return session
	case <-time.After(bootWaitBound):
		t.Fatal("the device did not connect to its hub")
		return nil
	}
}

// nextBootFetch waits for the device's next request, which MUST be the fetch of
// a device that has nothing to run.
func nextBootFetch(t *testing.T, session *rpc.MuxConn) *rpc.Request {
	t.Helper()
	select {
	case req, open := <-session.Requests():
		if !open {
			t.Fatal("the device closed the session before its fetch")
		}
		var asked fleet.ConfigFetchRequest
		if req.Method != fleet.VerbConfigFetch {
			t.Fatalf("the device sent %s, want %s", req.Method, fleet.VerbConfigFetch)
		}
		if err := json.Unmarshal(req.Params, &asked); err != nil {
			t.Fatalf("decode the fetch: %v", err)
		}
		if asked != (fleet.ConfigFetchRequest{}) {
			t.Fatalf("a device with nothing to run fetched with %+v", asked)
		}
		return req
	case <-time.After(bootWaitBound):
		t.Fatal("the device sent no fetch")
		return nil
	}
}

func answerBootFetch(t *testing.T, session *rpc.MuxConn, fetch *rpc.Request, answer fleet.ConfigFetchResponse) {
	t.Helper()
	if err := session.SendResult(t.Context(), fetch.ID, answer); err != nil {
		t.Fatalf("answer the fetch: %v", err)
	}
}

// announceConfig sends a config-changed, and returns once the device answered
// it. Only a device that waits answers one.
func announceConfig(t *testing.T, session *rpc.MuxConn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), bootWaitBound)
	defer cancel()
	if _, err := session.CallRPC(ctx, fleet.VerbConfigChanged, fleet.ConfigChanged{Version: "0123456789abcdef"}); err != nil {
		t.Fatalf("the device did not answer a config-changed: %v", err)
	}
}

func noConfigAnswer(t *testing.T, reason, label string) fleet.ConfigFetchResponse {
	t.Helper()
	answer, err := fleet.NoConfigAnswer(reason, label)
	if err != nil {
		t.Fatalf("NoConfigAnswer: %v", err)
	}
	return answer
}

func bootConfigAnswer() fleet.ConfigFetchResponse {
	return fleet.ConfigFetchResponse{
		Mode:      fleet.FetchModeFull,
		Version:   fleet.VersionHash([]byte(bootConfig)),
		Config:    base64.StdEncoding.EncodeToString([]byte(bootConfig)),
		ChainHash: fleet.FoldFull([]byte(bootConfig)),
	}
}

// firstUseStore is what ze init --managed --hub-trust-first-use leaves for a hub
// at addr.
func firstUseStore(t *testing.T, addr string) storage.Storage {
	t.Helper()
	store := bootStore(t)
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	writeKey(t, store, zefs.KeyInstanceManaged.Pattern, "true\n")
	writeKey(t, store, zefs.KeyManagedHubAddress.Pattern, addr)
	writeKey(t, store, zefs.KeyManagedHubToken.Pattern, bootToken)
	writeKey(t, store, zefs.KeyManagedHubTrust.Pattern, zefs.ManagedHubTrustFirstUse)
	return store
}

// requireNothingWritten fails when store holds any part of a configuration.
func requireNothingWritten(t *testing.T, store storage.Storage) {
	t.Helper()
	if store.Exists(bootClient + ".conf") {
		t.Error("a configuration was written while the hub had none")
	}
	baseline, err := managed.BaselineVersion(store)
	if err != nil {
		t.Fatalf("BaselineVersion: %v", err)
	}
	if baseline.Recorded() {
		t.Error("a baseline was recorded while the hub had no configuration")
	}
	_, present, err := managed.NewChainAccess(store).Read()
	if err != nil {
		t.Fatalf("NewChainAccess.Read: %v", err)
	}
	if present {
		t.Error("a chain anchor was recorded while the hub had no configuration")
	}
}

// requireStoredRoot fails unless store holds root as the authority of the hub.
func requireStoredRoot(t *testing.T, store storage.Storage, root *pki.Root) {
	t.Helper()
	if !store.Exists(zefs.KeyManagedHubCA.Pattern) {
		t.Fatal("the authority accepted at first use is not in the store")
	}
	if got := mustRead(t, store, zefs.KeyManagedHubCA.Pattern); !bytes.Equal(got, root.CertificatePEM()) {
		t.Errorf("the stored authority is not the hub's:\n%s", got)
	}
}

// tapStderr takes os.Stderr until the returned function is called, which gives
// it back and answers what was written. The end of the test gives it back too.
func tapStderr(t *testing.T) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	saved := os.Stderr
	os.Stderr = w
	written := make(chan string, 1)
	go func() { // The reader: it ends when w is closed.
		data, _ := io.ReadAll(r)
		written <- string(data)
	}()
	stop := sync.OnceValue(func() string {
		os.Stderr = saved
		_ = w.Close()
		text := <-written
		_ = r.Close()
		return text
	})
	t.Cleanup(func() { stop() })
	return stop
}

// firstStart is a first start that runs in a worker.
type firstStart struct {
	done chan struct{} // Closed when the start returned; the fields below are then set.
	data []byte
	kept *x509.Certificate
	err  error
	code int
}

// runFirstStart runs start in a worker. When the test ends first, its cleanup
// sends this process SIGTERM, which ends a wait, until the worker returned.
func runFirstStart(t *testing.T, start func(*firstStart)) *firstStart {
	t.Helper()
	// Keeps a SIGTERM that no wait takes from ending the test process.
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, syscall.SIGTERM)
	run := &firstStart{done: make(chan struct{})}
	go func() { // The first start: it ends when start returns.
		defer close(run.done)
		start(run)
	}()
	t.Cleanup(func() {
		defer signal.Stop(guard)
		retry := time.NewTicker(100 * time.Millisecond)
		defer retry.Stop()
		bound := time.After(bootWaitBound)
		for {
			select {
			case <-run.done:
				return
			case <-retry.C:
				terminateSelf(t)
			case <-bound:
				t.Error("the first start did not end on SIGTERM")
				return
			}
		}
	})
	return run
}

// terminateSelf sends this process SIGTERM.
func terminateSelf(t *testing.T) {
	t.Helper()
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Errorf("find this process: %v", err)
		return
	}
	if err := self.Signal(syscall.SIGTERM); err != nil {
		t.Errorf("send SIGTERM: %v", err)
	}
}

// fetchAsFirstStart reads what store holds and fetches the first configuration
// with it, as cmdStartManaged does.
func fetchAsFirstStart(t *testing.T, store storage.Storage) *firstStart {
	t.Helper()
	boot, err := readManagedBootstrap(store)
	if err != nil {
		t.Fatalf("readManagedBootstrap: %v", err)
	}
	return runFirstStart(t, func(run *firstStart) {
		run.data, run.kept, run.err = fetchInitialConfig(boot)
	})
}

// wait waits until the first start returned.
func (f *firstStart) wait(t *testing.T) {
	t.Helper()
	select {
	case <-f.done:
	case <-time.After(bootWaitBound):
		t.Fatal("the first start did not return")
	}
}

// requireBootConfig fails unless the first start got bootConfig, with nothing
// left for its caller to store.
func (f *firstStart) requireBootConfig(t *testing.T) {
	t.Helper()
	f.wait(t)
	if f.err != nil {
		t.Fatalf("the first start failed: %v", f.err)
	}
	if string(f.data) != bootConfig {
		t.Errorf("config = %q, want %q", f.data, bootConfig)
	}
	if f.kept != nil {
		t.Error("the authority was stored before the wait and returned to be stored again")
	}
}

// TestFirstStartWaits runs first starts against a hub that has no configuration
// for the device: one for each reason, one whose session ends, and one that is
// stopped and started again.
//
// VALIDATES: spec-fleet-2 AC-28. The operator reads the reason and the command
// to run on the hub. The authority accepted at first use is stored before the
// wait, and authenticates the second connection. SIGTERM ends the wait and the
// command with exit code 0. Nothing of a configuration is written before the
// hub has one, and the start then gets exactly that one.
// PREVENTS: a device that gives up because its hub's operator is not done yet,
// a second first use, and a stopped wait that leaves a partial start.
//
// MUTATION: drop the FetchStatusNoConfig branch in fetchInitialConfig: each
// start fails with an empty configuration. Drop boot.keepRoot there: the
// authority is missing at the second fetch. Keep boot.firstUse true: the
// impostor at handshake 2 is admitted. Drop signal.Notify in
// waitForFirstConfig: the stopped start does not return.
func TestFirstStartWaits(t *testing.T) {
	// Not parallel: it takes os.Stderr and the signals of the process.
	for _, tc := range []struct {
		name, reason, label string
	}{
		{"template not rendered", fleet.NoConfigTemplateNotRendered, "site"},
		{"nothing assigned", fleet.NoConfigNothingAssigned, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := startWaitHub(t, nil)
			store := firstUseStore(t, hub.addr)
			answer := noConfigAnswer(t, tc.reason, tc.label)
			printed := tapStderr(t)
			start := fetchAsFirstStart(t, store)

			session := hub.nextSession(t)
			answerBootFetch(t, session, nextBootFetch(t, session), answer)
			announceConfig(t, session)
			fetch := nextBootFetch(t, session)
			requireStoredRoot(t, store, hub.root)
			requireNothingWritten(t, store)

			answerBootFetch(t, session, fetch, bootConfigAnswer())
			start.requireBootConfig(t)
			text := printed()
			wants := []string{tc.reason, answer.Text, "fix: ze show fleet assignment on the hub at " + hub.addr, "the wait is over"}
			if tc.label != "" {
				wants = append(wants, "The label that is not set is "+tc.label)
			}
			for _, want := range wants {
				if !strings.Contains(text, want) {
					t.Errorf("the operator does not read %q:\n%s", want, text)
				}
			}
			if req, open := <-session.Requests(); open {
				t.Errorf("the device sent %s after it got its configuration", req.Method)
			}
		})
	}

	t.Run("a second connection", func(t *testing.T) {
		impostor, err := pki.LoadOrGenerateRootFor(bootStore(t), bootRootValidity)
		if err != nil {
			t.Fatalf("impostor authority: %v", err)
		}
		// Handshake 2 is another hub, which only a first use would believe. The
		// next ones present no authority, which only a stored root accepts.
		hub := startWaitHub(t, func(handshake int32, root *pki.Root) (*tls.Certificate, error) {
			if handshake == 2 {
				return hubChain(impostor, true)
			}
			return hubChain(root, handshake == 1)
		})
		store := firstUseStore(t, hub.addr)
		printed := tapStderr(t)
		start := fetchAsFirstStart(t, store)

		first := hub.nextSession(t)
		answerBootFetch(t, first, nextBootFetch(t, first), noConfigAnswer(t, fleet.NoConfigNothingAssigned, ""))
		announceConfig(t, first)
		if err := first.Close(); err != nil {
			t.Fatalf("end the first session: %v", err)
		}

		second := hub.nextSession(t)
		if got := hub.handshakes.Load(); got != 3 {
			t.Errorf("the second session came at handshake %d, want 3: another authority must be refused", got)
		}
		requireStoredRoot(t, store, hub.root)
		requireNothingWritten(t, store)
		answerBootFetch(t, second, nextBootFetch(t, second), bootConfigAnswer())
		start.requireBootConfig(t)
		if text := printed(); !strings.Contains(text, "managed: still waiting, and connecting to the hub again in ") {
			t.Errorf("the operator does not read that the device connects again:\n%s", text)
		} else if !strings.Contains(text, "fix: stop this start with Ctrl+C") {
			t.Errorf("ze init cannot run beside the wait, and the operator does not read to stop it first:\n%s", text)
		}
	})

	t.Run("a stop, and a start after it", func(t *testing.T) {
		hub := startWaitHub(t, nil)
		store := firstUseStore(t, hub.addr)
		printed := tapStderr(t)
		stopped := runFirstStart(t, func(run *firstStart) {
			run.code = cmdStartManaged(store, nil, 0, 0)
		})
		session := hub.nextSession(t)
		answerBootFetch(t, session, nextBootFetch(t, session), noConfigAnswer(t, fleet.NoConfigNothingAssigned, ""))
		announceConfig(t, session)
		// The device waits, and its fetch has no answer yet.
		nextBootFetch(t, session)
		terminateSelf(t)
		stopped.wait(t)
		if stopped.code != 0 {
			t.Errorf("a stopped wait exits %d, want 0", stopped.code)
		}
		if text := printed(); !strings.Contains(text, "managed: stopped while waiting") {
			t.Errorf("the operator does not read that the wait was stopped:\n%s", text)
		}
		requireNothingWritten(t, store)

		again := fetchAsFirstStart(t, store)
		session = hub.nextSession(t)
		answerBootFetch(t, session, nextBootFetch(t, session), bootConfigAnswer())
		again.requireBootConfig(t)
		requireStoredRoot(t, store, hub.root)
	})
}

// TestFirstStartWaitRefusesABrokenConfig ends a wait with a configuration whose
// bytes are not the ones its version names.
//
// VALIDATES: spec-fleet-2 AC-28. The answer that ends a wait is checked as the
// answer of an ordinary first fetch is.
// PREVENTS: a device that waited and then starts with a damaged configuration.
//
// MUTATION: return the bytes of the answer that ended the wait without
// firstConfigBytes: the start gets the damaged configuration.
func TestFirstStartWaitRefusesABrokenConfig(t *testing.T) {
	hub := startWaitHub(t, nil)
	store := firstUseStore(t, hub.addr)
	tapStderr(t)
	start := fetchAsFirstStart(t, store)
	session := hub.nextSession(t)
	answerBootFetch(t, session, nextBootFetch(t, session), noConfigAnswer(t, fleet.NoConfigNothingAssigned, ""))
	announceConfig(t, session)
	broken := bootConfigAnswer()
	broken.Version = "0000000000000000"
	answerBootFetch(t, session, nextBootFetch(t, session), broken)

	start.wait(t)
	if start.err == nil || !strings.Contains(start.err.Error(), "version mismatch") {
		t.Errorf("err = %v, want a version mismatch", start.err)
	}
	requireNothingWritten(t, store)
}

// TestFirstStartKeepsNoTrustWithoutAnAnswer ends the first fetch of a first use
// with an error of the hub, and with the end of the connection.
//
// VALIDATES: the first start ends, as before the wait existed, and the store
// holds no authority: only an answer to the fetch makes a first use final.
// PREVENTS: a device that trusts for good a hub that never served it.
//
// MUTATION: call boot.keepRoot in fetchInitialConfig before the fetch: the
// store holds the authority.
func TestFirstStartKeepsNoTrustWithoutAnAnswer(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail func(t *testing.T, session *rpc.MuxConn, fetch *rpc.Request)
	}{
		{"the hub answers an error", func(t *testing.T, session *rpc.MuxConn, fetch *rpc.Request) {
			t.Helper()
			if err := session.SendError(t.Context(), fetch.ID, "no configuration"); err != nil {
				t.Fatalf("answer the fetch: %v", err)
			}
		}},
		{"the connection ends", func(t *testing.T, session *rpc.MuxConn, _ *rpc.Request) {
			t.Helper()
			if err := session.Close(); err != nil {
				t.Fatalf("end the session: %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := startWaitHub(t, nil)
			store := firstUseStore(t, hub.addr)
			start := fetchAsFirstStart(t, store)
			session := hub.nextSession(t)
			tc.fail(t, session, nextBootFetch(t, session))
			start.wait(t)
			if start.err == nil {
				t.Fatal("a first fetch with no answer did not end the start")
			}
			if start.kept != nil {
				t.Error("a failed first fetch gave an authority to store")
			}
			if store.Exists(zefs.KeyManagedHubCA.Pattern) {
				t.Error("a failed first fetch left an authority in the store")
			}
			requireNothingWritten(t, store)
		})
	}
}

func startTestDNSServer(t *testing.T, answerHost, answerIP string) (addr string, queries *atomic.Int32) {
	t.Helper()
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen UDP DNS server: %v", err)
	}
	count := &atomic.Int32{}
	fqdn := mdns.Fqdn(answerHost)
	mux := mdns.NewServeMux()
	mux.HandleFunc(".", func(w mdns.ResponseWriter, req *mdns.Msg) {
		count.Add(1)
		resp := new(mdns.Msg)
		resp.SetReply(req)
		resp.Authoritative = true
		for _, q := range req.Question {
			if strings.EqualFold(q.Name, fqdn) && q.Qtype == mdns.TypeA {
				resp.Answer = append(resp.Answer, &mdns.A{
					Hdr: mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60},
					A:   net.ParseIP(answerIP).To4(),
				})
			}
		}
		_ = w.WriteMsg(resp)
	})
	ready := make(chan struct{})
	srv := &mdns.Server{
		PacketConn:        pc,
		Handler:           mux,
		NotifyStartedFunc: func() { close(ready) },
	}
	go func() { _ = srv.ActivateAndServe() }()
	<-ready
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String(), count
}

func namedBootHub(t *testing.T, certDNSName string) (port string, root *pki.Root) {
	t.Helper()
	root, err := pki.LoadOrGenerateRootFor(bootStore(t), bootRootValidity)
	if err != nil {
		t.Fatalf("hub authority: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, issueErr := root.IssueLeaf("ze-managed-hub", []string{certDNSName})
			return &cert, issueErr
		},
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func() {
				defer conn.Close() //nolint:errcheck // test cleanup
				if _, readErr := readAuthLine(conn, 512); readErr != nil {
					return
				}
				if _, writeErr := conn.Write([]byte("#0 ok\n")); writeErr != nil {
					return
				}
				rc := rpc.NewConn(conn, conn)
				req, reqErr := rc.ReadRequest(context.Background())
				if reqErr != nil {
					return
				}
				if req.Method == fleet.VerbConfigFetch {
					_ = rc.SendResult(context.Background(), req.ID, fleet.ConfigFetchResponse{
						Mode:    fleet.FetchModeFull,
						Version: fleet.VersionHash([]byte(bootConfig)),
						Config:  base64.StdEncoding.EncodeToString([]byte(bootConfig)),
					})
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
	})
	_, p, splitErr := net.SplitHostPort(ln.Addr().String())
	if splitErr != nil {
		t.Fatalf("SplitHostPort: %v", splitErr)
	}
	return p, root
}

// TestManagedFirstStartDNSPrecedence proves that first-start DNS servers
// resolve strictly in CLI > env (dot > underscore) > store order.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 5 precedence.
// PREVENTS: a stored first-start DNS server or underscore env var overriding
// an explicit CLI or dotted environment setting.
func TestManagedFirstStartDNSPrecedence(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	store := bootStore(t)
	writeKey(t, store, zefs.KeyManagedHubAddress.Pattern, "hub.example.net:1791")
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	writeKey(t, store, zefs.KeyManagedHubToken.Pattern, bootToken)
	writeKey(t, store, zefs.KeyManagedFirstStartDNS.Pattern, "192.0.2.10 source-address auto")

	t.Run("store fallback when CLI and env unset", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.system.name-server", "")
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
		env.ResetCache()

		boot, err := readManagedBootstrap(store)
		if err != nil {
			t.Fatalf("readManagedBootstrap: %v", err)
		}
		if len(boot.dnsServers) != 1 || boot.dnsServers[0].Address != "192.0.2.10" {
			t.Fatalf("dnsServers = %+v, want 192.0.2.10", boot.dnsServers)
		}
	})

	t.Run("env beats store and dot beats underscore", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "192.0.2.20 source-address auto")
		t.Setenv("ze.system.name-server", "192.0.2.30 source-address auto")
		env.ResetCache()

		boot, err := readManagedBootstrap(store)
		if err != nil {
			t.Fatalf("readManagedBootstrap: %v", err)
		}
		if len(boot.dnsServers) != 1 || boot.dnsServers[0].Address != "192.0.2.30" {
			t.Fatalf("dnsServers = %+v, want 192.0.2.30", boot.dnsServers)
		}
	})

	t.Run("CLI beats env and store", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.system.name-server", "192.0.2.30 source-address auto")
		env.ResetCache()
		env.SetCLI("ze.system.name-server", "192.0.2.40 source-address auto")

		boot, err := readManagedBootstrap(store)
		if err != nil {
			t.Fatalf("readManagedBootstrap: %v", err)
		}
		if len(boot.dnsServers) != 1 || boot.dnsServers[0].Address != "192.0.2.40" {
			t.Fatalf("dnsServers = %+v, want 192.0.2.40", boot.dnsServers)
		}
	})
}

// TestManagedFirstStartHubByNameFetchesAndClearsDNS proves AC-12 and AC-13:
//   - AC-12: fetchInitialConfig resolves a hub written as a hostname through
//     the stored KeyManagedFirstStartDNS server and fetches the initial config.
//   - AC-13: once fetchInitialConfig returns, the temporary first-start DNS
//     client is cleared so the stored first-start server is never queried again
//     after first fetch.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-12, AC-13.
// PREVENTS: first start failing to resolve a named hub or leaking the stored
// first-start DNS server past initial configuration fetch.
func TestManagedFirstStartHubByNameFetchesAndClearsDNS(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	env.ClearCLI()
	t.Setenv("ze.system.name-server", "")
	t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
	env.ResetCache()

	restoreHosts := network.SetHostsFilePath("")
	defer restoreHosts()
	restoreClient := network.RegisterDNSClient(nil)
	defer restoreClient()

	const hubName = "hub.example.net"
	firstDNSAddr, firstQueries := startTestDNSServer(t, hubName, "127.0.0.1")
	hubPort, root := namedBootHub(t, hubName)

	store := bootStore(t)
	writeKey(t, store, zefs.KeyManagedHubAddress.Pattern, net.JoinHostPort(hubName, hubPort))
	writeKey(t, store, zefs.KeyManagedFirstStartDNS.Pattern, firstDNSAddr+" source-address auto")
	writeKey(t, store, zefs.KeyManagedHubCA.Pattern, string(root.CertificatePEM()))
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	writeKey(t, store, zefs.KeyManagedHubToken.Pattern, bootToken)

	boot, err := readManagedBootstrap(store)
	if err != nil {
		t.Fatalf("readManagedBootstrap: %v", err)
	}
	if err := checkFirstStartDNS(boot); err != nil {
		t.Fatalf("checkFirstStartDNS: %v", err)
	}

	fetched, _, err := fetchInitialConfig(boot)
	if err != nil {
		t.Fatalf("fetchInitialConfig: %v", err)
	}
	if string(fetched) != bootConfig {
		t.Fatalf("fetched config = %q, want %q", fetched, bootConfig)
	}
	if firstQueries.Load() == 0 {
		t.Fatal("first-start DNS server received zero queries during fetchInitialConfig")
	}

	// AC-13: temporary first-start client MUST be cleared on return.
	if network.CurrentDNSClient() != nil {
		t.Fatal("temporary first-start DNS client remained registered after fetchInitialConfig")
	}
	queriesAfterFetch := firstQueries.Load()

	// Subsequent lookups with the daemon's own configured DNS server must
	// never touch the stored first-start server again.
	cfgDNSAddr, cfgQueries := startTestDNSServer(t, hubName, "127.0.0.1")
	cfgResolver := resolveDNS.NewResolver(resolveDNS.ResolverConfig{Timeout: 5})
	defer cfgResolver.Close()
	cfgResolver.SetServerEntries([]resolveDNS.Server{{Address: cfgDNSAddr, Source: network.SourceAddressAuto()}})
	restoreDaemonDNS := network.RegisterDNSClient(network.DNSClientFunc(func(ctx context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		records, ttl, status, resolveErr := cfgResolver.ResolveWithTTLWithin(ctx, name, qtype)
		if resolveErr != nil {
			return nil, 0, "", resolveErr
		}
		return records, ttl, status.String(), nil
	}))
	defer restoreDaemonDNS()

	addrs, err := network.LookupHost(t.Context(), hubName)
	if err != nil {
		t.Fatalf("post-fetch LookupHost: %v", err)
	}
	if len(addrs) == 0 {
		t.Fatal("post-fetch LookupHost returned no addresses")
	}
	if cfgQueries.Load() == 0 {
		t.Fatal("configured DNS server received zero queries after first fetch")
	}
	if firstQueries.Load() != queriesAfterFetch {
		t.Fatalf("stored first-start DNS server received extra queries after first fetch: before=%d after=%d",
			queriesAfterFetch, firstQueries.Load())
	}
}

// TestManagedFirstStartLegacyWithoutDNSRefuses proves AC-35: a legacy device
// provisioned with a hub hostname and no stored DNS server is refused before
// connecting with the exact Section 5 message, keeping --server in the fix
// line when --server was passed.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-35.
// PREVENTS: a legacy managed device silently falling back to /etc/resolv.conf
// or printing a wrapped error instead of the actionable Section 5 refusal.
func TestManagedFirstStartLegacyWithoutDNSRefuses(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	restoreHosts := network.SetHostsFilePath("")
	defer restoreHosts()

	store := bootStore(t)
	writeKey(t, store, zefs.KeyManagedHubAddress.Pattern, "hub.example.net:1791")
	writeKey(t, store, zefs.KeyInstanceName.Pattern, bootClient)
	writeKey(t, store, zefs.KeyManagedHubToken.Pattern, bootToken)

	t.Run("stored hub hostname without DNS server", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.system.name-server", "")
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
		env.ResetCache()

		boot, err := readManagedBootstrap(store)
		if err != nil {
			t.Fatalf("readManagedBootstrap: %v", err)
		}
		err = checkFirstStartDNS(boot)
		if err == nil {
			t.Fatal("expected refusal for legacy hub hostname without DNS server")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
		}
		if opErr.Problem() != "hub.example.net does not resolve: no DNS server was given" {
			t.Errorf("problem = %q", opErr.Problem())
		}
		if opErr.Why() != "this device has no configuration yet, so Ze knows no DNS server" {
			t.Errorf("why = %q", opErr.Why())
		}
		if opErr.Fix() != `ze --system-name-server "192.0.2.53 source-address auto" start` {
			t.Errorf("fix = %q", opErr.Fix())
		}

		// Direct fetchInitialConfig + fetchRefusal must also preserve the exact refusal.
		_, _, fetchErr := fetchInitialConfig(boot)
		if fetchErr == nil {
			t.Fatal("expected fetchInitialConfig refusal without DNS server")
		}
		rendered := fetchRefusal(boot, fetchErr).Error()
		want := "hub.example.net does not resolve: no DNS server was given\n" +
			"this device has no configuration yet, so Ze knows no DNS server\n" +
			`fix: ze --system-name-server "192.0.2.53 source-address auto" start`
		if rendered != want {
			t.Errorf("fetchRefusal =\n%s\nwant:\n%s", rendered, want)
		}
	})

	t.Run("with --server preserves flag in fix line", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.system.name-server", "")
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
		env.ResetCache()
		env.SetCLI("ze.managed.server", "hub.example.net:1791")

		boot, err := readManagedBootstrap(store)
		if err != nil {
			t.Fatalf("readManagedBootstrap: %v", err)
		}
		err = checkFirstStartDNS(boot)
		if err == nil {
			t.Fatal("expected refusal when --server names a host without DNS server")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
		}
		wantFix := `ze --server hub.example.net:1791 --system-name-server "192.0.2.53 source-address auto" start`
		if opErr.Fix() != wantFix {
			t.Errorf("fix = %q, want %q", opErr.Fix(), wantFix)
		}
	})
}

// VALIDATES: first start refuses a nil keepRoot callback on first-use no-config
// and rejects "current" or "diff" answers before unpacking initial config bytes.
func TestFetchInitialConfigRejectsInvalidFirstResponses(t *testing.T) {
	hub := startWaitHub(t, nil)
	store := firstUseStore(t, hub.addr)
	boot, err := readManagedBootstrap(store)
	if err != nil {
		t.Fatalf("readManagedBootstrap: %v", err)
	}
	boot.keepRoot = nil

	errCh := make(chan error, 1)
	go func() {
		_, _, fetchErr := fetchInitialConfig(boot)
		errCh <- fetchErr
	}()
	session := hub.nextSession(t)
	answerBootFetch(t, session, nextBootFetch(t, session), noConfigAnswer(t, fleet.NoConfigNothingAssigned, ""))
	fetchErr := <-errCh
	if fetchErr == nil || !strings.Contains(fetchErr.Error(), "cannot be kept") {
		t.Fatalf("fetchInitialConfig err = %v, want keepRoot refusal", fetchErr)
	}

	valid := bootConfigAnswer()
	currentResp := valid
	currentResp.Status = "current"
	if _, err := firstConfigBytes(currentResp); err == nil || !strings.Contains(err.Error(), `"current"`) {
		t.Fatalf("firstConfigBytes(current) = %v, want refusal", err)
	}
	diffResp := valid
	diffResp.Mode = fleet.FetchModeDiff
	if _, err := firstConfigBytes(diffResp); err == nil || !strings.Contains(err.Error(), "diff") {
		t.Fatalf("firstConfigBytes(diff) = %v, want refusal", err)
	}
}
