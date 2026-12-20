//go:build linux

// Design: docs/architecture/container/network.md -- network doctor codes and runtime checks

package network

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// failingDoctorEngine wraps fakeEngine so tests can provoke bridge and
// firewall table apply failures without modifying shared test helpers.
type failingDoctorEngine struct {
	*fakeEngine
	bridgeErr error
	tablesErr error
}

func (f *failingDoctorEngine) OwnedBridgesReplace(ctx context.Context, input *rpc.OwnedBridgesReplaceInput) (*rpc.OwnedBridgesReplaceOutput, error) {
	if f.bridgeErr != nil {
		return nil, f.bridgeErr
	}
	return f.fakeEngine.OwnedBridgesReplace(ctx, input)
}

func (f *failingDoctorEngine) FirewallTablesReplace(ctx context.Context, input *rpc.FirewallTablesReplaceInput) (*rpc.FirewallTablesReplaceOutput, error) {
	if f.tablesErr != nil {
		return nil, f.tablesErr
	}
	return f.fakeEngine.FirewallTablesReplace(ctx, input)
}

func stubHostInterfaces(t *testing.T, fn func() ([]hostInterface, error)) {
	t.Helper()
	prev := listHostInterfaces
	listHostInterfaces = fn
	t.Cleanup(func() { listHostInterfaces = prev })
}

func stubProcFile(t *testing.T, fn func(string) ([]byte, error)) {
	t.Helper()
	prev := readProcFile
	readProcFile = fn
	t.Cleanup(func() { readProcFile = prev })
}

// VALIDATES: all 13 container network diagnostic codes register in init() and
// all 8 runtime sibling doctor checks declare their expected order and codes.
// PREVENTS: dropping a code from diagnosticCodes or mis-ordering a check.
func TestNetworkDiagnosticCodesAndChecksRegistered(t *testing.T) {
	wantCodes := []string{
		codeNetworkBackend,
		codeAddressConflict,
		codePortConflict,
		codeHostNetworkSettings,
		codeNetworkDeviceConflict,
		codeNetworkDeviceState,
		codeLinkAttachFailed,
		codeAddressOverlapLearned,
		codeTranslationNotApplied,
		codeForwardingDisabled,
		codePortBlocked,
		codePortPolicyIndeterminate,
		codeResolverEmpty,
	}
	if len(diagnosticCodes) != len(wantCodes) {
		t.Fatalf("diagnosticCodes holds %d entries, want %d", len(diagnosticCodes), len(wantCodes))
	}
	for _, code := range wantCodes {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Errorf("code %s is not registered in diagnostic registry", code)
			continue
		}
		if !strings.HasPrefix(meta.Code, "doctor-container-") {
			t.Errorf("code %s does not start with doctor-container-", meta.Code)
		}
		if meta.Title == "" {
			t.Errorf("code %s has empty title", code)
		}
		if meta.Description == "" {
			t.Errorf("code %s has empty description", code)
		}
	}

	m := newManager()
	checks := m.doctorChecks()
	wantChecks := []struct {
		name  string
		order int
		codes []string
	}{
		{checkPortBlocked, orderPortBlocked, []string{codePortBlocked, codePortPolicyIndeterminate}},
		{checkNetworkDeviceConflict, orderNetworkDeviceConflict, []string{codeNetworkDeviceConflict}},
		{checkNetworkDeviceState, orderNetworkDeviceState, []string{codeNetworkDeviceState}},
		{checkLinkAttachFailed, orderLinkAttachFailed, []string{codeLinkAttachFailed}},
		{checkAddressOverlapLearned, orderAddressOverlapLearned, []string{codeAddressOverlapLearned}},
		{checkTranslationNotApplied, orderTranslationNotApplied, []string{codeTranslationNotApplied}},
		{checkForwardingDisabled, orderForwardingDisabled, []string{codeForwardingDisabled}},
		{checkResolverEmpty, orderResolverEmpty, []string{codeResolverEmpty}},
	}
	if len(checks) != len(wantChecks) {
		t.Fatalf("doctorChecks returned %d checks, want %d", len(checks), len(wantChecks))
	}
	for i, want := range wantChecks {
		decl := checks[i].Decl
		if decl.Name != want.name {
			t.Errorf("check %d name = %q, want %q", i, decl.Name, want.name)
		}
		if decl.Phase != rpc.DoctorPhaseRuntime {
			t.Errorf("check %s phase = %q, want %q", decl.Name, decl.Phase, rpc.DoctorPhaseRuntime)
		}
		if decl.Order != want.order {
			t.Errorf("check %s order = %d, want %d", decl.Name, decl.Order, want.order)
		}
		if len(decl.Codes) != len(want.codes) {
			t.Errorf("check %s codes = %v, want %v", decl.Name, decl.Codes, want.codes)
			continue
		}
		for j, code := range want.codes {
			if decl.Codes[j] != code {
				t.Errorf("check %s code[%d] = %q, want %q", decl.Name, j, decl.Codes[j], code)
			}
		}
	}
}

