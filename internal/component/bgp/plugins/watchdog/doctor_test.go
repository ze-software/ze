// Design: docs/architecture/doctor-and-health-checks.md -- unit tests for bgp-watchdog doctor checks, config refusals, and transient events.
// Related: doctor.go -- runtime and post-config checks for bgp-watchdog.
// Related: server.go, config.go, config_tx.go, watchdog.go -- refusal and session-ready reporting sites.

package watchdog

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testWatchdogPeer   = "10.0.0.1"
	testWatchdogPool   = "dns"
	testCodeAttrPrefix = "code="
)

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type fakeIssuePublisher struct {
	mu     sync.Mutex
	raised []sdk.Issue
}

func (p *fakeIssuePublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raised = append(p.raised, issue)
	p.mu.Unlock()
	return nil
}

func (p *fakeIssuePublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

func (p *fakeIssuePublisher) issues() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]sdk.Issue, len(p.raised))
	copy(out, p.raised)
	return out
}

func captureWatchdogLogs(t *testing.T) *syncLogBuffer {
	t.Helper()
	prev := logger()
	buf := &syncLogBuffer{}
	setLogger(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { setLogger(prev) })
	return buf
}

func startTestIssueQueue(t *testing.T) (*fakeIssuePublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &fakeIssuePublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	return pub, q
}

// TestDoctorWatchdogRegistration verifies that bgp-watchdog registers its
// post-config doctor check, InProcessConfigVerifier, and runtime check contract.
//
// VALIDATES: AC-57 registration and AC-18 runtime check dispatch contract.
// PREVENTS: missing post-config registration, missing offline verifier, or unknown-check acceptance.
func TestDoctorWatchdogRegistration(t *testing.T) {
	for _, code := range []string{
		codeDoctorBGPWatchdogRefused,
		codeDoctorBGPWatchdogRouteDropped,
	} {
		require.NotNil(t, diagnostic.Lookup(code), "doctor code %s must be registered", code)
	}

	reg := registry.Lookup(watchdogPluginName)
	require.NotNil(t, reg)
	require.NotNil(t, reg.InProcessConfigVerifier, "bgp-watchdog must register InProcessConfigVerifier")

	found := false
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != watchdogConfigDoctorName {
			continue
		}
		found = true
		assert.Equal(t, watchdogPluginName, check.PluginName)
		assert.Equal(t, rpc.DoctorPhasePostConfig, check.Phase)
		assert.Equal(t, []string{codeDoctorBGPWatchdogRouteDropped}, check.Codes)
		require.NotNil(t, check.Check)
	}
	require.True(t, found, "bgp-watchdog must register post-config check %s", watchdogConfigDoctorName)

	decls := watchdogDoctorDeclarations()
	require.Len(t, decls, 1)
	assert.Equal(t, watchdogRuntimeDoctorName, decls[0].Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, decls[0].Phase)
	assert.Equal(t, []string{codeDoctorBGPSessionReadyFailed}, decls[0].Codes)

	srv := newWatchdogServer(func(_, _ string) error { return nil }, nil)
	_, err := srv.doctorCheck("nonexistent-check")
	require.Error(t, err)
}

