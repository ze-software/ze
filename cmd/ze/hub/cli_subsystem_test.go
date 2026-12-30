//go:build ze_ssh

// Design: docs/architecture/api/ipc_protocol.md -- ze-cli SSH subsystem end-to-end wiring.
// Design: docs/architecture/hub-architecture.md -- ze-cli session backend lifecycle.
// Related: cli_subsystem.go -- registers the ze-cli subsystem on the hub SSH server.

package hub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	gossh "golang.org/x/crypto/ssh"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const cliSubsystemPolicyTemplate = `system {
	authentication {
		user admin { password "@HASH@"; profile admin; }
		user viewer { password "@HASH@"; profile viewer; }
		user saver { password "@HASH@"; profile saver; }
		user observer { password "@HASH@"; profile observer; }
	}
	authorization {
		profile admin {
			run { default-action allow; }
			edit { default-action allow; }
		}
		profile viewer {
			run { default-action allow; }
			edit {
				default-action deny
				entry 5 { action allow; match "config enter"; }
			}
		}
		profile saver {
			run { default-action allow; }
			edit {
				default-action deny
				entry 5 { action allow; match "config enter"; }
				entry 10 { action allow; match "config save"; }
			}
		}
		profile observer {
			run {
				default-action deny
				entry 10 { action allow; match "^show version$"; regex true; }
			}
			edit { default-action deny; }
		}
	}
}
`

const (
	cliSubsystemTestPassword = "cli-sub-pass"
	cliSubsystemTestSecret   = "cli-stored-secret-value"
	cliSubsystemTestRotated  = "cli-rotated-secret-value"
	cliSubsystemSeedConfig   = "set system host seed-host\nset system dns resolv-conf-path \"\"\nset environment api-server token \"" + cliSubsystemTestSecret + "\"\n"
)

type cliSubsystemRecordingAudit struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (r *cliSubsystemRecordingAudit) Record(entry audit.Entry) error {
	r.mu.Lock()
	r.entries = append(r.entries, entry)
	r.mu.Unlock()
	return nil
}

func (r *cliSubsystemRecordingAudit) snapshot() []audit.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.entries)
}

type cliSubsystemTestReactor struct {
	mu    sync.Mutex
	peers []plugin.PeerInfo
}

var (
	_ plugin.ReactorLifecycle    = (*cliSubsystemTestReactor)(nil)
	_ plugin.ReactorIntrospector = (*cliSubsystemTestReactor)(nil)
)

func (r *cliSubsystemTestReactor) Peers() []plugin.PeerInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.peers)
}

func (r *cliSubsystemTestReactor) setPeerState(state plugin.PeerState, updates uint32) {
	r.mu.Lock()
	if len(r.peers) > 0 {
		r.peers[0].State = state
		switch state {
		case plugin.PeerStateEstablished:
			r.peers[0].FSMState = fsmstate.Established
		case plugin.PeerStateConnecting:
			r.peers[0].FSMState = fsmstate.Connect
		case plugin.PeerStateStopped, plugin.PeerStatePassive, plugin.PeerStateIdleHold:
			r.peers[0].FSMState = fsmstate.Idle
		default:
			r.peers[0].FSMState = fsmstate.Idle
		}
		r.peers[0].UpdatesReceived = updates
	}
	r.mu.Unlock()
}

func (r *cliSubsystemTestReactor) Stats() plugin.ReactorStats {
	r.mu.Lock()
	peerCount := len(r.peers)
	r.mu.Unlock()
	return plugin.ReactorStats{
		StartTime: time.Now().Add(-time.Minute),
		Uptime:    time.Minute,
		PeerCount: peerCount,
		RouterID:  0xc0000201,
		LocalAS:   65001,
	}
}

func (r *cliSubsystemTestReactor) UpdateDelayStatus() plugin.UpdateDelayStatus {
	return plugin.UpdateDelayStatus{}
}

