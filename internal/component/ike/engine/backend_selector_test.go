// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- data-plane selector registration, offline capability verification, startup backend load, and live reload backend switching
// Related: register.go -- ike DataPlaneSelector, ConfigNeeds, OptionalDependencies, and runEngine
// Related: apply.go -- applyReloadWithBackendSwitch, teardownForBackendSwitchLocked, restoreBackendLocked
// Related: config_verify_commit.go -- verifyIPsecCommit, verifyStaticBackendCapabilities

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/firewall"
	_ "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	selectorCallbackVerify      = "ze-plugin-callback:config-verify"
	selectorCallbackApply       = "ze-plugin-callback:config-apply"
	selectorCallbackRollback    = "ze-plugin-callback:config-rollback"
	selectorCallbackPostStartup = "ze-plugin-callback:post-startup"
	selectorWantFixKernel       = "set vpn ipsec backend kernel"
	selectorWantFixVPP          = "set vpn ipsec backend vpp"
	selectorTestPluginIKE       = "ike"
	selectorTestConfPath        = "test.conf"
	selectorTestPolicyA         = "pol-a"
	selectorTestPolicyB         = "pol-b"
	selectorTestPrefixA         = "192.0.2.0/24"
	selectorTestPrefixB         = "203.0.113.0/24"
)

var selectorBackendSeq atomic.Uint64

// selectorSwitchDP wraps policyIfaceDP with Close counting and mutex-guarded
// policy/interface tracking so backend-switch and reload tests observe exact
// close, policy-release, and SetPolicyInterface ordering safely under -race.
type selectorSwitchDP struct {
	*policyIfaceDP
	mu         sync.Mutex
	closeCount atomic.Int32
}

func (d *selectorSwitchDP) SetPolicyInterface(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.policyIfaceDP.SetPolicyInterface(name)
}

func (d *selectorSwitchDP) InstallPolicy(p dataplane.SPParams) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.policyIfaceDP.InstallPolicy(p)
}

func (d *selectorSwitchDP) RemovePolicyParams(p dataplane.SPParams) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.policyIfaceDP.RemovePolicyParams(p)
}

func (d *selectorSwitchDP) boundInterface() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.bound
}

func (d *selectorSwitchDP) boundInterfaceCalls() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.boundNames)
}

func (d *selectorSwitchDP) installedCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.installed)
}

func (d *selectorSwitchDP) removedCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.removed)
}

func (d *selectorSwitchDP) Close() error {
	d.closeCount.Add(1)
	return d.policyIfaceDP.Close()
}

// isolateSelectorRegistry replaces the plugin registry for the duration of t
// with the real ike, iface (with deterministic kernel+vpp backends), and
// firewall registrations, optionally adding a synthetic vpp provider plugin.
func isolateSelectorRegistry(t *testing.T, includeVPP bool) {
	t.Helper()
	ikeReg := registry.Lookup(selectorTestPluginIKE)
	if ikeReg == nil {
		t.Fatal("ike registration missing")
	}
	ifaceReg := registry.Lookup("interface")
	if ifaceReg == nil {
		t.Fatal("interface registration missing")
	}
	fwReg := registry.Lookup("firewall")
	if fwReg == nil {
		t.Fatal("firewall registration missing")
	}
	// Warm the YANG schema cache while every init()-registered module is live.
	if _, err := config.YANGSchema(); err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}

	origOverride := ikeDataplaneFn
	ikeDataplaneFn = func() string { return "" }
	_ = dataplane.CloseBackend() //nolint:errcheck // ensure offline validate sees no leftover dataplane

	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() {
		registry.Restore(snap)
		ikeDataplaneFn = origOverride
		_ = dataplane.CloseBackend() //nolint:errcheck // best-effort test cleanup
	})

	ifaceCopy := *ifaceReg
	ifaceCopy.Dependencies = nil
	ifaceCopy.DataPlaneSelector = &registry.DataPlaneSelector{
		LeafPath:           ifaceReg.DataPlaneSelector.LeafPath,
		Roots:              ifaceReg.DataPlaneSelector.Roots,
		SelectsDataPlane:   ifaceReg.DataPlaneSelector.SelectsDataPlane,
		RegisteredBackends: func() []string { return []string{defaultIKEDataplane, backendVPP} },
	}
	if err := registry.Register(ifaceCopy); err != nil {
		t.Fatalf("register iface copy: %v", err)
	}
	if err := registry.Register(*fwReg); err != nil {
		t.Fatalf("register firewall copy: %v", err)
	}
	if err := registry.Register(*ikeReg); err != nil {
		t.Fatalf("register ike copy: %v", err)
	}
	if includeVPP {
		if err := registry.Register(registry.Registration{
			Name:        vppPlugin,
			Description: "synthetic vpp provider for selector test",
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
		}); err != nil {
			t.Fatalf("register synthetic vpp provider: %v", err)
		}
	}
}