// TestDoctorWatchdogRefused proves AC-56: when the engine refuses a watchdog
// announce or withdraw, bgp-watchdog logs with codeDoctorBGPWatchdogRefused,
// raises one transient event per failed batch naming peer, pool, and reason,
// and emits the bus receive grant line when a bus grant caused the refusal.
//
// VALIDATES: AC-56 refusal logging, issuequeue event delivery, batch dedup, and bus-grant fix formatting.
// PREVENTS: silent engine refusals, per-route event floods, or generic fixes on bus-grant denials.
func TestDoctorWatchdogRefused(t *testing.T) {
	logs := captureWatchdogLogs(t)
	pub, q := startTestIssueQueue(t)

	var sendErr error
	srv := newWatchdogServer(func(_, _ string) error {
		return sendErr
	}, nil)
	srv.issues = q

	// Pool with two routes so we also verify one raise per failed batch (not per route).
	pools := newPoolSet()
	require.NoError(t, pools.AddRoute(testWatchdogPool, newPoolEntry(
		"10.0.0.0/24#0",
		"update text nlri add 10.0.0.0/24",
		"update text nlri del 10.0.0.0/24",
	)))
	require.NoError(t, pools.AddRoute(testWatchdogPool, newPoolEntry(
		"10.0.1.0/24#0",
		"update text nlri add 10.0.1.0/24",
		"update text nlri del 10.0.1.0/24",
	)))
	srv.mu.Lock()
	srv.peerPools[testWatchdogPeer] = pools
	srv.peerUp[testWatchdogPeer] = true
	srv.mu.Unlock()

	// Case 1: bus grant refusal on announce.
	sendErr = errors.New("bus send refused: /bus/endpoint/bgp-watchdog may not send bgp:update to /bus/peer/10.0.0.1")
	_, _, err := srv.handleCommand(commandRequestWatchdogAnnounce, []string{testWatchdogPool}, testWatchdogPeer)
	require.NoError(t, err)

	// Case 2: non-bus refusal on withdraw.
	sendErr = errors.New("peer session not established")
	_, _, err = srv.handleCommand(commandRequestWatchdogWithdraw, []string{testWatchdogPool}, testWatchdogPeer)
	require.NoError(t, err)

	// Case 3: clean announce raises no additional event.
	sendErr = nil
	_, _, err = srv.handleCommand(commandRequestWatchdogAnnounce, []string{testWatchdogPool}, testWatchdogPeer)
	require.NoError(t, err)

	q.Flush()

	issues := pub.issues()
	require.Len(t, issues, 2, "expected one raise per refused batch, not per route")

	wantBusFix := "bus { receive { allow bgp:update; message bgp:update { from /bus/endpoint/bgp-watchdog; } } }"
	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, codeDoctorBGPWatchdogRefused, issues[0].Code)
	assert.Equal(t, testWatchdogPeer+"/"+testWatchdogPool, issues[0].Subject)
	assert.Contains(t, issues[0].Message, testWatchdogPeer)
	assert.Contains(t, issues[0].Message, testWatchdogPool)
	assert.Contains(t, issues[0].Message, "bus send refused")
	assert.Equal(t, wantBusFix, issues[0].Fix)

	assert.Equal(t, rpc.ReportError, issues[1].Severity)
	assert.Equal(t, codeDoctorBGPWatchdogRefused, issues[1].Code)
	assert.Equal(t, testWatchdogPeer+"/"+testWatchdogPool, issues[1].Subject)
	assert.Contains(t, issues[1].Message, testWatchdogPeer)
	assert.Contains(t, issues[1].Message, testWatchdogPool)
	assert.Contains(t, issues[1].Message, "withdraw")
	assert.Contains(t, issues[1].Message, "not established")
	assert.Equal(t, "ze show bgp peer | limit ip "+testWatchdogPeer, issues[1].Fix)

	assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPWatchdogRefused)
}

