// Design: docs/architecture/doctor-and-health-checks.md -- doctor checks and coded reporting for bgp-rr.
// Related: doctor.go -- runtime health check, transient event helpers, and bgp-rr-attach-grants.
// Related: register.go -- post-config check registration.
// Related: replay_diagnostic.go -- existing bgp-rr-replay runtime check.

package rr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type doctorSyncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *doctorSyncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *doctorSyncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type doctorIssueCapture struct {
	mu     sync.Mutex
	issues []sdk.Issue
}

func (c *doctorIssueCapture) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	c.mu.Lock()
	c.issues = append(c.issues, issue)
	c.mu.Unlock()
	return nil
}

func (c *doctorIssueCapture) ClearIssue(context.Context, string, string) error {
	return nil
}

func (c *doctorIssueCapture) snapshot() []sdk.Issue {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]sdk.Issue, len(c.issues))
	copy(out, c.issues)
	return out
}

func captureRRDoctorLogs(t *testing.T) *doctorSyncBuf {
	t.Helper()
	logs := &doctorSyncBuf{}
	prev := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prev) })
	return logs
}

func startRRDoctorQueue(t *testing.T, rr *routeReflector) (*doctorIssueCapture, *issuequeue.Queue) {
	t.Helper()
	pub := &doctorIssueCapture{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	rr.issues = q
	return pub, q
}

func parseRRConfigTree(t *testing.T, text string) *config.Tree {
	t.Helper()
	tree, err := config.ParseTreeForValidation(text)
	require.NoError(t, err, "fixture config must parse cleanly")
	return tree
}

// TestDoctorReflectorCleanAndUnknownCheck verifies bgp-rr runtime check
// declarations, clean output on a healthy reflector, and operator error on an
// unknown check name.
//
// VALIDATES: rrDoctorDeclarations, doctorCheck, and registry registration of bgp-rr-attach-grants.
// PREVENTS: false-positive findings on a healthy reflector or duplicate check names across routes.
func TestDoctorReflectorCleanAndUnknownCheck(t *testing.T) {
	decls := rrDoctorDeclarations()
	require.Len(t, decls, 2)
	assert.Equal(t, replayDoctorName, decls[0].Name)
	assert.Equal(t, rrRuntimeDoctorName, decls[1].Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, decls[1].Phase)
	assert.ElementsMatch(t, []string{
		codeDoctorBGPRIBGateUnannounced,
		codeDoctorBGPReplayUnclaimed,
		codeDoctorBGPSessionReadyFailed,
	}, decls[1].Codes)

	reg := registry.Lookup(rrPluginName)
	require.NotNil(t, reg)
	require.Len(t, reg.DoctorChecks, 1)
	assert.Equal(t, rrAttachGrantsCheckName, reg.DoctorChecks[0].Name)
	assert.Equal(t, rpc.DoctorPhasePostConfig, reg.DoctorChecks[0].Phase)
	assert.Equal(t, []string{codeDoctorBGPRRGrantMissing}, reg.DoctorChecks[0].Codes)

	rr := &routeReflector{peers: make(map[peerIdentity]*peerState)}
	rows, err := rr.doctorCheck(rrRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, rows)

	_, err = rr.doctorCheck("bgp-rr-nonexistent")
	require.Error(t, err)
	assert.Contains(t, err.Error(), replayDoctorFix)
}

// TestDoctorReflectorAttachGrants proves AC-16: bgp-rr-attach-grants inspects
// standalone and group-inherited peer bus blocks referencing any endpoint that
// resolves to bgp-rr (in-daemon or forked alias), reporting Warning per peer
// with only the missing grant(s), their exact effects, and bus-block fix lines.
//
// VALIDATES: AC-16 (rr/register.go, rr/doctor.go checkReflectorAttachGrants).
// PREVENTS: reflector peers missing received-UPDATE or send grants from silently dropping reflected routes.
func TestDoctorReflectorAttachGrants(t *testing.T) {
	t.Run("no bgp-rr endpoint configured produces no findings", func(t *testing.T) {
		tree := parseRRConfigTree(t, `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000 } }
	peer p1 {
		connection { remote { ip 192.0.2.1 } local { ip auto } }
		session { asn { remote 65000 } }
	}
}
`)
		diags := checkReflectorAttachGrants(registry.DoctorCheckContext{Tree: tree})
		assert.Empty(t, diags)
	})

	t.Run("full grants and missing grants across standalone, aliased forked endpoint, and group inheritance", func(t *testing.T) {
		tree := parseRRConfigTree(t, `
bus {
	endpoint my-rr {
		internal bgp-rr;
		process separate;
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000 } }
	peer full-grants {
		connection { remote { ip 192.0.2.1 } local { ip auto } }
		session { asn { remote 65000 } }
		bus {
			send {
				allow [ bgp:update bgp:state ];
				to [ /bus/endpoint/my-rr ];
			}
			receive {
				allow [ bgp:update ];
				from [ /bus/endpoint/my-rr ];
			}
		}
	}
	peer missing-send-allow {
		connection { remote { ip 192.0.2.2 } local { ip auto } }
		session { asn { remote 65000 } }
		bus {
			send {
				allow [ bgp:state ];
				to [ /bus/endpoint/my-rr ];
			}
			receive {
				allow [ bgp:update ];
				from [ /bus/endpoint/my-rr ];
			}
		}
	}
	peer missing-receive-from {
		connection { remote { ip 192.0.2.3 } local { ip auto } }
		session { asn { remote 65000 } }
		bus {
			send {
				allow [ bgp:update ];
				to [ /bus/endpoint/my-rr ];
			}
			receive {
				from none;
			}
		}
	}
	peer wrong-send-direction {
		connection { remote { ip 192.0.2.4 } local { ip auto } }
		session { asn { remote 65000 } }
		bus {
			send {
				message bgp:update {
					to [ /bus/endpoint/my-rr ];
					tag direction {
						value [ sent ];
					}
				}
			}
			receive {
				from [ /bus/endpoint/my-rr ];
			}
		}
	}
	group rr-clients {
		bus {
			send {
				allow [ bgp:state ];
				to [ /bus/endpoint/my-rr ];
			}
			receive {
				allow none;
			}
		}
		peer grouped-client {
			connection { remote { ip 192.0.2.5 } local { ip auto } }
			session { asn { remote 65000 } }
		}
	}
}
`)
		diags := checkReflectorAttachGrants(registry.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 4)

		byPeer := make(map[string]rpc.DoctorCheckDiagnostic, len(diags))
		for _, d := range diags {
			assert.Equal(t, codeDoctorBGPRRGrantMissing, d.Code)
			assert.Equal(t, doctorSeverityWarning, d.Severity)
			assert.Contains(t, d.Message, "my-rr")
			assert.NotEmpty(t, d.Fix)
			switch {
			case strings.Contains(d.Message, "missing-send-allow"):
				byPeer["missing-send-allow"] = d
			case strings.Contains(d.Message, "missing-receive-from"):
				byPeer["missing-receive-from"] = d
			case strings.Contains(d.Message, "wrong-send-direction"):
				byPeer["wrong-send-direction"] = d
			case strings.Contains(d.Message, "grouped-client"):
				byPeer["grouped-client"] = d
			}
		}
		require.Len(t, byPeer, 4)

		// missing-send-allow: only received-UPDATE send grant missing.
		dSend := byPeer["missing-send-allow"]
		assert.Contains(t, dSend.Message, "the routes this peer sends are reflected to no other client")
		assert.NotContains(t, dSend.Message, "this peer is sent no reflected or replayed route")
		assert.Contains(t, dSend.Fix, "set bgp peer missing-send-allow bus send allow bgp:update")
		assert.NotContains(t, dSend.Fix, "bus receive")

		// missing-receive-from: only send-to-peer (receive) grant missing; block-wide
		// from none stays intact for other messages while bgp:update is granted.
		dRecv := byPeer["missing-receive-from"]
		assert.Contains(t, dRecv.Message, "this peer is sent no reflected or replayed route")
		assert.NotContains(t, dRecv.Message, "the routes this peer sends are reflected to no other client")
		assert.Equal(t, "set bgp peer missing-receive-from bus receive message bgp:update from /bus/endpoint/my-rr", dRecv.Fix)
		assert.NotContains(t, dRecv.Fix, "bus send")

		// wrong-send-direction: direction tag excludes received.
		dDir := byPeer["wrong-send-direction"]
		assert.Contains(t, dDir.Message, "the routes this peer sends are reflected to no other client")
		assert.Contains(t, dDir.Fix, "set bgp peer wrong-send-direction bus send message bgp:update tag direction value received")

		// grouped-client: inherits group's bus block missing both grants.
		dGroup := byPeer["grouped-client"]
		assert.Contains(t, dGroup.Message, "bgp group rr-clients peer grouped-client")
		assert.Contains(t, dGroup.Message, "the routes this peer sends are reflected to no other client")
		assert.Contains(t, dGroup.Message, "this peer is sent no reflected or replayed route")
		assert.Contains(t, dGroup.Fix, "bus send allow")
		assert.Contains(t, dGroup.Fix, "bus receive allow")
	})
}

// TestDoctorReflectorGateAndReplayClaim proves AC-8 and AC-14 for bgp-rr:
// failed FlowSpec gate-query and failed adj-rib-in replay claim are reported
// by bgp-rr-runtime, logged with their doctor codes, and cleared on recovery.
//
// VALIDATES: AC-8 and AC-14 (rr/rr.go, rr/doctor.go).
// PREVENTS: silent loss of FlowSpec gate discovery or duplicate peer-up replay.
func TestDoctorReflectorGateAndReplayClaim(t *testing.T) {
	logs := captureRRDoctorLogs(t)
	rr := &routeReflector{peers: make(map[peerIdentity]*peerState)}

	// AC-8: gate-query failure recorded, then cleared on FlowSpec gate receipt.
	rr.recordGateQueryFailure(errors.New("bus unavailable"))
	rows := rr.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, codeDoctorBGPRIBGateUnannounced, rows[0].Code)
	assert.Equal(t, doctorSeverityWarning, rows[0].Severity)
	assert.Contains(t, rows[0].Message, "bgp-rr")
	assert.Contains(t, rows[0].Message, "flowspec-gate")
	assert.Equal(t, fixShowRRStatus, rows[0].Fix)

	gatePayload, err := json.Marshal(rpc.EventEnvelope{
		Namespace: ribevents.Namespace,
		Event:     ribevents.EventFlowSpecGate,
		Payload:   json.RawMessage(`{"command":"request bgp rib flowspec-gate"}`),
	})
	require.NoError(t, err)
	require.NoError(t, rr.dispatchText(string(gatePayload)))
	assert.Empty(t, rr.runtimeDoctorCheck())

	// AC-14: claim-replay refusal and non-done status both recorded and logged with code.
	rr.dispatchCommandHook = func(context.Context, string, []string) (string, json.RawMessage, error) {
		return statusError, nil, nil
	}
	err = rr.claimReplayOwnership(t.Context())
	require.Error(t, err)
	rows = rr.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, codeDoctorBGPReplayUnclaimed, rows[0].Code)
	assert.Equal(t, doctorSeverityWarning, rows[0].Severity)
	assert.Contains(t, rows[0].Message, "peer-up routes may be announced twice")
	assert.Equal(t, fixShowRRStatus, rows[0].Fix)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPReplayUnclaimed)

	// Claim succeeding clears AC-14.
	rr.dispatchCommandHook = func(context.Context, string, []string) (string, json.RawMessage, error) {
		return statusDone, nil, nil
	}
	require.NoError(t, rr.claimReplayOwnership(t.Context()))
	assert.Empty(t, rr.runtimeDoctorCheck())
}