// VALIDATES: spec-ipsec-dataplane-selector AC-1 and AC-3 -- ike registers
// OptionalDependencies ["vpp"], ConfigNeeds for vpn ipsec backend vpp, and
// DataPlaneSelector on /vpn/ipsec/backend (Roots ["vpn"], non-HoldsBoot) with
// zero legacy DataPlaneFeatures; config doors accept kernel under kernel,
// refuse retired "xfrm" and test-only "noop" naming registered backends and
// `set vpn ipsec backend kernel`, and treat omitted `vpn ipsec backend` under
// `interface backend vpp` as a cross-plane mismatch (refused at validate/read
// with `set vpn ipsec backend vpp`, and excluded at LoadConfigForStart under
// doctor-dataplane-mismatch).
// PREVENTS: ike remaining pinned to kernel-only DataPlaneFeatures or accepting
// retired/test backend names.
func TestIKESelectorRegistrationAndVerdict(t *testing.T) {
	reg := registry.LookupWithoutYANG(selectorTestPluginIKE)
	if reg == nil {
		t.Fatal("registry.LookupWithoutYANG(\"ike\") = nil")
	}
	if len(reg.DataPlaneFeatures) != 0 {
		t.Errorf("ike DataPlaneFeatures = %+v, want empty (replaced by DataPlaneSelector)", reg.DataPlaneFeatures)
	}
	if !slices.Contains(reg.OptionalDependencies, vppPlugin) {
		t.Errorf("ike OptionalDependencies = %v, want %q included", reg.OptionalDependencies, vppPlugin)
	}
	if len(reg.ConfigNeeds) != 1 {
		t.Fatalf("ike ConfigNeeds len = %d, want 1", len(reg.ConfigNeeds))
	}
	need := reg.ConfigNeeds[0]
	if !slices.Equal(need.Path, []string{configRootVPN, "ipsec", "backend"}) || need.Value != backendVPP || !slices.Equal(need.Providers, []string{vppPlugin}) {
		t.Errorf("ike ConfigNeeds[0] = %+v, want vpn/ipsec/backend==vpp -> [vpp]", need)
	}
	if reg.DataPlaneSelector == nil {
		t.Fatal("ike DataPlaneSelector = nil, want non-nil")
	}
	if reg.DataPlaneSelector.LeafPath != ikeBackendLeafPath {
		t.Errorf("DataPlaneSelector.LeafPath = %q, want %q", reg.DataPlaneSelector.LeafPath, ikeBackendLeafPath)
	}
	if !slices.Equal(reg.DataPlaneSelector.Roots, []string{configRootVPN}) {
		t.Errorf("DataPlaneSelector.Roots = %v, want [%s]", reg.DataPlaneSelector.Roots, configRootVPN)
	}
	if reg.DataPlaneSelector.RegisteredBackends == nil {
		t.Fatal("DataPlaneSelector.RegisteredBackends = nil")
	}
	if reg.HoldsBoot {
		t.Error("ike HoldsBoot = true, want false so start-time mismatch leaves vpn off")
	}

	isolateSelectorRegistry(t, true)

	// 1. Valid kernel under interface backend kernel passes both ReadConfig and VerifyPluginConfig.
	const kernelOK = `
interface {
    backend kernel;
}
vpn {
    ipsec {
        backend kernel;
        unmatched bypass;
    }
}
`
	if _, err := config.ReadConfig(kernelOK, selectorTestConfPath, nil); err != nil {
		t.Fatalf("ReadConfig(kernel/kernel) failed: %v", err)
	}
	parsedOK, err := config.ParseTreeForValidation(kernelOK)
	if err != nil {
		t.Fatalf("ParseTreeForValidation(kernel/kernel): %v", err)
	}
	if errs := config.VerifyPluginConfig(parsedOK); len(errs) != 0 {
		t.Fatalf("VerifyPluginConfig(kernel/kernel) = %v, want none", errs)
	}

	// 2. Retired "xfrm" and test-only "noop" are refused naming registered
	// production backends and `set vpn ipsec backend kernel`.
	for _, bad := range []string{"xfrm", "noop", "bogus"} {
		cfgText := "interface { backend kernel; }\nvpn { ipsec { backend " + bad + "; unmatched bypass; } }\n"
		if _, err := config.ReadConfig(cfgText, selectorTestConfPath, nil); err == nil {
			t.Errorf("ReadConfig(backend %q) succeeded, want refusal", bad)
		} else if !strings.Contains(err.Error(), selectorWantFixKernel) {
			t.Errorf("ReadConfig(backend %q) error = %q, want %q", bad, err.Error(), selectorWantFixKernel)
		}
		parsedBad, parseErr := config.ParseTreeForValidation(cfgText)
		if parseErr != nil {
			t.Fatalf("ParseTreeForValidation(backend %q): %v", bad, parseErr)
		}
		errs := config.VerifyPluginConfig(parsedBad)
		if len(errs) == 0 {
			t.Errorf("VerifyPluginConfig(backend %q) = none, want refusal", bad)
		} else if !strings.Contains(errs[0].Error(), selectorWantFixKernel) {
			t.Errorf("VerifyPluginConfig(backend %q) = %q, want %q", bad, errs[0].Error(), selectorWantFixKernel)
		}
	}

	// 3. Cross-plane mismatch: interface backend vpp + vpn ipsec omitting
	// backend (default kernel) is refused at ReadConfig/VerifyPluginConfig with
	// `set vpn ipsec backend vpp`, and excluded cleanly at LoadConfigForStart.
	const mismatchCfg = `
interface {
    backend vpp;
}
vpn {
    ipsec {
        unmatched bypass;
    }
}
`
	if _, err := config.ReadConfig(mismatchCfg, selectorTestConfPath, nil); err == nil {
		t.Fatal("ReadConfig(vpp iface + default kernel ipsec) succeeded, want mismatch refusal")
	} else {
		msg := err.Error()
		if !strings.Contains(msg, `vpn ipsec backend "kernel"`) {
			t.Errorf("mismatch refusal %q does not name vpn ipsec backend \"kernel\"", msg)
		}
		if !strings.Contains(msg, selectorWantFixVPP) {
			t.Errorf("mismatch refusal %q does not name fix %q", msg, selectorWantFixVPP)
		}
	}

	startRes, err := config.ReadConfigForStart(mismatchCfg, selectorTestConfPath, nil)
	if err != nil {
		t.Fatalf("ReadConfigForStart(vpp iface + default kernel ipsec) returned error %v, want startup exclusion", err)
	}
	if startRes.Tree.GetContainer(configRootVPN) != nil {
		t.Error("ReadConfigForStart left vpn root in tree after data-plane mismatch exclusion")
	}
	if len(startRes.ExcludedDataPlane) == 0 {
		t.Fatal("ReadConfigForStart recorded 0 ExcludedDataPlane entries, want at least 1")
	}
	foundFix := false
	for _, ex := range startRes.ExcludedDataPlane {
		if strings.Contains(ex.Fix, selectorWantFixVPP) {
			foundFix = true
		}
	}
	if !foundFix {
		t.Errorf("ExcludedDataPlane = %+v, want fix %q", startRes.ExcludedDataPlane, selectorWantFixVPP)
	}
}