// TestWatchdogRouteRefusedAtVerify proves AC-57 and AC-76: verify and commit
// refuse watchdog routes with duplicate keys or unknown address families,
// naming route and reason. Stage 2 configure accepts a duplicate route, loads
// no pool for its peer and logs the route code. Configure still refuses an
// unreadable value under the config-plugin-verify code. The post-config doctor
// check reports SeverityError for ze doctor config.
//
// VALIDATES: AC-57 exact-or-reject verify refusal and post-config doctor check, plus AC-76 config-plugin-verify code.
// PREVENTS: silently dropping duplicate or unknown-family watchdog routes at commit or missing them in ze doctor config.
func TestWatchdogRouteRefusedAtVerify(t *testing.T) {
	logs := captureWatchdogLogs(t)

	dupJSON := `{
		"bgp": {
			"peer": {
				"peer1": {
					"connection": {"remote": {"ip": "10.0.0.1"}},
					"update": {
						"u1": {
							"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
							"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
							"watchdog": {"name": "dns"}
						},
						"u2": {
							"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
							"nlri": {"ipv4/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
							"watchdog": {"name": "dns"}
						}
					}
				}
			}
		}
	}`
	unknownFamJSON := `{
		"bgp": {
			"peer": {
				"peer1": {
					"connection": {"remote": {"ip": "10.0.0.1"}},
					"update": {
						"u1": {
							"attribute": {"origin": "igp", "next-hop": "1.2.3.4"},
							"nlri": {"bogus/unicast": {"operation": "add", "ipv4-prefix": ["10.0.0.0/24"]}},
							"watchdog": {"name": "dns"}
						}
					}
				}
			}
		}
	}`

	srv := newWatchdogServer(func(_, _ string) error { return nil }, nil)
	tx := &watchdogConfigTx{srv: srv}

	// Duplicate route refused at verify and InProcessConfigVerifier. The start
	// (configure) accepts it and loads no pool for the peer.
	dupSections := []sdk.ConfigSection{{Root: configRootBGP, Data: dupJSON}}
	err := tx.verify(dupSections)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "10.0.0.0/24")
	assert.Contains(t, err.Error(), "duplicate")

	err = verifyWatchdogConfig(dupSections)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate")

	err = tx.configure(dupSections)
	require.NoError(t, err)
	assert.Empty(t, srv.peerPools)
	assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPWatchdogRouteDropped)

	// A withdraw value that is no boolean still refuses the start (AC-76).
	badWithdraw := []sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{"peer":{"peer1":{` +
		`"connection":{"remote":{"ip":"10.0.0.1"}},` +
		`"update":{"u1":{"watchdog":{"name":"dns","withdraw":"maybe"}}}}}}}`}}
	err = tx.configure(badWithdraw)
	require.Error(t, err)
	assert.Contains(t, logs.String(), testCodeAttrPrefix+diagnostic.CodeConfigPluginVerify)

	// Unknown family refused at verify and InProcessConfigVerifier.
	unknownSections := []sdk.ConfigSection{{Root: configRootBGP, Data: unknownFamJSON}}
	err = tx.verify(unknownSections)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bogus/unicast")
	assert.Contains(t, err.Error(), "10.0.0.0/24")
	assert.Contains(t, err.Error(), "unknown address family")

	err = verifyWatchdogConfig(unknownSections)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bogus/unicast")

	// Post-config doctor check on subtree reports SeverityError for both faults.
	dupSubtree := map[string]any{
		"peer": map[string]any{
			"peer1": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": testWatchdogPeer}},
				"update": map[string]any{
					"u1": map[string]any{
						"nlri":     map[string]any{"ipv4/unicast": map[string]any{"operation": "add", "ipv4-prefix": []string{"10.0.0.0/24"}}},
						"watchdog": map[string]any{"name": testWatchdogPool},
					},
					"u2": map[string]any{
						"nlri":     map[string]any{"ipv4/unicast": map[string]any{"operation": "add", "ipv4-prefix": []string{"10.0.0.0/24"}}},
						"watchdog": map[string]any{"name": testWatchdogPool},
					},
					"u3": map[string]any{
						"nlri":     map[string]any{"bogus/unicast": map[string]any{"operation": "add", "ipv4-prefix": []string{"10.0.2.0/24"}}},
						"watchdog": map[string]any{"name": testWatchdogPool},
					},
				},
			},
		},
	}
	findings := watchdogRouteConfigFindings(dupSubtree)
	require.Len(t, findings, 2)

	assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
	assert.Contains(t, findings[0].Message, "duplicate route")
	assert.Contains(t, findings[0].Message, "10.0.0.0/24")
	assert.Equal(t, fixConfigValidate, findings[0].Fix)

	assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[1].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[1].Severity)
	assert.Contains(t, findings[1].Message, "bogus/unicast")
	assert.Contains(t, findings[1].Message, "10.0.2.0/24")
	assert.Equal(t, fixConfigValidate, findings[1].Fix)

	// Post-config doctor check on parsed *config.Tree: clean and duplicate configs.
	assert.Empty(t, checkWatchdogRoutesConfig(registry.DoctorCheckContext{}))

	cleanConf := `
bgp {
	peer peer1 {
		connection {
			remote { ip 10.0.0.1 }
			local { ip 10.0.0.2 }
		}
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
		}
		update {
			attribute { origin igp; next-hop 1.2.3.4; }
			nlri { ipv4/unicast add 10.0.0.0/24; }
			watchdog { name dns; withdraw true; }
		}
	}
}
`
	cleanTree, err := config.ParseTreeWithYANG(cleanConf, nil)
	require.NoError(t, err)
	assert.Empty(t, checkWatchdogRoutesConfig(registry.DoctorCheckContext{Tree: cleanTree}))

	dupConf := `