// TestDoctorReflectorReplayAndSessionReady proves AC-17 and AC-18 for bgp-rr:
// peer-up replay failure records into replayDebt (bgp-rr-replay) and raises
// doctor-bgp-rr-replay; session-ready failure records into bgp-rr-runtime under
// doctor-bgp-session-ready-failed and raises a recent event; peer down clears both.
//
// VALIDATES: AC-17 and AC-18 (rr/replay_retry.go, rr/replay_diagnostic.go, rr/rr.go, rr/doctor.go).
// PREVENTS: hidden replay debt or permanently fenced live forwards missing from doctor.
func TestDoctorReflectorReplayAndSessionReady(t *testing.T) {
	logs := captureRRDoctorLogs(t)
	id, err := newPeerIdentity("192.0.2.10", 701, 41)
	require.NoError(t, err)
	rr := &routeReflector{
		peers: map[peerIdentity]*peerState{
			id: {
				Address:            "192.0.2.10",
				Identity:           id,
				Up:                 true,
				DestinationSession: 141,
				ReplayGen:          1,
			},
		},
		withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo),
	}
	pub, q := startRRDoctorQueue(t, rr)
	target := peerTarget{identity: id, session: 141, generation: 1}

	// AC-17: rememberReplay records into existing bgp-rr-replay and raises event.
	rr.rememberReplay(target, 55, errors.New("relay store timed out"))
	q.Flush()

	replayRows, err := rr.doctorCheck(replayDoctorName)
	require.NoError(t, err)
	require.Len(t, replayRows, 1)
	assert.Equal(t, replayDoctorCode, replayRows[0].Code)
	assert.Contains(t, replayRows[0].Message, "192.0.2.10")
	assert.Contains(t, replayRows[0].Message, "relay store timed out")

	// AC-18: recordSessionReadyFailure records owed readiness and raises event.
	rr.recordSessionReadyFailure(target, 55, errors.New("engine connection closed"))
	q.Flush()

	runtimeRows := rr.runtimeDoctorCheck()
	require.Len(t, runtimeRows, 1)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, runtimeRows[0].Code)
	assert.Equal(t, doctorSeverityWarning, runtimeRows[0].Severity)
	assert.Contains(t, runtimeRows[0].Message, "192.0.2.10")
	assert.Contains(t, runtimeRows[0].Message, "delayed behind the replay fence")
	assert.Contains(t, runtimeRows[0].Message, "live forwards for this peer, and an End-of-RIB that is not sent yet, stay delayed behind the replay fence until it falls")
	assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.10", runtimeRows[0].Fix)

	issues := pub.snapshot()
	require.Len(t, issues, 2)
	assert.Equal(t, replayDoctorCode, issues[0].Code)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, issues[1].Code)

	logOut := logs.String()
	assert.Contains(t, logOut, "code="+replayDoctorCode)
	assert.Contains(t, logOut, "code="+codeDoctorBGPSessionReadyFailed)

	// Peer reset / DOWN clears both replayDebt and owed session-ready state.
	require.NoError(t, rr.retained.Begin(id.owner, id.connection))
	rr.handleStateDown(id, 1001)
	replayRows, err = rr.doctorCheck(replayDoctorName)
	require.NoError(t, err)
	assert.Empty(t, replayRows)
	assert.Empty(t, rr.runtimeDoctorCheck())
}