// VALIDATES: spec-ipsec-dataplane-selector AC-3 -- when the optional `vpp`
// plugin is absent from the build (!ze_vpp), `vpn ipsec backend vpp` is refused
// via ConfigNeeds naming `plugin vpp` and build tag `ze_vpp`, while retired
// `"xfrm"` and unknown `"bogus"` still refuse via DataPlaneSelector naming
// `set vpn ipsec backend kernel`.
// PREVENTS: a !ze_vpp binary accepting `vpn ipsec backend vpp` at validate or
// commit and failing later at apply time.
func TestIKEConfigNeedRefusesVPPWithoutProvider(t *testing.T) {
	isolateSelectorRegistry(t, false)

	const vppCfg = `
interface {
    backend kernel;
}
vpn {
    ipsec {
        backend vpp;
        interface wan0;
        unmatched bypass;
    }
}
`
	_, err := config.ReadConfig(vppCfg, selectorTestConfPath, nil)
	if err == nil {
		t.Fatal("ReadConfig(vpn ipsec backend vpp without vpp plugin) succeeded, want refusal")
	}
	if !errors.Is(err, config.ErrAbsentOptionalProvider) {
		t.Errorf("error %v does not wrap ErrAbsentOptionalProvider", err)
	}
	msg := err.Error()
	for _, want := range []string{"vpn ipsec backend vpp", "plugin vpp", "ze_vpp"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q missing %q", msg, want)
		}
	}

	parsed, parseErr := config.ParseTreeForValidation(vppCfg)
	if parseErr != nil {
		t.Fatalf("ParseTreeForValidation(vpp without provider): %v", parseErr)
	}
	errs := config.VerifyPluginConfig(parsed)
	if len(errs) == 0 {
		t.Fatal("VerifyPluginConfig(vpn ipsec backend vpp without vpp plugin) = none, want refusal")
	}
	foundAbsent := slices.ContainsFunc(errs, func(e error) bool {
		return errors.Is(e, config.ErrAbsentOptionalProvider) &&
			strings.Contains(e.Error(), "vpn ipsec backend vpp") &&
			strings.Contains(e.Error(), "ze_vpp")
	})
	if !foundAbsent {
		t.Errorf("VerifyPluginConfig = %v, want ErrAbsentOptionalProvider naming vpn ipsec backend vpp and ze_vpp", errs)
	}

	// Retired "xfrm" still produces the unknown-backend selector refusal.
	const xfrmCfg = `
interface {
    backend kernel;
}
vpn {
    ipsec {
        backend xfrm;
        unmatched bypass;
    }
}
`
	if _, err := config.ReadConfig(xfrmCfg, selectorTestConfPath, nil); err == nil {
		t.Fatal("ReadConfig(backend xfrm) succeeded, want refusal")
	} else if !strings.Contains(err.Error(), selectorWantFixKernel) {
		t.Errorf("ReadConfig(backend xfrm) = %q, want %q", err.Error(), selectorWantFixKernel)
	}
}

// VALIDATES: spec-ipsec-dataplane-selector AC-4 -- offline validateIPsecSections
// enforces a backend's registered static BackendCapabilities
// (PolicyInterfaceRequired, CatchAllUnavailable, SACountersUnavailable,
// SAOptionsCheck) on all builds without naming any backend in the engine.
// PREVENTS: offline capability enforcement regressing on !ze_vpp builds.
func TestValidateIPsecSectionsEnforcesStaticCapabilities(t *testing.T) {
	origOverride := ikeDataplaneFn
	ikeDataplaneFn = func() string { return "" }
	_ = dataplane.CloseBackend() //nolint:errcheck // ensure offline validate path
	t.Cleanup(func() {
		ikeDataplaneFn = origOverride
		_ = dataplane.CloseBackend() //nolint:errcheck // best-effort cleanup
	})

	fakeBackend := "test-static-caps-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	dataplane.RegisterCapabilities(fakeBackend, dataplane.BackendCapabilities{
		PolicyInterfaceRequired: true,
		CatchAllUnavailable:     true,
		SACountersUnavailable:   true,
		SAOptionsCheck: func(o dataplane.SAOptions) error {
			if o.ICMPErrorCheck {
				return dataplane.ErrSAOptionRefused
			}
			if o.DF == dataplane.DFSet {
				return dataplane.ErrSAOptionRefused
			}
			return nil
		},
	})

	sectionOf := func(body string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: configRootVPN, Data: `{"vpn":{"ipsec":` + body + `}}`}}
	}

	if err := validateIPsecSections(sectionOf(`{"backend":"` + fakeBackend + `","unmatched":"bypass"}`)); err == nil {
		t.Error("missing interface accepted, want refusal")
	}
	if err := validateIPsecSections(sectionOf(`{"backend":"` + fakeBackend + `","interface":"wan0","unmatched":"discard"}`)); err == nil {
		t.Error("unmatched discard accepted, want refusal")
	} else if !errors.Is(err, dataplane.ErrNoNodeWideSPD) {
		t.Errorf("unmatched discard error = %v, want ErrNoNodeWideSPD", err)
	}
	if err := validateIPsecSections(sectionOf(`{"backend":"` + fakeBackend + `","interface":"wan0","unmatched":"bypass","esp-group":{"g1":{"life-bytes":"65536","proposal":{"1":{"encryption":"aes256gcm"}}}}}`)); err == nil {
		t.Error("life-bytes accepted, want refusal")
	}
	if err := validateIPsecSections(sectionOf(`{"backend":"` + fakeBackend + `","interface":"wan0","unmatched":"bypass","ike-group":{"i1":{"proposal":{"1":{"encryption":"aes256gcm","hash":"sha256","dh-group":"14"}}}},"esp-group":{"e1":{"proposal":{"1":{"encryption":"aes256gcm"}}}},"site-to-site":{"peer":{"p1":{"ike-group":"i1","esp-group":"e1","local-address":"auto","remote-address":"203.0.113.2","authentication":{"mode":"pre-shared-secret","pre-shared-secret":"k"}}}}}`)); err == nil {
		t.Error("default icmp-error-check true accepted, want refusal")
	} else if !errors.Is(err, dataplane.ErrSAOptionRefused) {
		t.Errorf("icmp-error-check error = %v, want ErrSAOptionRefused", err)
	}
	if err := validateIPsecSections(sectionOf(`{"backend":"` + fakeBackend + `","interface":"wan0","unmatched":"bypass","ike-group":{"i1":{"proposal":{"1":{"encryption":"aes256gcm","hash":"sha256","dh-group":"14"}}}},"esp-group":{"e1":{"proposal":{"1":{"encryption":"aes256gcm"}}}},"site-to-site":{"peer":{"p1":{"ike-group":"i1","esp-group":"e1","local-address":"auto","remote-address":"203.0.113.2","icmp-error-check":"false","df-bit":"set","authentication":{"mode":"pre-shared-secret","pre-shared-secret":"k"}}}}}`)); err == nil {
		t.Error("df-bit set accepted, want refusal")
	} else if !errors.Is(err, dataplane.ErrSAOptionRefused) {
		t.Errorf("df-bit set error = %v, want ErrSAOptionRefused", err)
	}
	if err := validateIPsecSections(sectionOf(`{"backend":"` + fakeBackend + `","interface":"wan0","unmatched":"bypass","ike-group":{"i1":{"proposal":{"1":{"encryption":"aes256gcm","hash":"sha256","dh-group":"14"}}}},"esp-group":{"e1":{"proposal":{"1":{"encryption":"aes256gcm"}}}},"site-to-site":{"peer":{"p1":{"ike-group":"i1","esp-group":"e1","local-address":"auto","remote-address":"203.0.113.2","icmp-error-check":"false","df-bit":"clear","authentication":{"mode":"pre-shared-secret","pre-shared-secret":"k"}}}}}`)); err != nil {
		t.Errorf("valid config refused: %v", err)
	}
}