// VALIDATES: foreign/unmarked device conflicts from OwnedBridgesReplace report
// doctor-container-network-device-conflict naming the bridge and fix, and clear
// on a succeeding apply or when no networks remain.
// PREVENTS: misclassifying foreign device conflicts as generic bridge errors or
// leaving stale conflict findings after recovery.
func TestDoctorNetworkDeviceConflictAndRecovery(t *testing.T) {
	cfg := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24"]}}}`)
	eng := &failingDoctorEngine{fakeEngine: newFakeEngine()}
	m := newManager()
	m.receive(eng)

	findings, err := m.answerNetworkDeviceConflict()
	if err != nil {
		t.Fatalf("healthy conflict check failed: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("healthy conflict check = %+v, want none", findings)
	}

	eng.bridgeErr = errors.New("owned bridge name conflict: zcn-lan: name occupied by a bridge without the mark ze:owned:container")
	if err := m.apply(context.Background(), cfg); err == nil {
		t.Fatal("expected apply to fail on foreign bridge conflict")
	}
	findings, err = m.answerNetworkDeviceConflict()
	if err != nil {
		t.Fatalf("provoked conflict check failed: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("conflict findings = %+v, want 1", findings)
	}
	f := findings[0]
	if f.Code != codeNetworkDeviceConflict || f.Severity != severityError {
		t.Errorf("unexpected code/severity: %+v", f)
	}
	if !strings.Contains(f.Message, "zcn-lan") {
		t.Errorf("message missing bridge subject: %q", f.Message)
	}
	if !strings.Contains(f.Fix, "lan") || !strings.Contains(f.Fix, "zcn-lan") {
		t.Errorf("fix missing network/device guidance: %q", f.Fix)
	}

	stateFindings, err := m.answerNetworkDeviceState()
	if err != nil {
		t.Fatalf("state check during conflict failed: %v", err)
	}
	if len(stateFindings) != 0 {
		t.Errorf("conflict should not also populate bridgeApplyErr, got %+v", stateFindings)
	}

	// Unnamed conflict falls back to a generic finding.
	eng.bridgeErr = errors.New("owned bridge name conflict: name occupied by a non-owned dummy device")
	if err := m.apply(context.Background(), cfg); err == nil {
		t.Fatal("expected apply to fail on unnamed bridge conflict")
	}
	findings, err = m.answerNetworkDeviceConflict()
	if err != nil || len(findings) != 1 || findings[0].Code != codeNetworkDeviceConflict {
		t.Fatalf("unnamed conflict findings = %+v, err=%v", findings, err)
	}

	// Successful apply clears conflict.
	eng.bridgeErr = nil
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("recovery apply failed: %v", err)
	}
	if findings, err = m.answerNetworkDeviceConflict(); err != nil || len(findings) != 0 {
		t.Fatalf("expected conflict cleared after recovery, got %+v err=%v", findings, err)
	}

	// Empty config also clears a recorded conflict.
	eng.bridgeErr = errors.New("owned bridge name conflict: zcn-lan: name occupied by a non-owned bridge device")
	if err := m.apply(context.Background(), cfg); err == nil {
		t.Fatal("expected apply to fail before empty-config clear")
	}
	eng.bridgeErr = nil
	if err := m.apply(context.Background(), Config{}); err != nil {
		t.Fatalf("empty-config apply failed: %v", err)
	}
	if findings, err = m.answerNetworkDeviceConflict(); err != nil || len(findings) != 0 {
		t.Fatalf("expected conflict cleared after empty config, got %+v err=%v", findings, err)
	}
}

// VALIDATES: bridge apply errors and live interface state defects (absent,
// down, missing gateway, probe error) report doctor-container-network-device-state
// and clear when healthy.
// PREVENTS: reporting healthy when a configured bridge is missing, down, or
// lacks its gateway address.
func TestDoctorNetworkDeviceState(t *testing.T) {
	cfg := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24","2001:db8::/64"]}}}`)
	eng := &failingDoctorEngine{fakeEngine: newFakeEngine()}
	m := newManager()
	m.receive(eng)

	stubHostInterfaces(t, func() ([]hostInterface, error) {
		return []hostInterface{{
			name:  "zcn-lan",
			flags: net.FlagUp,
			addrs: []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")},
		}}, nil
	})

	// Non-conflict apply error is recorded and cleared on success.
	eng.bridgeErr = errors.New("netlink timeout")
	if err := m.apply(context.Background(), cfg); err == nil {
		t.Fatal("expected apply to fail on netlink timeout")
	}
	findings, err := m.answerNetworkDeviceState()
	if err != nil || len(findings) != 1 {
		t.Fatalf("apply-error findings = %+v, err=%v", findings, err)
	}
	if findings[0].Code != codeNetworkDeviceState || !strings.Contains(findings[0].Message, "netlink timeout") {
		t.Errorf("unexpected apply-error finding: %+v", findings[0])
	}
	if findings[0].Fix == "" {
		t.Errorf("expected non-empty fix on finding: %+v", findings[0])
	}

	eng.bridgeErr = nil
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if findings, err = m.answerNetworkDeviceState(); err != nil || len(findings) != 0 {
		t.Fatalf("healthy bridge state = %+v, err=%v, want none", findings, err)
	}

	// Absent bridge.
	stubHostInterfaces(t, func() ([]hostInterface, error) { return nil, nil })
	findings, err = m.answerNetworkDeviceState()
	if err != nil || len(findings) != 1 || !strings.Contains(findings[0].Message, "absent") {
		t.Fatalf("absent bridge findings = %+v, err=%v", findings, err)
	}

	// Down bridge missing IPv6 gateway.
	stubHostInterfaces(t, func() ([]hostInterface, error) {
		return []hostInterface{{
			name:  "zcn-lan",
			flags: 0,
			addrs: []netip.Addr{netip.MustParseAddr("192.0.2.1")},
		}}, nil
	})
	findings, err = m.answerNetworkDeviceState()
	if err != nil || len(findings) != 2 {
		t.Fatalf("down+missing-gw findings = %+v, err=%v, want 2", findings, err)
	}
	if !strings.Contains(findings[0].Message, "down") || !strings.Contains(findings[1].Message, "2001:db8::1") {
		t.Errorf("unexpected down/gateway findings: %+v", findings)
	}

	// Probe error.
	stubHostInterfaces(t, func() ([]hostInterface, error) { return nil, errors.New("permission denied") })
	findings, err = m.answerNetworkDeviceState()
	if err != nil || len(findings) != 1 || !strings.Contains(findings[0].Message, "permission denied") {
		t.Fatalf("probe-error findings = %+v, err=%v", findings, err)
	}
}

// VALIDATES: link attach failures recorded in manager.created report
// doctor-container-link-attach-failed with instance and restart fix, and clear
// on successful attach, ended(), or config removal.
// PREVENTS: stale link-attach findings surviving a retry, stop, or deletion.
func TestDoctorLinkAttachFailedAndRecovery(t *testing.T) {
	cfg := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24"]}},"instance":{"web":{"network":{"lan":{}}}}}`)
	eng := newFakeEngine()
	m := newManager()
	m.receive(eng)
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}

	if findings, err := m.answerLinkAttachFailed(); err != nil || len(findings) != 0 {
		t.Fatalf("healthy attach findings = %+v, err=%v", findings, err)
	}

	// Fail OwnedLinkCreate.
	eng.failLink = "eth0"
	if err := m.created(context.Background(), container.CreatedCall{Instance: "web", InitProcessID: os.Getpid()}); err == nil {
		t.Fatal("expected created to fail")
	}
	findings, err := m.answerLinkAttachFailed()
	if err != nil || len(findings) != 1 {
		t.Fatalf("attach-fail findings = %+v, err=%v", findings, err)
	}
	f := findings[0]
	if f.Code != codeLinkAttachFailed || f.Severity != severityError {
		t.Errorf("unexpected code/severity: %+v", f)
	}
	if !strings.Contains(f.Message, "web") {
		t.Errorf("message missing instance name: %q", f.Message)
	}
	if f.Fix != "ze request container restart name web" {
		t.Errorf("fix = %q, want %q", f.Fix, "ze request container restart name web")
	}

	// Recovery on successful created clears it.
	eng.failLink = ""
	if err := m.created(context.Background(), container.CreatedCall{Instance: "web", InitProcessID: os.Getpid()}); err != nil {
		t.Fatalf("recovery created failed: %v", err)
	}
	if findings, err = m.answerLinkAttachFailed(); err != nil || len(findings) != 0 {
		t.Fatalf("expected cleared after successful created, got %+v err=%v", findings, err)
	}

	// Fail with nil engine, then clear via ended().
	m.receive(nil)
	if err := m.created(context.Background(), container.CreatedCall{Instance: "web", InitProcessID: os.Getpid()}); err == nil {
		t.Fatal("expected created to fail without engine")
	}
	if findings, err = m.answerLinkAttachFailed(); err != nil || len(findings) != 1 {
		t.Fatalf("expected nil-engine attach finding, got %+v err=%v", findings, err)
	}
	m.ended(context.Background(), "web")
	if findings, err = m.answerLinkAttachFailed(); err != nil || len(findings) != 0 {
		t.Fatalf("expected cleared after ended, got %+v err=%v", findings, err)
	}

	// Fail again, then clear via apply removing instance from config.
	if err := m.created(context.Background(), container.CreatedCall{Instance: "web", InitProcessID: os.Getpid()}); err == nil {
		t.Fatal("expected created to fail without engine")
	}
	m.receive(eng)
	emptyNet := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24"]}}}`)
	if err := m.apply(context.Background(), emptyNet); err != nil {
		t.Fatalf("apply without instance failed: %v", err)
	}
	if findings, err = m.answerLinkAttachFailed(); err != nil || len(findings) != 0 {
		t.Fatalf("expected cleared after instance removal, got %+v err=%v", findings, err)
	}
}