bgp {
	peer peer1 {
		connection {
			remote { ip 10.0.0.1 }
			local { ip 10.0.0.2 }
		}
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
		}
		update {
			attribute { origin igp; next-hop 1.2.3.4; }
			nlri { ipv4/unicast add 10.0.0.0/24 10.0.0.0/24; }
			watchdog { name dns; withdraw true; }
		}
	}
}
`
	dupTree, err := config.ParseTreeWithYANG(dupConf, nil)
	require.NoError(t, err)
	treeFindings := checkWatchdogRoutesConfig(registry.DoctorCheckContext{Tree: dupTree})
	require.Len(t, treeFindings, 1)
	assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, treeFindings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), treeFindings[0].Severity)
	assert.Contains(t, treeFindings[0].Message, "10.0.0.0/24")
	assert.Equal(t, fixConfigValidate, treeFindings[0].Fix)
}

// TestWatchdogRouteConfigFindingsGlobalUpdate verifies that the post-config
// doctor check inspects global bgp.update watchdog blocks for both standalone
// and grouped peers.
//
// VALIDATES: Valid global watchdog routes produce zero findings, while unknown families, invalid NLRIs, and global/group or global/peer duplicates produce codeDoctorBGPWatchdogRouteDropped error findings.
// PREVENTS: ze doctor missing invalid or duplicate watchdog routes declared at global bgp.update scope.
func TestWatchdogRouteConfigFindingsGlobalUpdate(t *testing.T) {
	const (
		globalPool     = "global-wd"
		globalPrefix   = "10.0.10.0/24"
		peer2Addr      = "10.0.0.2"
		ipv4FamilyName = "ipv4/unicast"
	)

	t.Run("valid global watchdog route produces no findings", func(t *testing.T) {
		subtree := map[string]any{
			"update": map[string]any{
				"u1": map[string]any{
					"nlri":     map[string]any{ipv4FamilyName: map[string]any{"operation": "add", "ipv4-prefix": []string{globalPrefix}}},
					"watchdog": map[string]any{"name": globalPool},
				},
			},
			"peer": map[string]any{
				"peer1": map[string]any{
					"connection": map[string]any{"remote": map[string]any{"ip": testWatchdogPeer}},
				},
			},
			"group": map[string]any{
				"g1": map[string]any{
					"peer": map[string]any{
						"peer2": map[string]any{
							"connection": map[string]any{"remote": map[string]any{"ip": peer2Addr}},
						},
					},
				},
			},
		}
		assert.Empty(t, watchdogRouteConfigFindings(subtree))
	})

	t.Run("unknown family and invalid NLRI in global watchdog report errors", func(t *testing.T) {
		subtree := map[string]any{
			"update": map[string]any{
				"u1": map[string]any{
					"nlri":     map[string]any{"bogus/unicast": map[string]any{"operation": "add", "ipv4-prefix": []string{"10.0.2.0/24"}}},
					"watchdog": map[string]any{"name": globalPool},
				},
				"u2": map[string]any{
					"nlri":     map[string]any{ipv4FamilyName: map[string]any{"operation": "bogus", "ipv4-prefix": []string{"10.0.3.0/24"}}},
					"watchdog": map[string]any{"name": globalPool},
				},
			},
			"peer": map[string]any{
				"peer1": map[string]any{
					"connection": map[string]any{"remote": map[string]any{"ip": testWatchdogPeer}},
				},
			},
		}
		findings := watchdogRouteConfigFindings(subtree)
		require.Len(t, findings, 2)

		assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
		assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
		assert.Contains(t, findings[0].Message, "bogus/unicast")
		assert.Contains(t, findings[0].Message, "10.0.2.0/24")
		assert.Equal(t, fixConfigValidate, findings[0].Fix)

		assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[1].Code)
		assert.Equal(t, string(diagnostic.SeverityError), findings[1].Severity)
		assert.Contains(t, findings[1].Message, "invalid NLRI")
		assert.Equal(t, fixConfigValidate, findings[1].Fix)
	})

	t.Run("duplicate route between global and group reports error", func(t *testing.T) {
		subtree := map[string]any{
			"update": map[string]any{
				"u1": map[string]any{
					"nlri":     map[string]any{ipv4FamilyName: map[string]any{"operation": "add", "ipv4-prefix": []string{globalPrefix}}},
					"watchdog": map[string]any{"name": globalPool},
				},
			},
			"group": map[string]any{
				"g1": map[string]any{
					"update": map[string]any{
						"u2": map[string]any{
							"nlri":     map[string]any{ipv4FamilyName: map[string]any{"operation": "add", "ipv4-prefix": []string{globalPrefix}}},
							"watchdog": map[string]any{"name": globalPool},
						},
					},
					"peer": map[string]any{
						"peer1": map[string]any{
							"connection": map[string]any{"remote": map[string]any{"ip": testWatchdogPeer}},
						},
					},
				},
			},
		}
		findings := watchdogRouteConfigFindings(subtree)
		require.Len(t, findings, 1)

		assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
		assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
		assert.Contains(t, findings[0].Message, "duplicate route")
		assert.Contains(t, findings[0].Message, globalPrefix)
		assert.Equal(t, fixConfigValidate, findings[0].Fix)
	})

	t.Run("duplicate route between global and peer reports error", func(t *testing.T) {
		subtree := map[string]any{
			"update": map[string]any{
				"u1": map[string]any{
					"nlri":     map[string]any{ipv4FamilyName: map[string]any{"operation": "add", "ipv4-prefix": []string{globalPrefix}}},
					"watchdog": map[string]any{"name": globalPool},
				},
			},
			"peer": map[string]any{
				"peer1": map[string]any{
					"connection": map[string]any{"remote": map[string]any{"ip": testWatchdogPeer}},
					"update": map[string]any{
						"u2": map[string]any{
							"nlri":     map[string]any{ipv4FamilyName: map[string]any{"operation": "add", "ipv4-prefix": []string{globalPrefix}}},
							"watchdog": map[string]any{"name": globalPool},
						},
					},
				},
			},
		}
		findings := watchdogRouteConfigFindings(subtree)
		require.Len(t, findings, 1)

		assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
		assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
		assert.Contains(t, findings[0].Message, "duplicate route")
		assert.Contains(t, findings[0].Message, globalPrefix)
		assert.Equal(t, fixConfigValidate, findings[0].Fix)
	})

	t.Run("checkWatchdogRoutesConfig inspects YANG-parsed global update block", func(t *testing.T) {
		const globalDupConf = `
