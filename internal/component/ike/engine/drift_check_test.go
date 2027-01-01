// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- the "ipsec" answer of show system drift
// Related: drift_check.go -- answerDriftCheck, driftReadFailure, driftAnswerFrom
// Related: health_drift_test.go -- useDriftSAD and the health reading of the same comparison

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	driftTestPeerA    = "peer-alpha"
	driftTestPeerB    = "peer-beta"
	driftTestCallback = "ze-plugin-callback:drift-check"
)

// driftTestPeers publishes one session per name, each holding the Child SA given, and
// an active SA table, which is what a running engine publishes.
func driftTestPeers(t *testing.T, children map[string]*ChildSA) {
	t.Helper()
	sessions := make(map[string]*PeerSession, len(children))
	for name, child := range children {
		sessions[name] = &PeerSession{peerName: name, childSA: child}
	}
	previous := ActiveTable()
	SetActiveTableForTest(NewSATable())
	SetActivePeersForTest(sessions)
	t.Cleanup(func() {
		SetActivePeersForTest(nil)
		SetActiveTableForTest(previous)
	})
}

func driftTestSAs(spis ...uint32) []dataplane.SAInfo {
	sas := make([]dataplane.SAInfo, 0, len(spis))
	for _, spi := range spis {
		sas = append(sas, dataplane.SAInfo{SPI: spi, Proto: dataplane.ProtoESP})
	}
	return sas
}

func driftTestAnswer(t *testing.T) rpc.DriftCheckOutput {
	t.Helper()
	out, err := answerDriftCheck(driftSubsystemIPsec)
	if err != nil {
		t.Fatalf("answerDriftCheck: %v", err)
	}
	if out.Subsystem != driftSubsystemIPsec {
		t.Errorf("subsystem = %q, want %q", out.Subsystem, driftSubsystemIPsec)
	}
	return out
}

// requireDriftUnknown fails unless out says drift was not determined, with the status
// given and a reason holding each of wants.
func requireDriftUnknown(t *testing.T, out rpc.DriftCheckOutput, status drift.Status, wants ...string) {
	t.Helper()
	if out.Status != string(status) {
		t.Errorf("status = %q (%s), want %q", out.Status, out.Error, status)
	}
	if out.Checked != 0 || out.Drifted != 0 || len(out.Findings) != 0 {
		t.Errorf("an unread dataplane counted checked %d, drifted %d, findings %v", out.Checked, out.Drifted, out.Findings)
	}
	for _, want := range wants {
		if !strings.Contains(out.Error, want) {
			t.Errorf("reason = %q, want it to say %q", out.Error, want)
		}
	}
}