// VALIDATES: non-zcn-/non-zc- host interfaces holding addresses inside a
// configured container network prefix report doctor-container-address-overlap-learned,
// while zcn-* and zc-* interfaces are ignored.
// PREVENTS: false positives from Ze's own bridges/veths or missed overlaps on
// external host interfaces.
func TestDoctorAddressOverlapLearned(t *testing.T) {
	cfg := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24","2001:db8::/64"]}}}`)
	eng := newFakeEngine()
	m := newManager()
	m.receive(eng)

	// No networks configured -> no findings.
	if findings, err := m.answerAddressOverlapLearned(); err != nil || len(findings) != 0 {
		t.Fatalf("empty config overlap findings = %+v, err=%v", findings, err)
	}

	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// Healthy: only Ze interfaces inside prefix, eth0 outside.
	stubHostInterfaces(t, func() ([]hostInterface, error) {
		return []hostInterface{
			{name: "zcn-lan", addrs: []netip.Addr{netip.MustParseAddr("192.0.2.1")}},
			{name: "zc-1-0", addrs: []netip.Addr{netip.MustParseAddr("192.0.2.2")}},
			{name: "eth0", addrs: []netip.Addr{netip.MustParseAddr("198.51.100.1")}},
		}, nil
	})
	if findings, err := m.answerAddressOverlapLearned(); err != nil || len(findings) != 0 {
		t.Fatalf("healthy overlap findings = %+v, err=%v", findings, err)
	}

	// Overlapping IPv4 and IPv6 on eth0.
	stubHostInterfaces(t, func() ([]hostInterface, error) {
		return []hostInterface{
			{name: "eth0", addrs: []netip.Addr{
				netip.MustParseAddr("192.0.2.50"),
				netip.MustParseAddr("2001:db8::50"),
			}},
		}, nil
	})
	findings, err := m.answerAddressOverlapLearned()
	if err != nil || len(findings) != 2 {
		t.Fatalf("overlap findings = %+v, err=%v, want 2", findings, err)
	}
	if findings[0].Code != codeAddressOverlapLearned || findings[0].Severity != severityWarning {
		t.Errorf("unexpected overlap finding: %+v", findings[0])
	}
	if !strings.Contains(findings[0].Message, "eth0") || !strings.Contains(findings[0].Message, "192.0.2.50") {
		t.Errorf("ipv4 overlap message unexpected: %q", findings[0].Message)
	}
	if !strings.Contains(findings[1].Message, "2001:db8::50") {
		t.Errorf("ipv6 overlap message unexpected: %q", findings[1].Message)
	}
	if findings[0].Fix == "" {
		t.Errorf("expected non-empty fix: %+v", findings[0])
	}

	// Probe error.
	stubHostInterfaces(t, func() ([]hostInterface, error) { return nil, errors.New("netlink failed") })
	findings, err = m.answerAddressOverlapLearned()
	if err != nil || len(findings) != 1 || findings[0].Code != codeAddressOverlapLearned {
		t.Fatalf("probe-error overlap findings = %+v, err=%v", findings, err)
	}
}