// TestDoctorReflectorForwardValidationAndWithdrawalEvents proves AC-19, AC-20,
// AC-24, and AC-74 for bgp-rr: refused forwards, validation relay failures,
// VPN withdrawal inventory rejections, and non-wire VPN defects all log with
// their doctor codes and raise transient events through rr.issues.
//
// VALIDATES: AC-19, AC-20, AC-24, AC-74 (rr/rr.go, rr/validation.go, rr/withdrawal.go).
// PREVENTS: silent forward refusals, stale validation relays, or untracked VPN withdrawals.
func TestDoctorReflectorForwardValidationAndWithdrawalEvents(t *testing.T) {
	logs := captureRRDoctorLogs(t)
	rr := &routeReflector{
		peers:       make(map[peerIdentity]*peerState),
		withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo),
	}
	pub, q := startRRDoctorQueue(t, rr)

	// AC-19: update-route failure raises doctor-bgp-forward-refused.
	rr.reportUpdateFailure("192.0.2.20", "cached 9", errors.New("bus permission denied"))
	// Shutting down must not raise.
	rr.stopping.Store(true)
	rr.reportUpdateFailure("192.0.2.20", "cached 10", errors.New("shutting down"))
	rr.stopping.Store(false)

	// AC-20: validation-change before the worker started, then a relay that fails.
	rr.validationChanged([]ribevents.ValidationRoute{{
		Peer:   netip.MustParseAddr("192.0.2.1"),
		Family: family.IPv4Unicast,
		Prefix: netip.MustParsePrefix("10.0.0.0/24"),
	}})

	srcID, err := newPeerIdentity("192.0.2.1", 101, 11)
	require.NoError(t, err)
	dstID, err := newPeerIdentity("192.0.2.2", 102, 12)
	require.NoError(t, err)
	rr.peers[srcID] = &peerState{Address: "192.0.2.1", Identity: srcID, Up: true, Internal: true, RRClient: true, DestinationSession: 201}
	rr.peers[dstID] = &peerState{Address: "192.0.2.2", Identity: dstID, Up: true, Internal: true, RRClient: true, DestinationSession: 202,
		Families: map[family.Family]bool{family.IPv4Unicast: true}}
	rr.dispatchCommandHook = func(context.Context, string, []string) (string, json.RawMessage, error) {
		return statusError, nil, errors.New("adj-rib-in unreachable")
	}
	stopValidation := rr.startValidation(t.Context())
	rr.validationChanged([]ribevents.ValidationRoute{{
		Peer:         netip.MustParseAddr("192.0.2.1"),
		PeerOwner:    101,
		ConnectionID: 11,
		Family:       family.IPv4Unicast,
		Prefix:       netip.MustParsePrefix("10.0.1.0/24"),
	}})
	require.Error(t, rr.settleValidation(t.Context()))
	stopValidation()

	// AC-74 + AC-24: walkVPNNLRIs non-wire NLRI (internal defect) + malformed VPN identity (withdrawal untracked).
	vpnFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	inetNLRI := nlri.NewINET(vpnFam, netip.MustParsePrefix("10.0.2.0/24"), 0, false)
	badIdentityWire, err := nlri.NewWireNLRI(vpnFam, []byte{0x00, 0x00, 0x00, 0x01, 0xff}, true)
	require.NoError(t, err)
	rr.withdrawalMu.Lock()
	rr.walkVPNNLRIs("192.0.2.1", vpnFam, []nlri.NLRI{inetNLRI, badIdentityWire}, actionAdd, 1, 1, 101, 11, 1, false)
	rr.withdrawalMu.Unlock()

	q.Flush()
	issues := pub.snapshot()
	codes := make([]string, 0, len(issues))
	for _, iss := range issues {
		codes = append(codes, iss.Code)
	}
	assert.Contains(t, codes, codeDoctorBGPForwardRefused)
	assert.Contains(t, codes, codeDoctorBGPValidationRelayFailed)
	assert.Contains(t, codes, diagnostic.CodeDoctorInternalDefect)
	assert.Contains(t, codes, codeDoctorBGPWithdrawalUntracked)

	for _, iss := range issues {
		if iss.Code == codeDoctorBGPWithdrawalUntracked {
			assert.Equal(t, rpc.ReportError, iss.Severity)
			assert.Equal(t, "ze request peer 192.0.2.1 teardown 4", iss.Fix)
		}
		if iss.Code == codeDoctorBGPValidationRelayFailed && iss.Subject == "192.0.2.2" {
			assert.Contains(t, iss.Message, "192.0.2.2")
			assert.Contains(t, iss.Message, "1 route")
		}
	}

	logOut := logs.String()
	assert.Contains(t, logOut, "code="+codeDoctorBGPForwardRefused)
	assert.Contains(t, logOut, "code="+codeDoctorBGPValidationRelayFailed)
	assert.Contains(t, logOut, "code="+diagnostic.CodeDoctorInternalDefect)
	assert.Contains(t, logOut, "code="+codeDoctorBGPWithdrawalUntracked)
}