func (r *cliSubsystemTestReactor) Stop()                                               {}
func (r *cliSubsystemTestReactor) DisablePeer(netip.Addr, string) error                { return nil }
func (r *cliSubsystemTestReactor) EnablePeer(netip.Addr) error                         { return nil }
func (r *cliSubsystemTestReactor) TeardownPeer(netip.Addr, uint8, uint8, []byte) error { return nil }
func (r *cliSubsystemTestReactor) PausePeer(context.Context, netip.Addr, uint64, uint64) error {
	return nil
}
func (r *cliSubsystemTestReactor) ResumePeer(context.Context, netip.Addr, uint64, uint64) error {
	return nil
}
func (r *cliSubsystemTestReactor) Reload() error                                      { return nil }
func (r *cliSubsystemTestReactor) FlushForwardPool(context.Context) error             { return nil }
func (r *cliSubsystemTestReactor) FlushForwardPoolPeer(context.Context, string) error { return nil }
func (r *cliSubsystemTestReactor) DrainPeerSync(context.Context) error                { return nil }
func (r *cliSubsystemTestReactor) VerifyConfig(map[string]any) error                  { return nil }
func (r *cliSubsystemTestReactor) ApplyConfigDiff(map[string]any) error               { return nil }
func (r *cliSubsystemTestReactor) RemovePeer(netip.Addr) error                        { return nil }
func (r *cliSubsystemTestReactor) AddDynamicPeer(netip.Addr, map[string]any) error    { return nil }
func (r *cliSubsystemTestReactor) GetConfigTree() map[string]any                      { return nil }
func (r *cliSubsystemTestReactor) SetConfigTree(map[string]any)                       {}
func (r *cliSubsystemTestReactor) ReloadRunning(map[string]any) map[string]any        { return nil }
func (r *cliSubsystemTestReactor) CreatedPeers() map[netip.Addr]string                { return nil }
func (r *cliSubsystemTestReactor) RestoreCreatedPeers(map[string]any, map[netip.Addr]string) error {
	return nil
}
func (r *cliSubsystemTestReactor) SignalAPIReady()                    {}
func (r *cliSubsystemTestReactor) AddAPIProcessCount(int)             {}
func (r *cliSubsystemTestReactor) SignalPluginStartupComplete() error { return nil }
func (r *cliSubsystemTestReactor) SignalPeerAPIReady(context.Context, string, plugin.Sender, uint64) error {
	return nil
}
func (r *cliSubsystemTestReactor) SetPeerUpBarrier(string, int)       {}
func (r *cliSubsystemTestReactor) SignalPeerUpBarrier(string)         {}
func (r *cliSubsystemTestReactor) RegisterCacheConsumer(string, bool) {}
func (r *cliSubsystemTestReactor) UnregisterCacheConsumer(string)     {}
func (r *cliSubsystemTestReactor) ForwardUpdatesDirect([]uint64, []netip.AddrPort, string, plugin.Sender) error {
	return nil
}
func (r *cliSubsystemTestReactor) ReleaseUpdates([]uint64, string) error { return nil }
func (r *cliSubsystemTestReactor) RelayStoredRoute(netip.Addr, []rpc.StoredRoute, plugin.Sender) error {
	return nil
}

type cliSubsystemTestFixture struct {
	sshSrv      sshServer
	apiServer   *pluginserver.Server
	reactor     *cliSubsystemTestReactor
	store       storage.Storage
	configPath  string
	host        string
	port        string
	auditRec    *cliSubsystemRecordingAudit
	originsMu   sync.Mutex
	origins     []sourceaccess.CommitOrigin
	stopped     bool
	stoppedLock sync.Mutex
}