// VALIDATES: spec-dataplane-drift-coverage-and-monitoring AC-5. The ipsec drift answer is
// clean when the SAD holds every expected Child SA, names each drifting peer once with
// the SAs that are absent, and is unavailable while a Child SA changes.
// PREVENTS: a tunnel whose ESP state the dataplane lost reading as clean, a rekey
// reading as drift, and an extra SA reading as a fault (RFC 7296 Section 2.8 keeps the
// old and the new Child SA alive together).
//
// DISCRIMINATION, the break of the producer that turns each part red:
//   - clean and extra: report the unmatched entries of observation.SAs in driftAnswerFrom.
//   - inbound, outbound, both: swap absent.inbound and absent.outbound in absentChildSAsFrom.
//   - sorted: drop slices.SortFunc from absentChildSAsFrom (map order, so red in most runs).
//   - changing: drop the errDataplaneChanging case of driftReadFailure.
func TestIKEDriftCheckCleanMissingAndChanging(t *testing.T) {
	driftTestPeers(t, map[string]*ChildSA{
		driftTestPeerB: {InboundSPI: 300, OutboundSPI: 400},
		driftTestPeerA: {InboundSPI: 100, OutboundSPI: 200},
		"peer-down":    nil,
	})

	finding := func(peer, expected, detail string) rpc.DriftFinding {
		return rpc.DriftFinding{
			Subject: peer, Kind: string(drift.KindMissing), Expected: expected, Actual: "absent", Detail: detail,
		}
	}
	tests := []struct {
		name string
		held []dataplane.SAInfo
		want []rpc.DriftFinding
	}{{
		name: "clean",
		held: driftTestSAs(100, 200, 300, 400),
	}, {
		name: "extra SA of a rekey is not a finding",
		held: driftTestSAs(100, 200, 300, 400, 999),
	}, {
		name: "inbound only",
		held: driftTestSAs(200, 300, 400),
		want: []rpc.DriftFinding{finding(driftTestPeerA, "inbound SPI 100", "the inbound Child SA")},
	}, {
		name: "outbound only",
		held: driftTestSAs(100, 300, 400),
		want: []rpc.DriftFinding{finding(driftTestPeerA, "outbound SPI 200", "the outbound Child SA")},
	}, {
		name: "both of two peers, sorted",
		want: []rpc.DriftFinding{
			finding(driftTestPeerA, "inbound SPI 100, outbound SPI 200", "both Child SAs, inbound and outbound"),
			finding(driftTestPeerB, "inbound SPI 300, outbound SPI 400", "both Child SAs, inbound and outbound"),
		},
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useDriftSAD(t, tt.held, nil)
			out := driftTestAnswer(t)
			status := drift.StatusClean
			if len(tt.want) > 0 {
				status = drift.StatusDrifted
			}
			if out.Status != string(status) {
				t.Errorf("status = %q (%s), want %q", out.Status, out.Error, status)
			}
			if !slices.Equal(out.Findings, tt.want) {
				t.Errorf("findings = %+v, want %+v", out.Findings, tt.want)
			}
			if out.Drifted != len(tt.want) {
				t.Errorf("drifted = %d, want %d", out.Drifted, len(tt.want))
			}
			// peer-down holds no Child SA, so nothing of it was checked.
			if out.Checked != 2 {
				t.Errorf("checked = %d, want the 2 peers that hold a Child SA", out.Checked)
			}
			if out.Error != "" {
				t.Errorf("a completed check carries the error %q", out.Error)
			}
		})
	}

	t.Run("changing", func(t *testing.T) {
		// The SAD is readable and holds everything, so clean is the wrong answer a check
		// that ignored the writer would give.
		useDriftSAD(t, driftTestSAs(100, 200, 300, 400), nil)
		beginDataplaneWrite()
		out := driftTestAnswer(t)
		endDataplaneWrite()
		requireDriftUnknown(t, out, drift.StatusUnavailable, errDataplaneChanging.Error(), "run ze show system drift again")
		if settled := driftTestAnswer(t); settled.Status != string(drift.StatusClean) {
			t.Errorf("status after the write = %q (%s), want clean", settled.Status, settled.Error)
		}
	})
}

// VALIDATES: a dataplane nobody read is never clean. No engine and no backend are
// unavailable, every failed read is an error, and each answer says why.
// PREVENTS: a permission or a VPP failure reading as a healthy tunnel, and an answer no
// reader can tell from the SDK's default for a plugin with no drift handler
// (unavailable, no reason).
//
// DISCRIMINATION: return driftAnswerFrom(observation) for an error in answerDriftCheck,
// and every read failure turns red. Drop the ActiveTable guard, and "no engine" does.
func TestIKEDriftCheckUnreadDataplaneIsNeverClean(t *testing.T) {
	children := map[string]*ChildSA{driftTestPeerA: {InboundSPI: 100, OutboundSPI: 200}}

	t.Run("no engine", func(t *testing.T) {
		driftTestPeers(t, children)
		SetActiveTableForTest(nil)
		dumped := false
		previous := driftSAD
		driftSAD = func() ([]dataplane.SAInfo, error) {
			dumped = true
			return driftTestSAs(100, 200), nil
		}
		t.Cleanup(func() { driftSAD = previous })
		requireDriftUnknown(t, driftTestAnswer(t), drift.StatusUnavailable, "the IKE engine is not running")
		if dumped {
			t.Error("the SAD was dumped with no IKE engine to compare it with")
		}
	})

	t.Run("no backend", func(t *testing.T) {
		driftTestPeers(t, children)
		// The real driftSAD, with nothing loaded.
		if err := dataplane.CloseBackend(); err != nil {
			t.Fatalf("CloseBackend: %v", err)
		}
		requireDriftUnknown(t, driftTestAnswer(t), drift.StatusUnavailable, "no IPsec dataplane backend is loaded")
	})

	for _, tt := range []struct {
		name  string
		err   error
		wants []string
	}{
		{"kernel permission", fmt.Errorf("list states: %w", syscall.EPERM), []string{"CAP_NET_ADMIN", "to fix it: "}},
		{"unclassified", errors.New("recvmsg: no buffer space"), []string{"no buffer space", "to fix it: "}},
		{"VPP", fmt.Errorf("%w: stats segment closed", dataplane.ErrVPPRead), []string{"VPP", "stats segment closed", "to fix it: "}},
		{"cannot list", fmt.Errorf("%w: test backend", dataplane.ErrNotSupported), []string{"cannot list its SAs", "test backend"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			driftTestPeers(t, children)
			useDriftSAD(t, nil, tt.err)
			requireDriftUnknown(t, driftTestAnswer(t), drift.StatusError, tt.wants...)
		})
	}
}