// TestReflectorResetFixNamesTheInstance has the reflector of network instance blue fail
// to record a VPN withdrawal, and an UPDATE it cannot read.
//
// VALIDATES: the fix of both reports resets the source peer in its instance. The text of
// both, of a VPN route in a wrong form and of a validation change that is not relayed
// names the peer with its instance.
// PREVENTS: a fix that resets the peer of the same address in the default instance, and
// a text that sends the operator there.
func TestReflectorResetFixNamesTheInstance(t *testing.T) {
	rr := &routeReflector{networkInstance: "blue", withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	pub, q := startRRDoctorQueue(t, rr)

	vpn := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	malformed, err := nlri.NewWireNLRI(vpn, []byte{0x00, 0x00, 0x00, 0x01, 0xff}, true)
	require.NoError(t, err)
	rr.withdrawalMu.Lock()
	rr.walkVPNNLRIs("192.0.2.1", vpn, []nlri.NLRI{malformed}, actionAdd, 1, 1, 101, 11, 1, false)
	rr.withdrawalMu.Unlock()
	rr.reportWithdrawalUntracked("192.0.2.2", family.IPv4Unicast, "truncated prefix", 2)

	q.Flush()
	fixes := make(map[string]string)
	for _, issue := range pub.snapshot() {
		require.Equal(t, codeDoctorBGPWithdrawalUntracked, issue.Code)
		fixes[issue.Subject] = issue.Fix
		assert.Contains(t, issue.Message, "peer "+issue.Subject+" of network instance blue")
	}
	assert.Equal(t, map[string]string{
		"192.0.2.1": "ze request network instance blue peer 192.0.2.1 teardown 4",
		"192.0.2.2": "ze request network instance blue peer 192.0.2.2 teardown 4",
	}, fixes)

	rr.withdrawalMu.Lock()
	rr.walkVPNNLRIs("192.0.2.3", vpn, []nlri.NLRI{nlri.NewINET(vpn, netip.MustParsePrefix("10.0.2.0/24"), 0, false)}, actionAdd, 1, 1, 103, 13, 1, false)
	rr.withdrawalMu.Unlock()
	q.Flush()
	issues := pub.snapshot()
	require.Len(t, issues, 3)
	assert.Contains(t, issues[2].Message, "for peer 192.0.2.3 of network instance blue")

	client, err := newPeerIdentity("192.0.2.4", 104, 14)
	require.NoError(t, err)
	rr.validation = &validationQueue{lanes: map[peerIdentity]*validationLane{client: {failed: errors.New("adj-rib-in unreachable")}}}
	rows, err := rr.doctorCheck(replayDoctorName)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "validation changes for peer 192.0.2.4 of network instance blue are not relayed")
}