// ikeEngineTestHarness drives runEngine over an in-process bridged pipe through
// Stages 1..5 and exposes config-verify, config-apply, config-rollback, and
// clean shutdown helpers.
type ikeEngineTestHarness struct {
	ctx        context.Context
	cancel     context.CancelFunc
	clientConn net.Conn
	hostConn   net.Conn
	mux        *rpc.MuxConn
	bridge     *rpc.DirectBridge
	exitCh     chan int
	wg         sync.WaitGroup
	stopped    bool
}

func startIKEEngineHarness(t *testing.T, initialSections []rpc.ConfigSection) *ikeEngineTestHarness {
	t.Helper()

	origLog := loggerPtr.Load()
	origBus := getEventBus()
	origTable := activeTablePtr.Swap(nil)
	origReEst := reEstablishFn.Swap(nil)
	origQueue := ikeIssueQueue.Swap(nil)
	peersMu.RLock()
	origPeers := activePeersMap
	peersMu.RUnlock()

	bus := &countingIKEBus{}
	setLogger(slogutil.DiscardLogger())
	setEventBus(bus)
	setActivePeers(nil)

	ctx, cancel := context.WithTimeout(t.Context(), inertnessStage1Timeout)
	clientConn, hostConn := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	})

	h := &ikeEngineTestHarness{
		ctx:        ctx,
		cancel:     cancel,
		clientConn: clientConn,
		hostConn:   hostConn,
		mux:        mux,
		bridge:     bridge,
		exitCh:     make(chan int, 1),
	}
	h.wg.Go(func() {
		h.exitCh <- runEngine(rpc.NewBridgedConn(clientConn, bridge))
	})

	t.Cleanup(func() {
		h.shutdown(t)
		loggerPtr.Store(origLog)
		setEventBus(origBus)
		activeTablePtr.Store(origTable)
		reEstablishFn.Store(origReEst)
		ikeIssueQueue.Store(origQueue)
		setActivePeers(origPeers)
		_ = dataplane.CloseBackend() //nolint:errcheck // best-effort test cleanup
	})

	nextReq := func(want string) *rpc.Request {
		t.Helper()
		select {
		case req := <-mux.Requests():
			if req == nil {
				t.Fatalf("connection closed waiting for %s", want)
			}
			if req.Method != want {
				t.Fatalf("method = %q, want %q", req.Method, want)
			}
			return req
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s: %v", want, ctx.Err())
			return nil
		}
	}

	regReq := nextReq(rpc.MethodDeclareRegistration)
	if err := mux.SendResult(ctx, regReq.ID, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      selectorTestPluginIKE,
	}); err != nil {
		t.Fatalf("send stage 1 result: %v", err)
	}
	if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, &rpc.ConfigureInput{Sections: initialSections}); err != nil {
		t.Fatalf("stage 2 configure: %v", err)
	}
	capReq := nextReq(inertnessDeclareCapMethod)
	if err := mux.SendOK(ctx, capReq.ID); err != nil {
		t.Fatalf("send stage 3 ok: %v", err)
	}
	if _, err := mux.CallRPC(ctx, inertnessShareRegMethod, &rpc.ShareRegistryInput{}); err != nil {
		t.Fatalf("stage 4 share-registry: %v", err)
	}
	readyReq := nextReq(inertnessReadyMethod)
	if err := mux.SendOK(ctx, readyReq.ID); err != nil {
		t.Fatalf("send stage 5 ok: %v", err)
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		t.Fatalf("runtime-ready: %v", err)
	}
	if _, err := bridge.SendCallback(ctx, selectorCallbackPostStartup, nil); err != nil {
		t.Fatalf("post-startup: %v", err)
	}
	return h
}

func (h *ikeEngineTestHarness) verify(t *testing.T, sections []rpc.ConfigSection) rpc.ConfigVerifyOutput {
	t.Helper()
	raw, err := json.Marshal(&rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		t.Fatalf("marshal config-verify: %v", err)
	}
	ans, err := h.bridge.SendCallback(h.ctx, selectorCallbackVerify, raw)
	if err != nil {
		t.Fatalf("config-verify transport error: %v", err)
	}
	var out rpc.ConfigVerifyOutput
	if err := json.Unmarshal(ans, &out); err != nil {
		t.Fatalf("unmarshal config-verify output: %v", err)
	}
	return out
}