func newCLISubsystemTestFixture(t *testing.T) *cliSubsystemTestFixture {
	t.Helper()
	resetAAABundleForTest(t)
	isolateBaseLogLevel(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "router.conf")
	require.NoError(t, os.WriteFile(path, []byte(cliSubsystemSeedConfig), 0o600))
	store := newTestFileStore(t, path)
	require.NoError(t, store.WriteFile(path, []byte(cliSubsystemSeedConfig), 0o600))

	previousWindow := daemonConfirmWindow.Swap(nil)
	t.Cleanup(func() { daemonConfirmWindow.Store(previousWindow) })
	win := startConfirmWindow(store, path, func() error { return nil })
	t.Cleanup(func() { stopConfirmWindow(win) })

	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := gossh.NewSignerFromKey(private)
	require.NoError(t, err)
	keyBlock, err := gossh.MarshalPrivateKey(private, "test cli subsystem host")
	require.NoError(t, err)
	hostPath := filepath.Join(dir, "ssh-host-key")
	require.NoError(t, store.WriteFile(hostPath, pem.EncodeToMemory(keyBlock), 0o600))

	hash, err := bcrypt.GenerateFromPassword([]byte(cliSubsystemTestPassword), bcrypt.MinCost)
	require.NoError(t, err)
	publicKey := aaa.SSHPublicKey{
		Name: "cli-test",
		Type: signer.PublicKey().Type(),
		Key:  base64.StdEncoding.EncodeToString(signer.PublicKey().Marshal()),
	}

	policyText := strings.ReplaceAll(cliSubsystemPolicyTemplate, "@HASH@", string(hash))
	policyTree, err := zeconfig.ParseTreeWithYANG(policyText, nil)
	require.NoError(t, err)
	authzStore, err := infra.ExtractAuthzStore(policyTree)
	require.NoError(t, err)
	require.NotNil(t, authzStore)

	users := []authz.UserConfig{
		{Name: "admin", Hash: string(hash), PublicKeys: []aaa.SSHPublicKey{publicKey}, Profiles: []string{"admin"}},
		{Name: "viewer", Hash: string(hash), Profiles: []string{"viewer"}},
		{Name: "saver", Hash: string(hash), Profiles: []string{"saver"}},
		{Name: "observer", Hash: string(hash), Profiles: []string{"observer"}},
	}

	peerAddr := netip.MustParseAddr("192.0.2.2")
	reactor := &cliSubsystemTestReactor{
		peers: []plugin.PeerInfo{
			{
				Name:            "edge-1",
				Address:         peerAddr,
				AddressStr:      peerAddr.String(),
				LocalAS:         65001,
				PeerAS:          rpc.RemoteASOf(65002),
				State:           plugin.PeerStateConnecting,
				FSMState:        fsmstate.Connect,
				UpdatesReceived: 0,
			},
		},
	}

	apiServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	t.Cleanup(apiServer.Stop)
	require.NoError(t, apiServer.StartWithContext(t.Context()))

	auditRec := &cliSubsystemRecordingAudit{}
	f := &cliSubsystemTestFixture{
		apiServer:  apiServer,
		reactor:    reactor,
		store:      store,
		configPath: path,
		auditRec:   auditRec,
	}

	addressFile := filepath.Join(dir, "ssh.addr")
	owner := &configMutationOwner{}
	sshSrv := sshBuildImpl(&sshBuildInputs{
		Config:        infra.SSHExtractedConfig{Listen: "127.0.0.1:0", HostKeyPath: hostPath, HasConfig: true},
		Users:         users,
		Authenticator: &authz.LocalAuthenticator{Users: users},
		Authorizer:    authz.StoreAuthorizer{Store: authzStore},
		Recorder:      auditRec,
		Storage:       store,
		ConfigDir:     dir,
		ConfigPath:    path,
		EphemeralFile: addressFile,
		ConfigOwner:   owner,
		APIServer:     apiServer,
		ReloadWithOrigin: func(origin sourceaccess.CommitOrigin) error {
			f.originsMu.Lock()
			f.origins = append(f.origins, origin)
			f.originsMu.Unlock()
			return storage.PromoteCandidate(store, path)
		},
		Log: slogutil.Logger("ssh.cli-subsystem-test"),
	})
	require.NotNil(t, sshSrv, "production SSH builder did not start")
	f.sshSrv = sshSrv

	t.Cleanup(func() {
		f.stoppedLock.Lock()
		alreadyStopped := f.stopped
		f.stoppedLock.Unlock()
		if alreadyStopped {
			return
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = sshSrv.Stop(shutdownCtx)
	})

	addrBytes, err := os.ReadFile(addressFile)
	require.NoError(t, err)
	host, port, err := net.SplitHostPort(string(addrBytes))
	require.NoError(t, err)
	f.host = host
	f.port = port
	return f
}

func (f *cliSubsystemTestFixture) openSession(t *testing.T, username string) *protocol.ClientSession {
	t.Helper()
	creds := sshclient.Credentials{
		Host:     f.host,
		Port:     f.port,
		Username: username,
		Auth:     cliSubsystemTestPassword,
	}
	ch, client, err := sshclient.OpenCLISubsystem(t.Context(), creds)
	require.NoError(t, err, "OpenCLISubsystem(%s)", username)

	sess, err := protocol.NewClientSession(ch)
	require.NoError(t, err, "NewClientSession(%s)", username)
	t.Cleanup(func() {
		_ = sess.Close()
		_ = ch.Close()
		_ = client.Close()
	})
	return sess
}

func (f *cliSubsystemTestFixture) commitOrigins() []sourceaccess.CommitOrigin {
	f.originsMu.Lock()
	defer f.originsMu.Unlock()
	return slices.Clone(f.origins)
}

// VALIDATES: AC-2, AC-3, AC-4, AC-5, AC-6, AC-7 -- OpenCLISubsystem connects to
// the hub SSH server, negotiates hello/schema, runs operational commands/completions/
// history with RBAC + secret masking, drives the config editor via tree-delta and
// CommitOrigin(SupportsConfirm=true), enforces RBAC and bounds on multiplexed
// !<sid> streams, and drains cleanly on sshSrv.Stop.
func TestCLISubsystemEndToEndOverSSH(t *testing.T) {
	f := newCLISubsystemTestFixture(t)

	t.Run("hello_and_schema", func(t *testing.T) {
		sess := f.openSession(t, "admin")

		mismatch, err := sess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
			SchemaHash:      "stale-hash-mismatch",
			Gzip:            true,
		})
		require.NoError(t, err)
		assert.Equal(t, version.Release(), mismatch.ServerVersion)
		assert.Equal(t, "admin", mismatch.User)
		assert.False(t, mismatch.SchemaMatch)
		assert.NotEmpty(t, mismatch.SchemaHash)
		assert.NotEmpty(t, mismatch.SessionID)
		assert.True(t, mismatch.CanConfig)
		assert.True(t, mismatch.CanConfigEdit)
		assert.True(t, mismatch.RecoverableSecrets)

		schema, err := sess.SchemaGet(t.Context(), protocol.SchemaGetRequest{Gzip: true})
		require.NoError(t, err)
		assert.Equal(t, mismatch.SchemaHash, schema.SchemaHash)
		assert.NotEmpty(t, schema.Commands)
		assert.NotEmpty(t, schema.YANGSchema)

		matched, err := sess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
			SchemaHash:      schema.SchemaHash,
		})
		require.NoError(t, err)
		assert.Equal(t, version.Release(), matched.ServerVersion)
		assert.True(t, matched.SchemaMatch)
		assert.Equal(t, schema.SchemaHash, matched.SchemaHash)
	})

	t.Run("cmd_exec_complete_and_rbac", func(t *testing.T) {
		adminSess := f.openSession(t, "admin")
		_, err := adminSess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
		})
		require.NoError(t, err)

		execResp, err := adminSess.CmdExec(t.Context(), protocol.CmdExecRequest{Line: "show version"})
		require.NoError(t, err)
		assert.Equal(t, "ok", execResp.Status)
		assert.NotEmpty(t, execResp.Text)

		cfgSwitch, err := adminSess.CmdExec(t.Context(), protocol.CmdExecRequest{Line: "configure"})
		require.NoError(t, err)
		assert.Equal(t, "ok", cfgSwitch.Status)
		assert.Equal(t, "configure", cfgSwitch.ChangedMode)

		compResp, err := adminSess.CmdComplete(t.Context(), protocol.CmdCompleteRequest{
			Line: "show ",
			Mode: sshclient.CLIModeCommand,
		})
		require.NoError(t, err)
		var compTexts []string
		for _, c := range compResp.Candidates {
			compTexts = append(compTexts, c.Text)
		}
		assert.Contains(t, compTexts, "version")

		obsSess := f.openSession(t, "observer")
		_, err = obsSess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
		})
		require.NoError(t, err)

		deniedResp, err := obsSess.CmdExec(t.Context(), protocol.CmdExecRequest{Line: "show bgp"})
		require.NoError(t, err)
		assert.Equal(t, "error", deniedResp.Status)
		require.NotNil(t, deniedResp.Error, "RBAC refusal must carry 3-part opererr payload")
		assert.NotEmpty(t, deniedResp.Error.Problem)
		assert.NotEmpty(t, deniedResp.Error.Why)
		assert.NotEmpty(t, deniedResp.Error.Fix)
	})

	t.Run("secret_masking_and_history", func(t *testing.T) {
		viewerSess := f.openSession(t, "viewer")
		viewerHello, err := viewerSess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
		})
		require.NoError(t, err)
		assert.True(t, viewerHello.CanConfig)
		assert.False(t, viewerHello.CanConfigEdit)
		assert.False(t, viewerHello.RecoverableSecrets)

		viewerEnter, err := viewerSess.ConfigEnter(t.Context(), protocol.ConfigEnterRequest{})
		require.NoError(t, err)
		assert.False(t, viewerEnter.RecoverableSecrets)
		viewerText := strings.Join(viewerEnter.Lines, "\n")
		assert.Contains(t, viewerText, zeconfig.SecretDataPlaceholder)
		assert.NotContains(t, viewerText, cliSubsystemTestSecret)

		blockedEdit, err := viewerSess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "set system host blocked-edit",
			Generation: viewerEnter.Generation,
		})
		require.NoError(t, err)
		require.NotNil(t, blockedEdit.Error, "viewer without config set permission must be denied")

		adminSess := f.openSession(t, "admin")
		_, err = adminSess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeEdit,
		})
		require.NoError(t, err)

		adminEnter, err := adminSess.ConfigEnter(t.Context(), protocol.ConfigEnterRequest{})
		require.NoError(t, err)
		assert.True(t, adminEnter.RecoverableSecrets)
		adminText := strings.Join(adminEnter.Lines, "\n")
		assert.Contains(t, adminText, "$9$")
		assert.NotContains(t, adminText, zeconfig.SecretDataPlaceholder)
		assert.NotContains(t, adminText, cliSubsystemTestSecret)

		rotateResp, err := adminSess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       `set environment api-server token "` + cliSubsystemTestRotated + `"`,
			Generation: adminEnter.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, rotateResp.Error)

		histResp, err := adminSess.CmdHistory(t.Context(), protocol.CmdHistoryRequest{Mode: "config"})
		require.NoError(t, err)
		require.NotEmpty(t, histResp.Entries)
		joinedHist := strings.Join(histResp.Entries, "\n")
		assert.Contains(t, joinedHist, "<redacted>")
		assert.NotContains(t, joinedHist, cliSubsystemTestRotated)

		discardResp, err := adminSess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "discard all",
			Generation: rotateResp.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, discardResp.Error)

		exitResp, err := adminSess.ConfigExit(t.Context(), protocol.ConfigExitRequest{SessionID: adminEnter.SessionID})
		require.NoError(t, err)
		assert.True(t, exitResp.Exited)
	})

	t.Run("content_refused_for_non_load_commands", func(t *testing.T) {
		saverSess := f.openSession(t, "saver")
		_, err := saverSess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeEdit,
		})
		require.NoError(t, err)

		enterResp, err := saverSess.ConfigEnter(t.Context(), protocol.ConfigEnterRequest{})
		require.NoError(t, err)

		attachedContent := "set system host hijacked-host\n"
		for _, line := range []string{"delete system host", "top delete system host"} {
			resp, execErr := saverSess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
				Line:       line,
				Content:    &attachedContent,
				Generation: enterResp.Generation,
			})
			require.NoError(t, execErr)
			require.NotNil(t, resp.Error, "%q with attached content must return a 3-part opererr refusal", line)
			assert.NotEmpty(t, resp.Error.Problem)
			assert.NotEmpty(t, resp.Error.Why)
			assert.NotEmpty(t, resp.Error.Fix)
			assert.Equal(t, enterResp.Generation, resp.Generation)
		}

		treeResp, err := saverSess.ConfigTree(t.Context(), protocol.ConfigTreeRequest{})
		require.NoError(t, err)
		assert.Contains(t, strings.Join(treeResp.Lines, "\n"), "seed-host")
		assert.NotContains(t, strings.Join(treeResp.Lines, "\n"), "hijacked-host")

		activeBytes, err := f.store.ReadFile(f.configPath)
		require.NoError(t, err)
		assert.Contains(t, string(activeBytes), "seed-host")
		assert.NotContains(t, string(activeBytes), "hijacked-host")

		exitResp, err := saverSess.ConfigExit(t.Context(), protocol.ConfigExitRequest{SessionID: enterResp.SessionID})
		require.NoError(t, err)
		assert.True(t, exitResp.Exited)
	})

	t.Run("editor_lifecycle_and_tree_deltas", func(t *testing.T) {
		syncMirror := func(t *testing.T, sess *protocol.ClientSession) []string {
			t.Helper()
			lines, _, _, needsResync := sess.ConfigMirror()
			if needsResync {
				treeResp, err := sess.ConfigTree(t.Context(), protocol.ConfigTreeRequest{Gzip: true})
				require.NoError(t, err)
				lines, _, _, needsResync = sess.ConfigMirror()
				assert.False(t, needsResync)
				assert.Equal(t, treeResp.Lines, lines)
			}
			return lines
		}

		sess := f.openSession(t, "admin")
		_, err := sess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeEdit,
		})
		require.NoError(t, err)

		enterResp, err := sess.ConfigEnter(t.Context(), protocol.ConfigEnterRequest{})
		require.NoError(t, err)
		mirrorLines, mirrorGen, mirrorHash, needsResync := sess.ConfigMirror()
		assert.False(t, needsResync)
		assert.Equal(t, enterResp.Generation, mirrorGen)
		assert.Equal(t, protocol.HashLines(enterResp.Lines), mirrorHash)
		assert.Equal(t, enterResp.Lines, mirrorLines)

		setResp, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "set system host edge-one",
			Generation: enterResp.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, setResp.Error)
		require.NotNil(t, setResp.TreeDelta)
		mirrorLines, mirrorGen, _, needsResync = sess.ConfigMirror()
		assert.False(t, needsResync)
		assert.Equal(t, setResp.Generation, mirrorGen)
		assert.Contains(t, strings.Join(mirrorLines, "\n"), "edge-one")

		deactResp, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "deactivate system host",
			Generation: setResp.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, deactResp.Error)
		mirrorLines = syncMirror(t, sess)
		assert.Contains(t, strings.Join(mirrorLines, "\n"), "inactive")

		discardResp, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "discard all",
			Generation: deactResp.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, discardResp.Error)
		mirrorLines = syncMirror(t, sess)
		assert.Contains(t, strings.Join(mirrorLines, "\n"), "seed-host")
		assert.NotContains(t, strings.Join(mirrorLines, "\n"), "edge-one")

		editOne, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "set system host committed-one",
			Generation: discardResp.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, editOne.Error)
		syncMirror(t, sess)

		commitOne, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "commit now",
			Generation: editOne.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, commitOne.Error)
		syncMirror(t, sess)

		origins := f.commitOrigins()
		require.NotEmpty(t, origins)
		lastOrigin := origins[len(origins)-1]
		assert.Equal(t, sourceaccess.SurfaceSSH, lastOrigin.Surface)
		assert.True(t, lastOrigin.SupportsConfirm, "SSH subsystem commits must report SupportsConfirm=true")

		activeBytes, err := f.store.ReadFile(f.configPath)
		require.NoError(t, err)
		assert.Contains(t, string(activeBytes), "committed-one")

		var hasCommitAudit bool
		for _, entry := range f.auditRec.snapshot() {
			if entry.Surface == audit.SSH && entry.Action == audit.ActionConfigCommit && entry.Outcome == audit.OutcomeSuccess {
				hasCommitAudit = true
				break
			}
		}
		assert.True(t, hasCommitAudit, "SSH commit must produce audit.ActionConfigCommit record")

		editTwo, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "set system host committed-two",
			Generation: commitOne.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, editTwo.Error)
		syncMirror(t, sess)
		commitTwo, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "commit now",
			Generation: editTwo.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, commitTwo.Error)
		syncMirror(t, sess)

		// Transactional storage.PromoteCandidate records the currently active
		// committed-two version at index 1 and the previous committed-one version
		// at index 2.
		rbResp, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "rollback 2",
			Generation: commitTwo.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, rbResp.Error)
		mirrorLines = syncMirror(t, sess)
		assert.Contains(t, strings.Join(mirrorLines, "\n"), "committed-one")

		commitRb, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{
			Line:       "commit now",
			Generation: rbResp.Generation,
		})
		require.NoError(t, err)
		require.Nil(t, commitRb.Error)

		treeResp, err := sess.ConfigTree(t.Context(), protocol.ConfigTreeRequest{Gzip: true})
		require.NoError(t, err)
		mirrorLines, _, _, needsResync = sess.ConfigMirror()
		assert.False(t, needsResync)
		assert.Equal(t, treeResp.Lines, mirrorLines)

		exitResp, err := sess.ConfigExit(t.Context(), protocol.ConfigExitRequest{SessionID: enterResp.SessionID})
		require.NoError(t, err)
		assert.True(t, exitResp.Exited)
	})

	t.Run("streams_and_rbac_and_limits", func(t *testing.T) {
		adminSess := f.openSession(t, "admin")
		_, err := adminSess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
		})
		require.NoError(t, err)

		if plugindispatch.IsStreamingCommand("monitor bgp") {
			dashStream, openResp, dashErr := adminSess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
				Kind:    protocol.StreamKindDashboard,
				Command: "monitor bgp",
			})
			require.NoError(t, dashErr)
			require.NotEmpty(t, openResp.Snapshot)

			f.reactor.setPeerState(plugin.PeerStateEstablished, 7)

			recvCtx, recvCancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer recvCancel()
			for {
				data, ok, rErr := dashStream.Recv(recvCtx)
				require.NoError(t, rErr)
				require.True(t, ok, "dashboard stream ended before delivering state update")
				updated, applyErr := dashStream.ApplyDashboard(data)
				require.NoError(t, applyErr)
				if updated.PeersEstablished == 1 && len(updated.Peers) == 1 && updated.Peers[0].State == "established" {
					break
				}
			}

			closeResp, closeErr := adminSess.StreamClose(t.Context(), dashStream.StreamID())
			require.NoError(t, closeErr)
			assert.True(t, closeResp.Closed)
			endDrainCtx, endCancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer endCancel()
			_, stillOpen, drainErr := dashStream.Recv(endDrainCtx)
			require.NoError(t, drainErr)
			assert.False(t, stillOpen)
		}

		if plugindispatch.IsStreamingCommand("monitor event") {
			monStream, _, monErr := adminSess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
				Kind:    protocol.StreamKindMonitor,
				Command: "monitor event",
			})
			require.NoError(t, monErr)
			recvCtx, recvCancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer recvCancel()
			ev, ok, rErr := monStream.Recv(recvCtx)
			require.NoError(t, rErr)
			require.True(t, ok)
			assert.NotEmpty(t, ev.Payload)

			closeResp, closeErr := adminSess.StreamClose(t.Context(), monStream.StreamID())
			require.NoError(t, closeErr)
			assert.True(t, closeResp.Closed)
		}

		obsSess := f.openSession(t, "observer")
		_, err = obsSess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
		})
		require.NoError(t, err)
		if plugindispatch.IsStreamingCommand("monitor event") {
			_, _, deniedStreamErr := obsSess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
				Kind:    protocol.StreamKindMonitor,
				Command: "monitor event",
			})
			require.Error(t, deniedStreamErr, "observer must be refused monitor stream by RBAC")
		}
		_, _, deniedConfirmErr := obsSess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
			Kind: protocol.StreamKindConfirm,
		})
		require.Error(t, deniedConfirmErr, "observer without config access must be refused confirm stream")

		opened := make([]uint64, 0, protocol.MaxActiveStreams)
		for i := range protocol.MaxActiveStreams {
			cs, _, openErr := adminSess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
				Kind: protocol.StreamKindConfirm,
			})
			require.NoError(t, openErr, "stream %d within MaxActiveStreams should succeed", i+1)
			opened = append(opened, cs.StreamID())
		}
		_, _, limitErr := adminSess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
			Kind: protocol.StreamKindConfirm,
		})
		require.Error(t, limitErr, "opening more than MaxActiveStreams must be rejected")

		_, err = adminSess.StreamClose(t.Context(), opened[0])
		require.NoError(t, err)
		replacement, _, err := adminSess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
			Kind: protocol.StreamKindConfirm,
		})
		require.NoError(t, err, "closing one stream must free a slot below MaxActiveStreams")
		_, err = adminSess.StreamClose(t.Context(), replacement.StreamID())
		require.NoError(t, err)
		for _, sid := range opened[1:] {
			_, err = adminSess.StreamClose(t.Context(), sid)
			require.NoError(t, err)
		}
	})

	t.Run("server_stop_drains_active_sessions", func(t *testing.T) {
		sess := f.openSession(t, "admin")
		_, err := sess.Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeCommand,
		})
		require.NoError(t, err)
		_, _, err = sess.StreamOpen(t.Context(), protocol.StreamOpenRequest{
			Kind: protocol.StreamKindConfirm,
		})
		require.NoError(t, err)

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = f.sshSrv.Stop(shutdownCtx)
		f.stoppedLock.Lock()
		f.stopped = true
		f.stoppedLock.Unlock()
		require.NoError(t, err, "sshSrv.Stop must drain active ze-cli sessions cleanly")
	})
}

