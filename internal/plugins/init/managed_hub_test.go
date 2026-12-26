package init

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: ze init --managed stores what the first start of a managed
// client connects with -- the hub address, the client's secret, the hub root
// given with --hub-ca and the first-use choice -- each only when it was given,
// and refuses a value that could never work.
// PREVENTS: a managed client that has to be handed its hub on the command
// line of its first start, and a first start with nothing to authenticate the
// hub against.

const (
	testHubAddress = "10.0.0.1:1791"
	testHubToken   = "edge-01-secret-of-at-least-32-chars"
	// managedInput is the seven lines ze init --managed reads.
	managedInput = "admin\nsecret123\n127.0.0.1\n2222\nedge-01\n" + testHubAddress + "\n" + testHubToken + "\n"
)

// hubRootPEM returns a real certificate authority root in PEM, the document
// `ze show pki local-ca pem` prints on a hub.
func hubRootPEM(t *testing.T) []byte {
	t.Helper()
	store, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test cleanup
	root, err := pki.LoadOrGenerateRootFor(store, 48*time.Hour)
	if err != nil {
		t.Fatalf("LoadOrGenerateRootFor: %v", err)
	}
	return root.CertificatePEM()
}

func openInitStore(t *testing.T, dir string) storage.Storage {
	t.Helper()
	store, err := storage.OpenReadOnly(dir, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test cleanup
	return store
}

func assertAbsent(t *testing.T, store storage.Storage, key string) {
	t.Helper()
	if store.Exists(key) {
		t.Errorf("%s is in the store and was not given", key)
	}
}

// TestInitManagedStoresHubAddressAndToken: the two extra lines of a managed
// init are stored, and no trust key is written when no trust was chosen.
func TestInitManagedStoresHubAddressAndToken(t *testing.T) {
	dir := t.TempDir()
	if code := runInitFleet(strings.NewReader(managedInput), nil, dir, managedInit{enabled: true}, "", "", false, false); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	store := openInitStore(t, dir)
	assertStoreFile(t, store, zefs.KeyInstanceManaged.Pattern, "true")
	assertStoreFile(t, store, zefs.KeyInstanceName.Pattern, "edge-01")
	assertStoreFile(t, store, zefs.KeyManagedHubAddress.Pattern, testHubAddress)
	assertStoreFile(t, store, zefs.KeyManagedHubToken.Pattern, testHubToken)
	assertAbsent(t, store, zefs.KeyManagedHubCA.Pattern)
	assertAbsent(t, store, zefs.KeyManagedHubTrust.Pattern)
}

// TestInitManagedWithoutHubLines: the five lines every existing script feeds
// still initialize a managed client, which then names its hub at the first
// start. Nothing about a hub is stored.
func TestInitManagedWithoutHubLines(t *testing.T) {
	dir := t.TempDir()
	input := "admin\nsecret123\n127.0.0.1\n2222\nedge-01\n"
	if code := runInitFleet(strings.NewReader(input), nil, dir, managedInit{enabled: true}, "", "", false, false); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	store := openInitStore(t, dir)
	assertStoreFile(t, store, zefs.KeyInstanceManaged.Pattern, "true")
	assertAbsent(t, store, zefs.KeyManagedHubAddress.Pattern)
	assertAbsent(t, store, zefs.KeyManagedHubToken.Pattern)
}

// TestInitUnmanagedAsksNothingAboutAHub: without --managed the sixth and
// seventh lines are not read as a hub, so nothing about one is stored.
func TestInitUnmanagedAsksNothingAboutAHub(t *testing.T) {
	dir := t.TempDir()
	if code := runInitFleet(strings.NewReader(managedInput), nil, dir, managedInit{}, "", "", false, false); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	store := openInitStore(t, dir)
	assertStoreFile(t, store, zefs.KeyInstanceManaged.Pattern, "false")
	assertAbsent(t, store, zefs.KeyManagedHubAddress.Pattern)
	assertAbsent(t, store, zefs.KeyManagedHubToken.Pattern)
}

// TestInitManagedStoresHubRoot: the root given with --hub-ca is stored as it
// was given, and the first-use choice is stored as its one value.
func TestInitManagedStoresHubRoot(t *testing.T) {
	rootPEM := hubRootPEM(t)

	t.Run("hub root", func(t *testing.T) {
		dir := t.TempDir()
		fleet := managedInit{enabled: true, hubCA: rootPEM}
		if code := runInitFleet(strings.NewReader(managedInput), nil, dir, fleet, "", "", false, false); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		store := openInitStore(t, dir)
		assertStoreFile(t, store, zefs.KeyManagedHubCA.Pattern, string(rootPEM))
		assertAbsent(t, store, zefs.KeyManagedHubTrust.Pattern)
	})
	t.Run("first use", func(t *testing.T) {
		dir := t.TempDir()
		fleet := managedInit{enabled: true, trustFirstUse: true}
		if code := runInitFleet(strings.NewReader(managedInput), nil, dir, fleet, "", "", false, false); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		store := openInitStore(t, dir)
		assertStoreFile(t, store, zefs.KeyManagedHubTrust.Pattern, zefs.ManagedHubTrustFirstUse)
		assertAbsent(t, store, zefs.KeyManagedHubCA.Pattern)
	})
}

// TestInitManagedRefusesWhatCouldNotWork: a hub address that is not
// host:port and a secret shorter than a hub accepts are refused, and no store
// is created for either.
func TestInitManagedRefusesWhatCouldNotWork(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
	}{
		{"address with no port", "admin\nsecret123\n127.0.0.1\n2222\nedge-01\n10.0.0.1\n" + testHubToken + "\n"},
		{"short secret", "admin\nsecret123\n127.0.0.1\n2222\nedge-01\n" + testHubAddress + "\nshort\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if code := runInitFleet(strings.NewReader(tc.input), nil, dir, managedInit{enabled: true}, "", "", false, false); code == 0 {
				t.Fatal("accepted")
			}
			if _, err := os.Stat(filepath.Join(dir, "database")); !os.IsNotExist(err) {
				t.Errorf("a store was created for a refused init: %v", err)
			}
		})
	}
}