bgp {
	update {
		nlri { ipv4/unicast add 10.0.10.0/24; }
		watchdog { name global-wd; }
	}
	peer peer1 {
		connection {
			remote { ip 10.0.0.1 }
			local { ip 10.0.0.2 }
		}
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
		}
		update {
			nlri { ipv4/unicast add 10.0.10.0/24; }
			watchdog { name global-wd; }
		}
	}
}
`
		tree, err := config.ParseTreeWithYANG(globalDupConf, nil)
		require.NoError(t, err)
		findings := checkWatchdogRoutesConfig(registry.DoctorCheckContext{Tree: tree})
		require.Len(t, findings, 1)
		assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[0].Code)
		assert.Contains(t, findings[0].Message, "duplicate route")
		assert.Contains(t, findings[0].Message, "10.0.10.0/24")
	})
}

// TestDoctorWatchdogSessionReadyFailed proves AC-18: when bgp-watchdog fails
// to deliver a session-ready report, it logs under
// codeDoctorBGPSessionReadyFailed, raises a transient event via issuequeue,
// reports the owed peer as SeverityWarning in its runtime check (saying delayed,
// not refused), and clears the owed state on success or peer reset.
//
// VALIDATES: AC-18 session-ready failure tracking, event raising, runtime check, and recovery clearing.
// PREVENTS: hidden fenced peer-up replays or stale owed entries after peer recovery or reset.
func TestDoctorWatchdogSessionReadyFailed(t *testing.T) {
	logs := captureWatchdogLogs(t)
	pub, q := startTestIssueQueue(t)

	var readyErr error
	srv := newWatchdogServer(func(_, _ string) error { return nil }, nil)
	srv.issues = q
	srv.sessionReadyErr = func(_ string, _ uint64) error {
		return readyErr
	}

	// Peer up with failing session-ready delivery.
	readyErr = errors.New("engine dispatch timeout")
	srv.handlePeerUp(testWatchdogPeer, "", 42)
	q.Flush()

	findings, err := srv.doctorCheck(watchdogRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Contains(t, findings[0].Message, testWatchdogPeer)
	assert.Contains(t, findings[0].Message, "delayed")
	assert.Contains(t, findings[0].Message, "engine dispatch timeout")
	assert.Equal(t, "ze request peer "+testWatchdogPeer+" teardown 4", findings[0].Fix)

	issues := pub.issues()
	require.Len(t, issues, 1)
	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, issues[0].Code)
	assert.Equal(t, testWatchdogPeer, issues[0].Subject)
	assert.Contains(t, issues[0].Message, "delayed")
	assert.Equal(t, "ze request peer "+testWatchdogPeer+" teardown 4", issues[0].Fix)
	assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPSessionReadyFailed)

	// Recovery 1: subsequent successful session-ready clears owed peer.
	readyErr = nil
	srv.handlePeerUp(testWatchdogPeer, "", 43)
	findings, err = srv.doctorCheck(watchdogRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	// Fail again, then Recovery 2: peer down/reset clears owed peer.
	readyErr = errors.New("dispatch refused")
	srv.handlePeerUp(testWatchdogPeer, "", 44)
	findings, err = srv.doctorCheck(watchdogRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)

	srv.handleStateDown(testWatchdogPeer)
	findings, err = srv.doctorCheck(watchdogRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)
}
