// Design: docs/architecture/doctor-and-health-checks.md -- unit tests for runtime iface-vpp doctor checks and doctor_api Fix population.

package ifacevpp

import (
	"errors"
	"io"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

type nameMapDoctorChannel struct {
	*dadTestChannel
	dumpErr error
}

type failingMultiCtx struct {
	err error
}

func (f failingMultiCtx) ReceiveReply(api.Message) (bool, error) {
	return false, f.err
}

func (c *nameMapDoctorChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if _, isDump := msg.(*interfaces.SwInterfaceDump); isDump && c.dumpErr != nil {
		return failingMultiCtx{err: c.dumpErr}
	}
	return c.dadTestChannel.SendMultiRequest(msg)
}

type fakeDoctorConnector struct {
	connected bool
}

func (f fakeDoctorConnector) IsConnected() bool                { return f.connected }
func (f fakeDoctorConnector) NewChannel() (api.Channel, error) { return nil, errors.New("unused") }

// TestVPPDoctorRuntimeChecksRegistered verifies that all runtime checks
// declared in vppDoctorChecks register in DoctorPhaseRuntime and every code
// resolves via diagnostic.Lookup.
func TestVPPDoctorRuntimeChecksRegistered(t *testing.T) {
	diagnostic.RegisterBuiltinCodes()

	runtimeNames := map[string]bool{
		"iface-vpp-name-map": false,
		"iface-vpp-dad":      false,
	}
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime) {
		if check.Component != backendVPP {
			continue
		}
		if _, wanted := runtimeNames[check.Name]; wanted {
			runtimeNames[check.Name] = true
			for _, code := range check.Codes {
				if diagnostic.Lookup(code) == nil {
					t.Errorf("check %q code %q is not registered", check.Name, code)
				}
			}
		}
	}
	for name, found := range runtimeNames {
		if !found {
			t.Errorf("runtime doctor check %q not registered", name)
		}
	}
}

// TestDoctorIfaceVPPNameMapEmpty verifies AC-7 + AC-16: retained readNames
// errors and empty name maps emit doctor-iface-vpp-name-map-empty with Fix when
// VPP is connected, stay silent when VPP is stopped or unreachable, and
// doctor_api findings carry non-empty Fix.
func TestDoctorIfaceVPPNameMapEmpty(t *testing.T) {
	prevBackend := activeVPPBackend
	prevConn := getActiveConnector
	t.Cleanup(func() {
		activeVPPBackend = prevBackend
		getActiveConnector = prevConn
	})

	b := newVPPBackend()
	b.chReady = true
	activeVPPBackend = func() (*vppBackendImpl, bool) { return b, true }

	// Quiet when VPP is disconnected / stopped.
	getActiveConnector = func() vppConnector { return nil }
	if diags := checkIfaceVPPNameMap(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("nil connector: diags = %+v, want none", diags)
	}
	getActiveConnector = func() vppConnector { return fakeDoctorConnector{connected: false} }
	if diags := checkIfaceVPPNameMap(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("disconnected connector: diags = %+v, want none", diags)
	}

	// Connected VPP with failed readNames retains failure even though readNames
	// returns nil for non-unanswered errors.
	getActiveConnector = func() vppConnector { return fakeDoctorConnector{connected: true} }
	ch := &nameMapDoctorChannel{dadTestChannel: newDADTestChannel(), dumpErr: errors.New("dump failed")}
	b.ch = ch
	if err := b.readNames(); err != nil {
		t.Fatalf("readNames returned err = %v, want nil (degraded)", err)
	}
	diags := checkIfaceVPPNameMap(diagnostic.DoctorCheckContext{})
	diag := requireOneDiag(t, diags, codeDoctorIfaceVPPNameMapEmpty, diagnostic.SeverityError)
	if !strings.Contains(diag.Message, "dump failed") {
		t.Fatalf("Message = %q, want retained error", diag.Message)
	}
	if strings.TrimSpace(diag.Fix) == "" {
		t.Fatalf("Fix is empty: %+v", diag)
	}

	// Populated name map clears the finding.
	b.recordNameMapSuccessForTest("xe0", 1)
	if diags := checkIfaceVPPNameMap(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("populated name map: diags = %+v, want none", diags)
	}

	// Empty name map with configured interfaces emits error with Fix.
	b2 := newVPPBackend()
	b2.chReady = true
	emptyCh := newDADTestChannel()
	clear(emptyCh.links)
	b2.ch = emptyCh
	if err := b2.readNames(); err != nil {
		t.Fatalf("b2 readNames = %v", err)
	}
	activeVPPBackend = func() (*vppBackendImpl, bool) { return b2, true }
	tree := vppBackendTree("")
	eth := tree.GetOrCreateContainer("interface").GetOrCreateContainer("ethernet")
	eth.AddListEntry("xe0", "xe0", config.NewTree())
	diags = checkIfaceVPPNameMap(diagnostic.DoctorCheckContext{Tree: tree})
	diag = requireOneDiag(t, diags, codeDoctorIfaceVPPNameMapEmpty, diagnostic.SeverityError)
	if strings.TrimSpace(diag.Fix) == "" {
		t.Fatalf("empty map Fix is empty: %+v", diag)
	}

	// doctor_api findings carry non-empty Fix (AC-16).
	installAPISocketDial(t, func(string) (io.Closer, error) { return nil, errors.New("connection refused") })
	apiDiags := checkVPPAPISocket(diagnostic.DoctorCheckContext{Tree: vppBackendTree("/run/custom/vpp.sock")})
	apiDiag := requireOneDiag(t, apiDiags, codeVPPUnreachable, diagnostic.SeverityError)
	if strings.TrimSpace(apiDiag.Fix) == "" {
		t.Fatalf("doctor_api refused dial Fix is empty: %+v", apiDiag)
	}
	installAPISocketDial(t, func(string) (io.Closer, error) { return closeFails{err: errors.New("bad fd")}, nil })
	apiCloseDiags := checkVPPAPISocket(diagnostic.DoctorCheckContext{Tree: vppBackendTree("")})
	apiCloseDiag := requireOneDiag(t, apiCloseDiags, codeVPPUnreachable, diagnostic.SeverityWarning)
	if strings.TrimSpace(apiCloseDiag.Fix) == "" {
		t.Fatalf("doctor_api close failed Fix is empty: %+v", apiCloseDiag)
	}
}