// TestManagedInitFromFlags: the managed flags are judged together. The hub
// flags need --managed, exclude each other, and --hub-ca takes one PEM
// certificate of a certificate authority and nothing else.
func TestManagedInitFromFlags(t *testing.T) {
	dir := t.TempDir()
	rootPEM := hubRootPEM(t)
	rootPath := filepath.Join(dir, "root.pem")
	if err := os.WriteFile(rootPath, rootPEM, 0o600); err != nil {
		t.Fatalf("write root: %v", err)
	}
	notPEM := filepath.Join(dir, "not.pem")
	if err := os.WriteFile(notPEM, []byte("not a certificate\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	twoRoots := filepath.Join(dir, "two.pem")
	if err := os.WriteFile(twoRoots, append(append([]byte{}, rootPEM...), rootPEM...), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	t.Run("accepted", func(t *testing.T) {
		fleet, err := managedInitFromFlags(true, rootPath, false, "")
		if err != nil {
			t.Fatalf("managedInitFromFlags: %v", err)
		}
		if !fleet.enabled || !bytes.Equal(fleet.hubCA, rootPEM) || fleet.trustFirstUse {
			t.Errorf("fleet = %+v", fleet)
		}
		firstUse, err := managedInitFromFlags(true, "", true, "")
		if err != nil {
			t.Fatalf("managedInitFromFlags: %v", err)
		}
		if !firstUse.trustFirstUse || len(firstUse.hubCA) != 0 {
			t.Errorf("fleet = %+v", firstUse)
		}
		plain, err := managedInitFromFlags(false, "", false, "")
		if err != nil {
			t.Fatalf("managedInitFromFlags: %v", err)
		}
		if plain.enabled {
			t.Errorf("fleet = %+v", plain)
		}
	})

	for _, tc := range []struct {
		name          string
		managed       bool
		hubCA         string
		trustFirstUse bool
		dnsServer     string
	}{
		{"hub root without managed", false, rootPath, false, ""},
		{"first use without managed", false, "", true, ""},
		{"system name server without managed", false, "", false, "192.0.2.53 source-address auto"},
		{"hub root and first use", true, rootPath, true, ""},
		{"missing file", true, filepath.Join(dir, "absent.pem"), false, ""},
		{"not a certificate", true, notPEM, false, ""},
		{"two certificates", true, twoRoots, false, ""},
		{"hostname as dns server", true, "", false, "dns.example.net source-address auto"},
		{"bare hostname as dns server", true, "", false, "dns.example.net"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if fleet, err := managedInitFromFlags(tc.managed, tc.hubCA, tc.trustFirstUse, tc.dnsServer); err == nil {
				t.Errorf("accepted as %+v", fleet)
			}
		})
	}
}

// TestInitForceRemovesBaseline proves that provisioning a managed client
// again returns it to a device with no baseline: it initializes a managed
// store, records a baseline in it as a hub push does, and runs the forced
// init over it.
//
// VALIDATES: fleet-6 AC-21 and D-6. meta/managed/base-version is gone with the
// rest of the replaced store, and the device is still managed, so its next
// start is a first start that records a fresh baseline.
// PREVENTS: a device provisioned again that holds against its hub's first
// configuration because of a baseline left from its previous life.
func TestInitForceRemovesBaseline(t *testing.T) {
	dir := t.TempDir()
	if code := runInitFleet(strings.NewReader(managedInput), nil, dir, managedInit{enabled: true}, "", "", false, false); code != 0 {
		t.Fatalf("first init: exit = %d", code)
	}
	previous, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("open the initialized store: %v", err)
	}
	if writeErr := previous.WriteKey(zefs.KeyManagedBaseVersion.Pattern, []byte("0123456789abcdef\n")); writeErr != nil {
		t.Fatalf("record a baseline: %v", writeErr)
	}
	if closeErr := previous.Close(); closeErr != nil {
		t.Fatalf("close the initialized store: %v", closeErr)
	}

	if code := runInitFleet(strings.NewReader(managedInput), nil, dir, managedInit{enabled: true}, "", "", false, true); code != 0 {
		t.Fatalf("forced init: exit = %d", code)
	}

	store := openInitStore(t, dir)
	assertAbsent(t, store, zefs.KeyManagedBaseVersion.Pattern)
	assertStoreFile(t, store, zefs.KeyInstanceManaged.Pattern, "true")
}

// TestInitManagedHubByNameRequiresDNSServer proves AC-11:
//   - a managed hub written as a hostname without --system-name-server or
//     ze.system.name-server is refused before storing anything, and the
//     diagnostic shows both ways out (IP address or --system-name-server);
//   - a managed hub written as an IP address or localhost is accepted without
//     a DNS server and writes no KeyManagedFirstStartDNS;
//   - a managed hub written as a hostname with --system-name-server (or via
//     ze.system.name-server / ZE_SYSTEM_NAME_SERVER) stores
//     zefs.KeyManagedFirstStartDNS beside zefs.KeyManagedHubAddress.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-11.
// PREVENTS: provisioning a managed device with a named hub that cannot resolve
// on first start without consulting /etc/resolv.conf.
func TestInitManagedHubByNameRequiresDNSServer(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	const namedHub = "hub.example.net:1791"
	namedInput := "admin\nsecret123\n127.0.0.1\n2222\nedge-01\n" + namedHub + "\n" + testHubToken + "\n"

	t.Run("hub by hostname without DNS is refused and stores nothing", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.system.name-server", "")
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
		env.ResetCache()

		dir := t.TempDir()
		fleet, err := managedInitFromFlags(true, "", false, "")
		if err != nil {
			t.Fatalf("managedInitFromFlags: %v", err)
		}

		stderr := captureStderr(t, func() {
			if code := runInitFleet(strings.NewReader(namedInput), nil, dir, fleet, "", "", false, false); code == 0 {
				t.Fatal("expected refusal for hub written by hostname without DNS server")
			}
		})
		if !strings.Contains(stderr, "IP address") {
			t.Errorf("refusal missing IP address alternative: %s", stderr)
		}
		if !strings.Contains(stderr, `--system-name-server "192.0.2.53 source-address auto"`) {
			t.Errorf("refusal missing --system-name-server alternative: %s", stderr)
		}
		if _, err := os.Stat(filepath.Join(dir, "database")); !os.IsNotExist(err) {
			t.Errorf("refused init must store nothing, found database: %v", err)
		}
	})

	t.Run("hub by localhost without DNS is accepted", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.system.name-server", "")
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
		env.ResetCache()

		dir := t.TempDir()
		localhostInput := "admin\nsecret123\n127.0.0.1\n2222\nedge-01\nlocalhost:1791\n" + testHubToken + "\n"
		if code := runInitFleet(strings.NewReader(localhostInput), nil, dir, managedInit{enabled: true}, "", "", false, false); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		store := openInitStore(t, dir)
		assertStoreFile(t, store, zefs.KeyManagedHubAddress.Pattern, "localhost:1791")
		assertAbsent(t, store, zefs.KeyManagedFirstStartDNS.Pattern)
	})

	t.Run("hub by hostname with --system-name-server stores first-start DNS key", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.system.name-server", "")
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
		env.ResetCache()

		dir := t.TempDir()
		fleet, err := managedInitFromFlags(true, "", false, "192.0.2.53 source-address auto")
		if err != nil {
			t.Fatalf("managedInitFromFlags: %v", err)
		}
		if code := runInitFleet(strings.NewReader(namedInput), nil, dir, fleet, "", "", false, false); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		store := openInitStore(t, dir)
		assertStoreFile(t, store, zefs.KeyManagedHubAddress.Pattern, namedHub)
		assertStoreFile(t, store, zefs.KeyManagedFirstStartDNS.Pattern, "192.0.2.53 source-address auto")
	})

	t.Run("hub by hostname with ze.system.name-server env stores first-start DNS key", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "198.51.100.53 source-address auto")
		t.Setenv("ze.system.name-server", "192.0.2.53 source-address auto")
		env.ResetCache()

		dir := t.TempDir()
		fleet, err := managedInitFromFlags(true, "", false, "")
		if err != nil {
			t.Fatalf("managedInitFromFlags: %v", err)
		}
		if code := runInitFleet(strings.NewReader(namedInput), nil, dir, fleet, "", "", false, false); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		store := openInitStore(t, dir)
		assertStoreFile(t, store, zefs.KeyManagedHubAddress.Pattern, namedHub)
		assertStoreFile(t, store, zefs.KeyManagedFirstStartDNS.Pattern, "192.0.2.53 source-address auto")
	})
}