func (h *ikeEngineTestHarness) apply(t *testing.T) rpc.ConfigApplyOutput {
	t.Helper()
	raw, err := json.Marshal(&rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootVPN}},
	})
	if err != nil {
		t.Fatalf("marshal config-apply: %v", err)
	}
	ans, err := h.bridge.SendCallback(h.ctx, selectorCallbackApply, raw)
	if err != nil {
		t.Fatalf("config-apply transport error: %v", err)
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(ans, &out); err != nil {
		t.Fatalf("unmarshal config-apply output: %v", err)
	}
	return out
}

// committed tells the engine that every plugin applied the transaction.
func (h *ikeEngineTestHarness) committed(t *testing.T, txID string) {
	t.Helper()
	raw, err := json.Marshal(struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID})
	if err != nil {
		t.Fatalf("marshal config-committed: %v", err)
	}
	if _, err := h.bridge.SendCallback(h.ctx, "ze-plugin-callback:config-committed", raw); err != nil {
		t.Fatalf("config-committed error: %v", err)
	}
}

func (h *ikeEngineTestHarness) rollback(t *testing.T, txID string) {
	t.Helper()
	raw, err := json.Marshal(struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID})
	if err != nil {
		t.Fatalf("marshal config-rollback: %v", err)
	}
	if _, err := h.bridge.SendCallback(h.ctx, selectorCallbackRollback, raw); err != nil {
		t.Fatalf("config-rollback error: %v", err)
	}
}

func (h *ikeEngineTestHarness) shutdown(t *testing.T) {
	t.Helper()
	if h.stopped {
		return
	}
	h.stopped = true
	h.bridge.CloseCallbacks()
	_ = h.mux.Close()        //nolint:errcheck // trigger clean shutdown
	_ = h.hostConn.Close()   //nolint:errcheck // trigger clean shutdown
	_ = h.clientConn.Close() //nolint:errcheck // trigger clean shutdown
	select {
	case code := <-h.exitCh:
		if code != 0 {
			t.Errorf("runEngine shutdown exit code = %d, want 0", code)
		}
	case <-time.After(inertnessStage1Timeout):
		t.Fatal("timed out waiting for runEngine shutdown")
	}
	h.wg.Wait()
	h.cancel()
}

func selectorPolicySection(backend, policyName, localPrefix string) []rpc.ConfigSection {
	return []rpc.ConfigSection{{
		Root: configRootVPN,
		Data: `{"vpn":{"ipsec":{` +
			`"backend":"` + backend + `",` +
			`"unmatched":"bypass",` +
			`"application-override":"allow",` +
			`"policy":{"` + policyName + `":{"action":"bypass","order":100,"direction":"out",` +
			`"local":{"prefix":"` + localPrefix + `"},"remote":{"prefix":"198.51.100.0/24"}}}` +
			`}}}`,
	}}
}

// VALIDATES: spec-ipsec-dataplane-selector AC-2 -- runEngine parses cfg in
// OnConfigure before calling ensureInitialized(wantName) so it loads the
// configured `vpn ipsec backend`, and still lets `ze.test.ike.dataplane`
// outrank cfg.Backend when set.
// PREVENTS: runEngine calling dataplane.Load before parsing sections or
// ignoring cfg.Backend.
func TestIKEEngineLoadsConfiguredBackend(t *testing.T) {
	registerFake := func(label string) (string, *atomic.Int32, *selectorSwitchDP) {
		var loads atomic.Int32
		dp := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
		name := "test-ike-load-" + label + "-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(name, func() (dataplane.Dataplane, error) {
			loads.Add(1)
			return dp, nil
		}); err != nil {
			t.Fatalf("register %q: %v", name, err)
		}
		return name, &loads, dp
	}

	t.Run("loads configured backend when override is unset", func(t *testing.T) {
		origOverride := ikeDataplaneFn
		ikeDataplaneFn = func() string { return "" }
		t.Cleanup(func() { ikeDataplaneFn = origOverride })

		nameA, loadsA, dpA := registerFake("a")
		_, loadsB, _ := registerFake("b")

		h := startIKEEngineHarness(t, selectorPolicySection(nameA, selectorTestPolicyA, selectorTestPrefixA))
		if got := loadsA.Load(); got != 1 {
			t.Errorf("backend A load count = %d, want 1", got)
		}
		if got := loadsB.Load(); got != 0 {
			t.Errorf("backend B load count = %d, want 0", got)
		}
		gotDP, gotName := dataplane.GetNamed()
		if gotDP != dpA || gotName != nameA {
			t.Errorf("dataplane.GetNamed() = (%v, %q), want (%p, %q)", gotDP, gotName, dpA, nameA)
		}

		h.shutdown(t)
		if got := dpA.closeCount.Load(); got != 1 {
			t.Errorf("backend A close count after shutdown = %d, want 1", got)
		}
	})

	t.Run("private test override outranks configured backend", func(t *testing.T) {
		nameA, loadsA, _ := registerFake("cfg")
		nameOverride, loadsOverride, dpOverride := registerFake("override")

		origOverride := ikeDataplaneFn
		ikeDataplaneFn = func() string { return nameOverride }
		t.Cleanup(func() { ikeDataplaneFn = origOverride })

		h := startIKEEngineHarness(t, selectorPolicySection(nameA, selectorTestPolicyA, selectorTestPrefixA))
		if got := loadsOverride.Load(); got != 1 {
			t.Errorf("override backend load count = %d, want 1", got)
		}
		if got := loadsA.Load(); got != 0 {
			t.Errorf("configured backend load count = %d, want 0", got)
		}
		gotDP, gotName := dataplane.GetNamed()
		if gotDP != dpOverride || gotName != nameOverride {
			t.Errorf("dataplane.GetNamed() = (%v, %q), want (%p, %q)", gotDP, gotName, dpOverride, nameOverride)
		}
		h.shutdown(t)
	})
}