// VALIDATES: FirewallTablesReplace errors report doctor-container-translation-not-applied
// and clear on successful apply or when no tables are needed.
// PREVENTS: hiding firewall table refusal from doctor or keeping stale errors.
func TestDoctorTranslationNotAppliedAndRecovery(t *testing.T) {
	cfg := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24"]}}}`)
	eng := &failingDoctorEngine{fakeEngine: newFakeEngine()}
	m := newManager()
	m.receive(eng)

	if findings, err := m.answerTranslationNotApplied(); err != nil || len(findings) != 0 {
		t.Fatalf("healthy translation findings = %+v, err=%v", findings, err)
	}

	eng.tablesErr = errors.New("nft table rejected")
	if err := m.apply(context.Background(), cfg); err == nil {
		t.Fatal("expected apply to fail on firewall error")
	}
	findings, err := m.answerTranslationNotApplied()
	if err != nil || len(findings) != 1 {
		t.Fatalf("provoked translation findings = %+v, err=%v", findings, err)
	}
	if findings[0].Code != codeTranslationNotApplied || findings[0].Severity != severityError {
		t.Errorf("unexpected code/severity: %+v", findings[0])
	}
	if !strings.Contains(findings[0].Message, "nft table rejected") {
		t.Errorf("message missing firewall error: %q", findings[0].Message)
	}
	if findings[0].Fix != "ze show firewall ruleset" {
		t.Errorf("fix = %q, want %q", findings[0].Fix, "ze show firewall ruleset")
	}

	// Recovery clears error.
	eng.tablesErr = nil
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("recovery apply failed: %v", err)
	}
	if findings, err = m.answerTranslationNotApplied(); err != nil || len(findings) != 0 {
		t.Fatalf("expected cleared after recovery, got %+v err=%v", findings, err)
	}

	// Error followed by config needing no tables (!sendTables) clears it.
	eng.tablesErr = errors.New("still failing")
	if err := m.apply(context.Background(), cfg); err == nil {
		t.Fatal("expected apply to fail before no-tables apply")
	}
	noTablesCfg := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24"],"masquerade":false}}}`)
	eng.tablesErr = nil
	if err := m.apply(context.Background(), noTablesCfg); err != nil {
		t.Fatalf("no-tables apply failed: %v", err)
	}
	if findings, err = m.answerTranslationNotApplied(); err != nil || len(findings) != 0 {
		t.Fatalf("expected cleared after no-tables apply, got %+v err=%v", findings, err)
	}
}