// VALIDATES: applyModelResultLocked unpacks tea.BatchMsg into a bounded
// worklist, skips nil/cli.TimerMsg/tea.QuitMsg results, feeds remaining
// messages to cli.Model.Update, and stops after maxModelCmdSteps steps.
func TestApplyModelResultLockedUnpacksBatchAndBoundsSteps(t *testing.T) {
	ed, err := cli.NewEditorFromContent([]byte("set system host batch-test\n"), "")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, ed.Close()) })

	model, err := cli.NewModel(ed, cli.FilesystemAuthorityDaemon)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, model.Close()) })

	e := &cliSubsystemEditor{model: model}
	e.mu.Lock()
	defer e.mu.Unlock()

	timerRan := false
	quitRan := false
	applied := 0
	batchCmd := tea.Batch(
		nil,
		func() tea.Msg { return nil },
		func() tea.Msg {
			timerRan = true
			return cli.TimerMsg{}
		},
		func() tea.Msg {
			quitRan = true
			return tea.QuitMsg{}
		},
		func() tea.Msg {
			applied++
			return tea.KeyPressMsg{Text: "a"}
		},
	)
	e.applyModelResultLocked(model, batchCmd)
	assert.True(t, timerRan)
	assert.True(t, quitRan)
	assert.Equal(t, 1, applied)
	assert.Equal(t, "a", e.model.InputValue())

	steps := 0
	excess := make([]tea.Cmd, maxModelCmdSteps+8)
	for i := range excess {
		excess[i] = func() tea.Msg {
			steps++
			return nil
		}
	}
	e.applyModelResultLocked(e.model, func() tea.Msg {
		return tea.BatchMsg(excess)
	})
	assert.Equal(t, maxModelCmdSteps-1, steps)
}