// VALIDATES: spec-ipsec-dataplane-selector AC-2 -- a live config reload that
// changes `vpn ipsec backend` releases the old backend's SPD, closes the old
// backend, loads the new backend, and installs the new configuration on it.
// PREVENTS: backend changes being silently ignored across reload or stranding
// SPD entries on the old backend.
func TestIKEEngineReloadSwitchesBackend(t *testing.T) {
	origOverride := ikeDataplaneFn
	ikeDataplaneFn = func() string { return "" }
	t.Cleanup(func() { ikeDataplaneFn = origOverride })

	var loadsA, loadsB atomic.Int32
	dpA := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
	dpB := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
	nameA := "test-ike-switch-a-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	nameB := "test-ike-switch-b-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	if err := dataplane.Register(nameA, func() (dataplane.Dataplane, error) {
		loadsA.Add(1)
		return dpA, nil
	}); err != nil {
		t.Fatalf("register %q: %v", nameA, err)
	}
	if err := dataplane.Register(nameB, func() (dataplane.Dataplane, error) {
		loadsB.Add(1)
		return dpB, nil
	}); err != nil {
		t.Fatalf("register %q: %v", nameB, err)
	}

	h := startIKEEngineHarness(t, selectorPolicySection(nameA, selectorTestPolicyA, selectorTestPrefixA))
	if len(dpA.installed) == 0 {
		t.Fatal("backend A has 0 installed policies after startup, want pol-a installed")
	}

	if out := h.verify(t, selectorPolicySection(nameB, selectorTestPolicyB, selectorTestPrefixB)); out.Status != rpc.StatusOK {
		t.Fatalf("config-verify switching to %q failed: %+v", nameB, out)
	}
	if out := h.apply(t); out.Status != rpc.StatusOK {
		t.Fatalf("config-apply switching to %q failed: %+v", nameB, out)
	}

	if got := dpA.closeCount.Load(); got != 1 {
		t.Errorf("old backend A close count = %d, want 1", got)
	}
	if len(dpA.removed) == 0 {
		t.Error("old backend A had 0 removed policies during switch, want old SPD released before close")
	}
	if got := loadsB.Load(); got != 1 {
		t.Errorf("new backend B load count = %d, want 1", got)
	}
	gotDP, gotName := dataplane.GetNamed()
	if gotDP != dpB || gotName != nameB {
		t.Errorf("dataplane.GetNamed() = (%v, %q), want (%p, %q)", gotDP, gotName, dpB, nameB)
	}
	if len(dpB.installed) == 0 {
		t.Error("new backend B has 0 installed policies after switch, want pol-b installed")
	}

	h.shutdown(t)
	if got := dpB.closeCount.Load(); got != 1 {
		t.Errorf("new backend B close count after shutdown = %d, want 1", got)
	}
}