// VALIDATES: the bound of a report. 64 drifting peers are all listed, and the 65th is
// counted and not listed.
// PREVENTS: an answer that hides the size of an outage, or that grows with the peers.
// DISCRIMINATION: use >= for > in Truncated (red at 64), or len(reported) for Drifted
// (red at 65), in driftAnswerFrom.
func TestIKEDriftCheckFindingsBound(t *testing.T) {
	for _, peers := range []int{drift.MaxFindingsPerSubsystem, drift.MaxFindingsPerSubsystem + 1} {
		t.Run(fmt.Sprintf("%d peers", peers), func(t *testing.T) {
			children := make(map[string]*ChildSA, peers)
			for i := range peers {
				children[fmt.Sprintf("peer-%03d", i)] = &ChildSA{InboundSPI: uint32(1000 + i), OutboundSPI: uint32(2000 + i)}
			}
			driftTestPeers(t, children)
			useDriftSAD(t, nil, nil)

			out := driftTestAnswer(t)
			if out.Drifted != peers {
				t.Errorf("drifted = %d, want %d", out.Drifted, peers)
			}
			if out.Checked != peers {
				t.Errorf("checked = %d, want %d", out.Checked, peers)
			}
			if len(out.Findings) != drift.MaxFindingsPerSubsystem {
				t.Fatalf("findings = %d, want %d", len(out.Findings), drift.MaxFindingsPerSubsystem)
			}
			if got := out.Findings[drift.MaxFindingsPerSubsystem-1].Subject; got != "peer-063" {
				t.Errorf("last finding names %q, want peer-063: the peers kept are the first by name", got)
			}
			if want := peers > drift.MaxFindingsPerSubsystem; out.Truncated != want {
				t.Errorf("truncated = %v, want %v", out.Truncated, want)
			}
		})
	}
}

// driftCheckDP is a backend whose SAD holds sas.
type driftCheckDP struct {
	*bypassDP
	sas []dataplane.SAInfo
}

func (d *driftCheckDP) ListSAs(uint32) ([]dataplane.SAInfo, error) { return d.sas, nil }