// TestOutputDebtFixResetsThePeerThatOwesIt records a write of unknown outcome for a
// source and for a client of the reflector of network instance blue.
//
// VALIDATES: the log line and the doctor row of each debt give the reset of the peer
// that holds it, in its instance. Only the end of that session ends the debt.
// PREVENTS: a fix that names the doctor, which the operator reads already, while stale
// routes stay and failed replays are not repeated.
// MUTATION: outputDebtFix answers replayDoctorFix.
func TestOutputDebtFixResetsThePeerThatOwesIt(t *testing.T) {
	logs := captureRRDoctorLogs(t)
	source, err := newPeerIdentity("192.0.2.1", 101, 11)
	require.NoError(t, err)
	client, err := newPeerIdentity("192.0.2.2", 102, 12)
	require.NoError(t, err)
	rr := &routeReflector{networkInstance: "blue", peers: map[peerIdentity]*peerState{
		source: {Address: "192.0.2.1", Identity: source, Up: true, DestinationSession: 201},
		client: {Address: "192.0.2.2", Identity: client, Up: true, DestinationSession: 202},
	}}
	unknown := errors.New("the engine gave no receipt")
	rr.noteSourceOutputFailure(source, "stored relay", unknown)
	require.True(t, rr.noteTargetOutputFailure(peerTarget{identity: client, session: 202}, "peer-down withdrawal", unknown))

	rows, err := rr.doctorCheck(replayDoctorName)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, address := range []string{"192.0.2.1", "192.0.2.2"} {
		reset := "ze request network instance blue peer " + address + " teardown 4"
		assert.Contains(t, logs.String(), `fix="`+reset+`"`)
		named := 0
		for _, row := range rows {
			if strings.Contains(row.Message, "Reflector peer "+address+" ") {
				named++
				assert.Equal(t, reset, row.Fix)
			}
		}
		assert.Equal(t, 1, named, "each peer has one row")
	}
}