// TestDoctorIfaceVPPDADInactive verifies AC-2 (Decision C-6): runtime
// check iface-vpp-dad emits doctor-iface-vpp-dad-inactive with Fix when ip6_dad
// setup failed or monitor is running with ip6_dad inactive, stays silent when
// ip6_dad is active (DADReported == true) or when VPP is stopped/unreachable.
func TestDoctorIfaceVPPDADInactive(t *testing.T) {
	prevBackend := activeVPPBackend
	prevConn := getActiveConnector
	t.Cleanup(func() {
		activeVPPBackend = prevBackend
		getActiveConnector = prevConn
	})

	ch := newDADTestChannel()
	ch.enableDADRetval = int32(api.UNIMPLEMENTED)
	ch.closeOnUnsub = true
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.chReady = true
	activeVPPBackend = func() (*vppBackendImpl, bool) { return b, true }

	// Quiet when disconnected even if monitor started.
	bus := &recordingBus{}
	if err := b.StartMonitor(bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	defer b.StopMonitor()

	getActiveConnector = func() vppConnector { return fakeDoctorConnector{connected: false} }
	if diags := checkIfaceVPPDAD(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("disconnected VPP: diags = %+v, want none", diags)
	}

	// Connected VPP with failed ip6_dad setup warns under doctor-iface-vpp-dad-inactive.
	getActiveConnector = func() vppConnector { return fakeDoctorConnector{connected: true} }
	diags := checkIfaceVPPDAD(diagnostic.DoctorCheckContext{})
	diag := requireOneDiag(t, diags, codeDoctorIfaceVPPDADInactive, diagnostic.SeverityWarning)
	if !strings.Contains(diag.Message, "IP6DadEnableDisable") {
		t.Fatalf("Message = %q, want failing step", diag.Message)
	}
	if strings.TrimSpace(diag.Fix) == "" {
		t.Fatalf("Fix is empty: %+v", diag)
	}

	// Active ip6_dad monitoring clears finding.
	b.dad.recordSetupSuccess()
	b.dad.setActive(true)
	if diags := checkIfaceVPPDAD(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("active ip6_dad: diags = %+v, want none", diags)
	}

	// Monitor running without active DAD also warns.
	b.dad.reset()
	diags = checkIfaceVPPDAD(diagnostic.DoctorCheckContext{})
	diag = requireOneDiag(t, diags, codeDoctorIfaceVPPDADInactive, diagnostic.SeverityWarning)
	if strings.TrimSpace(diag.Fix) == "" {
		t.Fatalf("inactive DAD Fix is empty: %+v", diag)
	}
}

func (b *vppBackendImpl) recordNameMapSuccessForTest(name string, idx uint32) {
	b.namesMu.Lock()
	b.namesLastErr = nil
	b.namesPopulated = true
	b.namesMu.Unlock()
	b.names.Add(name, idx, name)
}

var _ = interfaces.SwInterfaceDetails{}