// VALIDATES: spec-ipsec-dataplane-selector AC-2 and R-5 -- when a live reload
// backend switch fails at dataplane.Load, fails at applyConfig (e.g.
// SetPolicyInterface), or is rolled back by OnConfigRollback, the engine
// cleanly reloads the previous backend and restores the previous configuration.
// PREVENTS: leaving dataplane.Get() nil or losing running SPD entries after a
// failed or rolled-back backend switch.
func TestIKEEngineReloadBackendSwitchRollback(t *testing.T) {
	t.Run("failed target Load restores previous backend and SPD", func(t *testing.T) {
		origOverride := ikeDataplaneFn
		ikeDataplaneFn = func() string { return "" }
		t.Cleanup(func() { ikeDataplaneFn = origOverride })

		var mu sync.Mutex
		var instancesA []*selectorSwitchDP
		nameA := "test-ike-rb-load-a-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(nameA, func() (dataplane.Dataplane, error) {
			dp := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
			mu.Lock()
			instancesA = append(instancesA, dp)
			mu.Unlock()
			return dp, nil
		}); err != nil {
			t.Fatalf("register %q: %v", nameA, err)
		}

		var failLoads atomic.Int32
		nameFail := "test-ike-rb-load-fail-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(nameFail, func() (dataplane.Dataplane, error) {
			failLoads.Add(1)
			return nil, errors.New("vpp binary API unavailable")
		}); err != nil {
			t.Fatalf("register %q: %v", nameFail, err)
		}

		h := startIKEEngineHarness(t, selectorPolicySection(nameA, selectorTestPolicyA, selectorTestPrefixA))
		if out := h.verify(t, selectorPolicySection(nameFail, selectorTestPolicyB, selectorTestPrefixB)); out.Status != rpc.StatusOK {
			t.Fatalf("config-verify failed: %+v", out)
		}
		if out := h.apply(t); out.Status != rpc.StatusError {
			t.Fatalf("config-apply with failing target load status = %q, want %q", out.Status, rpc.StatusError)
		}
		if got := failLoads.Load(); got != 1 {
			t.Errorf("failing target load count = %d, want 1", got)
		}

		mu.Lock()
		gotCount := len(instancesA)
		var firstA, restoredA *selectorSwitchDP
		if gotCount >= 2 {
			firstA, restoredA = instancesA[0], instancesA[1]
		}
		mu.Unlock()
		if gotCount != 2 {
			t.Fatalf("previous backend A instance count = %d, want 2 (initial + restored)", gotCount)
		}
		if got := firstA.closeCount.Load(); got != 1 {
			t.Errorf("initial backend A close count = %d, want 1", got)
		}
		gotDP, gotName := dataplane.GetNamed()
		if gotDP != restoredA || gotName != nameA {
			t.Errorf("dataplane.GetNamed() = (%v, %q), want restored (%p, %q)", gotDP, gotName, restoredA, nameA)
		}
		if len(restoredA.installed) == 0 {
			t.Error("restored backend A has 0 installed policies, want pol-a re-applied")
		}
		h.shutdown(t)
	})

	t.Run("failed target apply closes target and restores previous backend", func(t *testing.T) {
		origOverride := ikeDataplaneFn
		origResolve := resolveInterfaceAddrFn
		ikeDataplaneFn = func() string { return "" }
		resolveInterfaceAddrFn = func(string) (string, error) { return "", nil }
		t.Cleanup(func() {
			ikeDataplaneFn = origOverride
			resolveInterfaceAddrFn = origResolve
		})

		var mu sync.Mutex
		var instancesA []*selectorSwitchDP
		nameA := "test-ike-rb-apply-a-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(nameA, func() (dataplane.Dataplane, error) {
			dp := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
			mu.Lock()
			instancesA = append(instancesA, dp)
			mu.Unlock()
			return dp, nil
		}); err != nil {
			t.Fatalf("register %q: %v", nameA, err)
		}

		badApplyDP := &selectorSwitchDP{
			policyIfaceDP: &policyIfaceDP{
				requireIface: true,
				setErr: func(name string) error {
					return opererr.Wrap(
						dataplane.ErrPolicyInterfaceUnresolvable,
						"vpp: cannot resolve interface "+name,
						"missing WAN interface",
						"show interface",
					)
				},
			},
		}
		nameBad := "test-ike-rb-apply-bad-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(nameBad, func() (dataplane.Dataplane, error) {
			return badApplyDP, nil
		}); err != nil {
			t.Fatalf("register %q: %v", nameBad, err)
		}

		h := startIKEEngineHarness(t, selectorPolicySection(nameA, selectorTestPolicyA, selectorTestPrefixA))
		targetSections := []rpc.ConfigSection{{
			Root: configRootVPN,
			Data: `{"vpn":{"ipsec":{"backend":"` + nameBad + `","interface":"wan-missing","unmatched":"bypass","application-override":"allow"}}}`,
		}}
		if out := h.verify(t, targetSections); out.Status != rpc.StatusOK {
			t.Fatalf("config-verify failed: %+v", out)
		}
		if out := h.apply(t); out.Status != rpc.StatusError {
			t.Fatalf("config-apply with failing SetPolicyInterface status = %q, want %q", out.Status, rpc.StatusError)
		}
		if got := badApplyDP.closeCount.Load(); got != 1 {
			t.Errorf("failed target backend close count = %d, want 1", got)
		}

		mu.Lock()
		gotCount := len(instancesA)
		var restoredA *selectorSwitchDP
		if gotCount >= 2 {
			restoredA = instancesA[1]
		}
		mu.Unlock()
		if gotCount != 2 {
			t.Fatalf("previous backend A instance count = %d, want 2 (initial + restored)", gotCount)
		}
		gotDP, gotName := dataplane.GetNamed()
		if gotDP != restoredA || gotName != nameA {
			t.Errorf("dataplane.GetNamed() = (%v, %q), want restored (%p, %q)", gotDP, gotName, restoredA, nameA)
		}
		if len(restoredA.installed) == 0 {
			t.Error("restored backend A has 0 installed policies after apply failure")
		}
		h.shutdown(t)
	})

	t.Run("OnConfigRollback switches back to previous backend and SPD", func(t *testing.T) {
		origOverride := ikeDataplaneFn
		ikeDataplaneFn = func() string { return "" }
		t.Cleanup(func() { ikeDataplaneFn = origOverride })

		var mu sync.Mutex
		var instancesA []*selectorSwitchDP
		nameA := "test-ike-rb-tx-a-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(nameA, func() (dataplane.Dataplane, error) {
			dp := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
			mu.Lock()
			instancesA = append(instancesA, dp)
			mu.Unlock()
			return dp, nil
		}); err != nil {
			t.Fatalf("register %q: %v", nameA, err)
		}

		dpB := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
		nameB := "test-ike-rb-tx-b-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(nameB, func() (dataplane.Dataplane, error) {
			return dpB, nil
		}); err != nil {
			t.Fatalf("register %q: %v", nameB, err)
		}

		h := startIKEEngineHarness(t, selectorPolicySection(nameA, selectorTestPolicyA, selectorTestPrefixA))
		if out := h.verify(t, selectorPolicySection(nameB, selectorTestPolicyB, selectorTestPrefixB)); out.Status != rpc.StatusOK {
			t.Fatalf("config-verify failed: %+v", out)
		}
		if out := h.apply(t); out.Status != rpc.StatusOK {
			t.Fatalf("config-apply failed: %+v", out)
		}
		if _, gotName := dataplane.GetNamed(); gotName != nameB {
			t.Fatalf("active backend after apply = %q, want %q", gotName, nameB)
		}

		// Another participant in the transaction failed, so coordinator rolls ike back.
		h.rollback(t, "tx-backend-switch-1")
		if got := dpB.closeCount.Load(); got != 1 {
			t.Errorf("rolled-back backend B close count = %d, want 1", got)
		}
		if len(dpB.removed) == 0 {
			t.Error("rolled-back backend B had 0 removed policies, want pol-b released")
		}

		mu.Lock()
		gotCount := len(instancesA)
		var restoredA *selectorSwitchDP
		if gotCount >= 2 {
			restoredA = instancesA[1]
		}
		mu.Unlock()
		if gotCount != 2 {
			t.Fatalf("previous backend A instance count = %d, want 2 (initial + restored)", gotCount)
		}
		gotDP, gotName := dataplane.GetNamed()
		if gotDP != restoredA || gotName != nameA {
			t.Errorf("dataplane.GetNamed() = (%v, %q), want restored (%p, %q)", gotDP, gotName, restoredA, nameA)
		}
		if len(restoredA.installed) == 0 {
			t.Error("restored backend A has 0 installed policies after OnConfigRollback")
		}
		h.shutdown(t)
	})
}