// declaredDriftSubsystems starts runEngine, answers the drift subsystems of its Stage 1
// registration, and refuses the stage so the engine exits before it touches anything.
func declaredDriftSubsystems(t *testing.T) []string {
	t.Helper()
	previousLog := loggerPtr.Load()
	setLogger(slogutil.DiscardLogger())
	t.Cleanup(func() { loggerPtr.Store(previousLog) })

	daemonEnd, engineEnd := net.Pipe()
	exit := make(chan int, 1)
	go func() { exit <- runEngine(engineEnd) }()
	defer func() {
		_ = daemonEnd.Close() //nolint:errcheck // ends the refused start
		select {
		case <-exit:
		case <-time.After(inertnessStage1Timeout):
			t.Error("runEngine did not exit after its Stage 1 connection closed")
		}
	}()

	if err := daemonEnd.SetDeadline(time.Now().Add(inertnessStage1Timeout)); err != nil {
		t.Fatalf("bound the Stage 1 read: %v", err)
	}
	mux := rpc.NewMuxConn(rpc.NewConn(daemonEnd, daemonEnd))
	defer mux.Close() //nolint:errcheck // the connection is closed above
	select {
	case req := <-mux.Requests():
		if req == nil {
			t.Fatal("the connection closed before the engine declared its registration")
		}
		if req.Method != rpc.MethodDeclareRegistration {
			t.Fatalf("method = %q, want %q", req.Method, rpc.MethodDeclareRegistration)
		}
		var declared rpc.DeclareRegistrationInput
		if err := json.Unmarshal(req.Params, &declared); err != nil {
			t.Fatalf("decode the registration: %v", err)
		}
		return declared.DriftSubsystems
	case <-time.After(inertnessStage1Timeout):
		t.Fatal("the engine sent no registration")
		return nil
	}
}

// VALIDATES: spec-dataplane-drift-coverage-and-monitoring AC-5 wiring. The engine
// declares ipsec at Stage 1, and a running engine answers the daemon's drift-check
// callback from the SAD of its own backend.
// PREVENTS: a correct handler no operator reaches. The daemon asks only for what Stage 1
// declared, and a plugin with no handler answers unavailable with no findings.
//
// The second half asks for one finding beside a second peer that is whole, which the
// SDK's default answer cannot give.
//
// DISCRIMINATION: delete DriftSubsystems from p.Run, or p.OnDriftCheck, in runEngine
// (register.go); each turns its own half red.
func TestIKEDriftCheckWiring(t *testing.T) {
	t.Run("declared at stage 1", func(t *testing.T) {
		if got := declaredDriftSubsystems(t); !slices.Equal(got, []string{"ipsec"}) {
			t.Errorf("drift-subsystems = %v, want [ipsec]", got)
		}
	})

	t.Run("answered by a running engine", func(t *testing.T) {
		const backend = "test-ike-drift-check"
		dp := &driftCheckDP{bypassDP: &bypassDP{}, sas: driftTestSAs(100, 300, 400)}
		if err := dataplane.Register(backend, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
			t.Fatalf("register the backend: %v", err)
		}
		previousName := ikeDataplaneFn
		ikeDataplaneFn = func() string { return backend }
		t.Cleanup(func() { ikeDataplaneFn = previousName })

		h := startIKEEngineHarness(t, nil)
		// The engine is up and owns the SA table. The belief is given to it here, because
		// no peer negotiates in this test.
		SetActivePeersForTest(map[string]*PeerSession{
			driftTestPeerA: {peerName: driftTestPeerA, childSA: &ChildSA{InboundSPI: 100, OutboundSPI: 200}},
			driftTestPeerB: {peerName: driftTestPeerB, childSA: &ChildSA{InboundSPI: 300, OutboundSPI: 400}},
		})

		params, err := json.Marshal(&rpc.DriftCheckInput{Subsystem: "ipsec"})
		if err != nil {
			t.Fatalf("marshal the request: %v", err)
		}
		raw, err := h.bridge.SendCallback(h.ctx, driftTestCallback, params)
		if err != nil {
			t.Fatalf("drift-check: %v", err)
		}
		var out rpc.DriftCheckOutput
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode the answer: %v", err)
		}
		if out.Subsystem != "ipsec" || out.Status != string(drift.StatusDrifted) {
			t.Fatalf("answer = %+v, want ipsec drifted", out)
		}
		if out.Checked != 2 || out.Drifted != 1 || len(out.Findings) != 1 {
			t.Fatalf("answer = %+v, want 2 checked and 1 finding", out)
		}
		if got := out.Findings[0]; got.Subject != driftTestPeerA || got.Expected != "outbound SPI 200" {
			t.Errorf("finding = %+v, want the outbound SA of %s", got, driftTestPeerA)
		}
	})
}