// VALIDATES: forwarding check reads /proc/sys/net/ipv{4,6}/conf/all/forwarding
// for active configured network families and warns when trimmed value is "0".
// PREVENTS: warning on inactive families or missing disabled forwarding.
func TestDoctorForwardingDisabled(t *testing.T) {
	v4Only := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24"]}}}`)
	dual := mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24","2001:db8::/64"]}}}`)
	eng := newFakeEngine()
	m := newManager()
	m.receive(eng)

	stubProcFile(t, func(path string) ([]byte, error) {
		if path == forwardingIPv4ProcPath {
			return []byte("0\n"), nil
		}
		if path == forwardingIPv6ProcPath {
			return []byte("0\n"), nil
		}
		return nil, os.ErrNotExist
	})

	// No networks configured -> no findings even when both sysctls are 0.
	if findings, err := m.answerForwardingDisabled(); err != nil || len(findings) != 0 {
		t.Fatalf("empty config forwarding findings = %+v, err=%v", findings, err)
	}

	// IPv4-only network warns only on IPv4.
	if err := m.apply(context.Background(), v4Only); err != nil {
		t.Fatalf("apply v4Only: %v", err)
	}
	findings, err := m.answerForwardingDisabled()
	if err != nil || len(findings) != 1 {
		t.Fatalf("v4Only forwarding findings = %+v, err=%v, want 1", findings, err)
	}
	if findings[0].Code != codeForwardingDisabled || findings[0].Severity != severityWarning {
		t.Errorf("unexpected forwarding finding: %+v", findings[0])
	}
	if findings[0].Fix != "set sysctl setting net.ipv4.conf.all.forwarding value 1" {
		t.Errorf("fix = %q", findings[0].Fix)
	}

	// Dual-stack network warns on both when both are 0.
	if err := m.apply(context.Background(), dual); err != nil {
		t.Fatalf("apply dual: %v", err)
	}
	findings, err = m.answerForwardingDisabled()
	if err != nil || len(findings) != 2 {
		t.Fatalf("dual forwarding findings = %+v, err=%v, want 2", findings, err)
	}
	if findings[1].Fix != "set sysctl setting net.ipv6.conf.all.forwarding value 1" {
		t.Errorf("ipv6 fix = %q", findings[1].Fix)
	}

	// Healthy when both are 1.
	stubProcFile(t, func(string) ([]byte, error) { return []byte("1\n"), nil })
	if findings, err = m.answerForwardingDisabled(); err != nil || len(findings) != 0 {
		t.Fatalf("healthy forwarding findings = %+v, err=%v", findings, err)
	}
}