// VALIDATES: spec-ipsec-dataplane-selector AC-2 (code-1 regression) -- deleting
// `vpn ipsec` via live reload (ipsec.EmptyConfig, Backend == "") while running
// on a non-kernel backend keeps the active backend loaded in place instead of
// closing it or switching to "kernel", stops all peers, removes installed SPD
// policies, and calls SetPolicyInterface("") to release the WAN SPD binding.
// PREVENTS: reload deletion of `vpn ipsec` on a VPP deployment attempting to
// load Linux XFRM ("kernel") and failing/rolling back or writing unwanted XFRM
// policies.
func TestIKEEngineReloadDeleteIPsecKeepsActiveBackend(t *testing.T) {
	var listener net.ListenConfig
	probe, err := listener.ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve UDP port: %v", err)
	}
	bound, ok := probe.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("UDP probe local addr = %T, want *net.UDPAddr", probe.LocalAddr())
	}
	port := bound.Port
	if err := probe.Close(); err != nil {
		t.Fatalf("release UDP port: %v", err)
	}

	origOverride := ikeDataplaneFn
	origResolve := resolveInterfaceAddrFn
	origPort := ikeTestPortFn
	ikeDataplaneFn = func() string { return "" }
	resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
	ikeTestPortFn = func() string { return strconv.Itoa(port) }
	t.Cleanup(func() {
		ikeDataplaneFn = origOverride
		resolveInterfaceAddrFn = origResolve
		ikeTestPortFn = origPort
	})

	var loadsVPP atomic.Int32
	dpVPP := &selectorSwitchDP{
		policyIfaceDP: &policyIfaceDP{requireIface: true},
	}
	nameVPP := "test-ike-delete-vpp-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	if err := dataplane.Register(nameVPP, func() (dataplane.Dataplane, error) {
		loadsVPP.Add(1)
		return dpVPP, nil
	}); err != nil {
		t.Fatalf("register %q: %v", nameVPP, err)
	}

	const wanIface = "wan0"
	initialSections := []rpc.ConfigSection{{
		Root: configRootVPN,
		Data: `{"vpn":{"ipsec":{` +
			`"backend":"` + nameVPP + `",` +
			`"interface":"` + wanIface + `",` +
			`"unmatched":"bypass",` +
			`"application-override":"allow",` +
			`"policy":{"` + selectorTestPolicyA + `":{"action":"bypass","order":100,"direction":"out",` +
			`"local":{"prefix":"` + selectorTestPrefixA + `"},"remote":{"prefix":"198.51.100.0/24"}}},` +
			`"ike-group":{"ike1":{"proposal":{"1":{"encryption":"aes256gcm","hash":"sha256","dh-group":"14"}}}},` +
			`"esp-group":{"esp1":{"proposal":{"1":{"encryption":"aes256gcm"}}}},` +
			`"site-to-site":{"peer":{"p1":{` +
			`"ike-group":"ike1","esp-group":"esp1","connection-type":"respond",` +
			`"local-address":"127.0.0.1","remote-address":"203.0.113.2","icmp-error-check":"false",` +
			`"authentication":{"mode":"pre-shared-secret","pre-shared-secret":"test-delete-secret"}` +
			`}}}` +
			`}}}`,
	}}

	h := startIKEEngineHarness(t, initialSections)
	if got := loadsVPP.Load(); got != 1 {
		t.Fatalf("initial backend load count = %d, want 1", got)
	}
	if dpVPP.installedCount() == 0 {
		t.Fatal("initial backend has 0 installed policies, want pol-a installed")
	}
	if got := dpVPP.boundInterface(); got != wanIface {
		t.Fatalf("initial bound policy interface = %q, want %q", got, wanIface)
	}
	if peers := ActivePeers(); len(peers) != 1 || peers["p1"] == nil {
		t.Fatalf("initial ActivePeers() = %v, want peer p1 running", peers)
	}

	// Deleting `vpn ipsec` delivers an empty `vpn` root (`{}` -> ipsec.EmptyConfig).
	emptyVPNSection := []rpc.ConfigSection{{Root: configRootVPN, Data: `{}`}}
	if out := h.verify(t, emptyVPNSection); out.Status != rpc.StatusOK {
		t.Fatalf("config-verify deleting vpn ipsec failed: %+v", out)
	}
	if out := h.apply(t); out.Status != rpc.StatusOK {
		t.Fatalf("config-apply deleting vpn ipsec failed: %+v", out)
	}
	// Another plugin can still refuse the commit, so the interface keeps its rules until then.
	if got := dpVPP.boundInterface(); got != wanIface {
		t.Errorf("bound policy interface before the commit is complete = %q, want %q", got, wanIface)
	}
	if got := dpVPP.removedCount(); got != 0 {
		t.Errorf("%d policies removed before the commit is complete, want none", got)
	}
	if peers := ActivePeers(); len(peers) != 0 {
		t.Errorf("ActivePeers() before the commit is complete = %v, want empty", peers)
	}
	h.committed(t, "tx-delete-ipsec")

	if got := dpVPP.closeCount.Load(); got != 0 {
		t.Errorf("active backend close count after deleting vpn ipsec = %d, want 0", got)
	}
	if got := loadsVPP.Load(); got != 1 {
		t.Errorf("active backend load count after deleting vpn ipsec = %d, want 1", got)
	}
	gotDP, gotName := dataplane.GetNamed()
	if gotDP != dpVPP || gotName != nameVPP {
		t.Errorf("dataplane.GetNamed() = (%v, %q), want (%p, %q) (must not switch to kernel)", gotDP, gotName, dpVPP, nameVPP)
	}
	if peers := ActivePeers(); len(peers) != 0 {
		t.Errorf("ActivePeers() after deleting vpn ipsec = %v, want empty", peers)
	}
	if dpVPP.removedCount() == 0 {
		t.Error("active backend removed 0 SPD policies after deleting vpn ipsec, want pol-a removed")
	}
	if got := dpVPP.boundInterface(); got != "" {
		t.Errorf("bound policy interface after deleting vpn ipsec = %q, want empty", got)
	}
	calls := dpVPP.boundInterfaceCalls()
	if len(calls) < 2 || calls[0] != wanIface || calls[len(calls)-1] != "" {
		t.Errorf("SetPolicyInterface calls = %q, want initial %q and final \"\"", calls, wanIface)
	}

	h.shutdown(t)
	if got := dpVPP.closeCount.Load(); got != 1 {
		t.Errorf("active backend close count after shutdown = %d, want 1", got)
	}
}