// TestBGPPluginRuntimeChecksAnswerBothTransports proves AC-71: bgp-rr answers
// its Stage 1 runtime doctor checks identically on both internal (DirectBridge)
// and forked (RPC) transports.
//
// VALIDATES: A-1 and AC-71 (rr/rr.go, rr/doctor.go).
// PREVENTS: Stage 1 declaration refusal or runtime checks failing over forked RPC transport.
func TestBGPPluginRuntimeChecksAnswerBothTransports(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			engine := pluginengine.Start(t, transport, runRouteReflector)
			rows, err := engine.DoctorCheck(ctx, rrRuntimeDoctorName)
			require.NoError(t, err)
			assert.Empty(t, rows)

			replayRows, err := engine.DoctorCheck(ctx, replayDoctorName)
			require.NoError(t, err)
			assert.Empty(t, replayRows)
		})
	}
}

// TestReportUpdateFailureNoEstablishedPeersLogsAtDebug proves that forwarding
// when no destination peers are established logs at Debug without raising a
// transient doctor issue, while transport errors still log at Warn and real
// engine refusals still log at Error under doctor-bgp-forward-refused.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-4 (rr/rr.go).
// PREVENTS: normal empty-destination state escalating to ERROR and burying
// actionable engine refusals.
func TestReportUpdateFailureNoEstablishedPeersLogsAtDebug(t *testing.T) {
	logs := &doctorSyncBuf{}
	prev := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { setLogger(prev) })

	rr := &routeReflector{
		peers:       make(map[peerIdentity]*peerState),
		withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo),
	}
	pub, q := startRRDoctorQueue(t, rr)

	rr.reportUpdateFailure("*", "cached 1", errors.New("no established peers to forward to"))
	rr.reportUpdateFailure("*", "cached 2", errors.New("forward-cached: no established peers match destinations"))
	q.Flush()

	assert.Empty(t, pub.snapshot(), "empty-destination state must not raise a transient doctor issue")
	emptyOut := logs.String()
	assert.Contains(t, emptyOut, "level=DEBUG")
	assert.Contains(t, emptyOut, "no established peers to forward to")
	assert.Contains(t, emptyOut, "no established peers match destinations")
	assert.NotContains(t, emptyOut, "level=WARN")
	assert.NotContains(t, emptyOut, "level=ERROR")

	rr.reportUpdateFailure("192.0.2.20", "cached 3", errors.New("write tcp: broken pipe"))
	rr.reportUpdateFailure("192.0.2.21", "cached 4", errors.New("bus permission denied"))
	q.Flush()

	issues := pub.snapshot()
	require.Len(t, issues, 2)
	assert.Equal(t, codeDoctorBGPForwardRefused, issues[0].Code)
	assert.Equal(t, codeDoctorBGPForwardRefused, issues[1].Code)

	fullOut := logs.String()
	assert.Contains(t, fullOut, "level=WARN")
	assert.Contains(t, fullOut, "peer disconnected")
	assert.Contains(t, fullOut, "level=ERROR")
	assert.Contains(t, fullOut, "bus permission denied")
}