// VALIDATES: empty resolver lists recorded by contribute report
// doctor-container-resolver-empty and clear on non-empty resolve or ended().
// PREVENTS: silent DNS failure in containers or stale resolver warnings.
func TestDoctorResolverEmptyAndRecovery(t *testing.T) {
	prevDir, prevHost := resolvBaseDir, hostResolvPath
	resolvBaseDir = t.TempDir()
	hostResolvPath = filepath.Join(t.TempDir(), "resolv.conf")
	t.Cleanup(func() {
		resolvBaseDir = prevDir
		hostResolvPath = prevHost
	})
	if err := os.WriteFile(hostResolvPath, []byte("# no nameservers\n"), 0o644); err != nil {
		t.Fatalf("write empty host resolv.conf: %v", err)
	}

	m := newManager()
	if findings, err := m.answerResolverEmpty(); err != nil || len(findings) != 0 {
		t.Fatalf("initial resolver findings = %+v, err=%v", findings, err)
	}

	if _, err := m.contribute("web"); err != nil {
		t.Fatalf("contribute empty: %v", err)
	}
	findings, err := m.answerResolverEmpty()
	if err != nil || len(findings) != 1 {
		t.Fatalf("empty resolver findings = %+v, err=%v, want 1", findings, err)
	}
	f := findings[0]
	if f.Code != codeResolverEmpty || f.Severity != severityWarning {
		t.Errorf("unexpected code/severity: %+v", f)
	}
	if !strings.Contains(f.Message, "web") {
		t.Errorf("message missing instance name: %q", f.Message)
	}
	if !strings.Contains(f.Fix, "set container instance web name-server") {
		t.Errorf("fix = %q", f.Fix)
	}

	// Non-empty resolve clears it.
	if err := os.WriteFile(hostResolvPath, []byte("nameserver 192.0.2.53\n"), 0o644); err != nil {
		t.Fatalf("write populated host resolv.conf: %v", err)
	}
	if _, err := m.contribute("web"); err != nil {
		t.Fatalf("contribute populated: %v", err)
	}
	if findings, err = m.answerResolverEmpty(); err != nil || len(findings) != 0 {
		t.Fatalf("expected cleared after non-empty resolve, got %+v err=%v", findings, err)
	}

	// Empty again, cleared by ended().
	if err := os.WriteFile(hostResolvPath, []byte("# empty\n"), 0o644); err != nil {
		t.Fatalf("rewrite empty host resolv.conf: %v", err)
	}
	if _, err := m.contribute("web"); err != nil {
		t.Fatalf("contribute empty again: %v", err)
	}
	m.ended(context.Background(), "web")
	if findings, err = m.answerResolverEmpty(); err != nil || len(findings) != 0 {
		t.Fatalf("expected cleared after ended, got %+v err=%v", findings, err)
	}
}
