// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- OSPF config-sanity doctor checks.
// Related: config.go -- parseOSPFConfig the check reuses to resolve router-id + areas.
// Related: transport -- the SEPARATE raw-socket check (ospf-3 owns doctor-ospf-raw-socket).
// RFC: standards/rfc/short/rfc5880.md, standards/rfc/short/rfc5881.md -- BFD (the bfd-plugin-absent informational check).
//
// This file owns ONLY the two OSPF config-sanity doctor codes (spec-ospf-13 AC-14):
// a configured OSPF block with no derivable router-id, and an enabled interface bound to
// an area not declared under `areas`. The CAP_NET_RAW raw-socket check + its
// doctor-ospf-raw-socket code are owned by ospf-3; this file MUST NOT re-register them.

package ospf

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/config"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// codeOSPFRouterIDMissing fires when `ospf {}` is configured but no router-id is set
	// and none can be derived from an interface IPv4 address, or the interfaces cannot be
	// listed (the engine cannot originate LSAs without a router-id).
	codeOSPFRouterIDMissing = "doctor-ospf-router-id-missing"
	// codeOSPFInterfaceAreaUnbound fires when an OSPF interface references an area that is
	// not declared under `areas` (the interface forms no adjacency).
	codeOSPFInterfaceAreaUnbound = "doctor-ospf-interface-area-unbound"
	// codeOSPFBFDPluginAbsent fires (informational) when BFD is enabled on an OSPF interface
	// but the BFD plugin is not loaded in this process (api.GetService is nil): OSPF then runs
	// on the Hello/Dead timers alone. RFC 5880 / RFC 5881.
	codeOSPFBFDPluginAbsent = "doctor-ospf-bfd-plugin-absent"
	// codeOSPFGracefulRestartNVS reports an enabled restarter whose durable
	// restart state is unavailable, unreadable or corrupt (RFC 3623 sec 2.1).
	codeOSPFGracefulRestartNVS = "doctor-ospf-graceful-restart-nvs"
	// codeOSPFUnnumberedDonorAbsent fires when an unnumbered OSPFv2 interface
	// borrows its address from an interface OSPF does not run on: the borrowed
	// address is then advertised by no router (RFC 2328 Section 8.1).
	codeOSPFUnnumberedDonorAbsent = "doctor-ospf-unnumbered-donor-absent"
	// codeOSPFAuthNoUsableKey fires when an interface has authentication configured and no
	// key can provide it. OSPF does not run there (authStore.holdsInterface).
	codeOSPFAuthNoUsableKey = "doctor-ospf-auth-no-usable-key"
	// codeOSPFAuthKeyNotStarted fires while no key of an interface has reached the start of
	// its send-lifetime. OSPF starts there when one does (authStore.holdsInterface).
	codeOSPFAuthKeyNotStarted = "doctor-ospf-auth-key-not-started"
	// codeOSPFAuthPasswordAccepted fires while a chain that signs with a digest still accepts
	// a simple password (resolvedKey.answers).
	codeOSPFAuthPasswordAccepted = "doctor-ospf-auth-password-accepted" //nolint:gosec // G101: a doctor code, not a credential
	// codeOSPFAuthKeyChain fires for a key chain that does not work as it is written and
	// holds no interface down.
	codeOSPFAuthKeyChain = "doctor-ospf-auth-key-chain"
)

// authWaitDiagnostics reports each interface of cfg that sends packets and waits at now for
// the send-lifetime of a key to start.
func authWaitDiagnostics(cfg ospfConfig, now time.Time) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	src := newAuthSources(&cfg)
	for _, ic := range cfg.activeInterfaces() {
		keys, refusal := src.resolve(&ic)
		if refusal != nil {
			continue // authDiagnostics reports it.
		}
		// RFC 7474 Section 4
		next, waits := nextSendStart(keys, now)
		if !waits {
			continue
		}
		first := slices.IndexFunc(keys, func(k resolvedKey) bool { return k.sendStart.Equal(next) })
		kc := src.chains[src.chainName(&ic)]
		var tb textbuf.Buffer
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeOSPFAuthKeyNotStarted,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Str("OSPF interface ").Quoted(ic.Name).Str(" sends nothing before ").Str(next.Format(time.RFC3339)).
				Str(". No key of its key chain may sign before its send-lifetime starts. OSPF starts there by itself at that time. ").
				Str("A router that learns the time through OSPF can wait for ever. Keep one key without a send-lifetime start, ").
				Str("or an NTP server that the router reaches without OSPF").String(),
			Fix: "delete " + keyPath(kc, keys[first].keyID) + " " + leafSendLifetime + " start",
		})
	}
	return diags
}

// authDiagnostics reports each interface of cfg that exchanges packets, has authentication
// configured and has no key to use, with the same judgment the key store and the commit
// make. It reports the key chains that do not work as written too.
func authDiagnostics(cfg ospfConfig) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	src := newAuthSources(&cfg)
	for _, ic := range cfg.activeInterfaces() {
		if _, refusal := src.resolve(&ic); refusal != nil {
			diags = append(diags, authDiagnostic(codeOSPFAuthNoUsableKey, diagnostic.SeverityError, refusal))
		}
	}
	return append(diags, keyChainDiagnostics(&cfg, time.Now())...)
}

// authDiagnostic is the finding that says what text says.
func authDiagnostic(code string, severity diagnostic.Severity, text *opererr.Error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     code,
		Severity: severity,
		Message:  tb.Str(text.Problem()).Str(". ").Str(text.Why()).String(),
		Fix:      text.Fix(),
	}
}

// chainFaultWarnings answers the first fault of each key chain that a commit refuses, or
// would refuse if an interface used the chain. A used chain with no usable key is left out,
// because its interfaces are reported (authDiagnostics).
func chainFaultWarnings(cfg *ospfConfig) []*opererr.Error {
	var warnings []*opererr.Error
	used := newAuthSources(cfg).usedChains(cfg)
	for i := range cfg.KeyChains {
		kc := &cfg.KeyChains[i]
		fault := chainFault(kc, true)
		if fault == nil {
			continue
		}
		if keys, _ := resolveChainKeys(kc); used[kc.Name] && len(keys) == 0 {
			continue
		}
		warnings = append(warnings, fault)
	}
	return warnings
}

// keyChainDiagnostics reports what is wrong at now in the key chains of cfg and holds no
// interface down.
func keyChainDiagnostics(cfg *ospfConfig, now time.Time) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	for _, fault := range chainFaultWarnings(cfg) {
		diags = append(diags, authDiagnostic(codeOSPFAuthKeyChain, diagnostic.SeverityWarning, fault))
	}
	src := newAuthSources(cfg)
	used := src.usedChains(cfg)
	for i := range cfg.KeyChains {
		kc := &cfg.KeyChains[i]
		for j := range kc.Keys {
			if warning := md5SecretWarning(kc, &kc.Keys[j]); warning != nil {
				diags = append(diags, authDiagnostic(codeOSPFAuthKeyChain, diagnostic.SeverityWarning, warning))
			}
		}
		if !used[kc.Name] {
			continue
		}
		if warning := passwordBesideDigestWarning(kc, now); warning != nil {
			diags = append(diags, authDiagnostic(codeOSPFAuthPasswordAccepted, diagnostic.SeverityWarning, warning))
		}
	}
	for _, ic := range cfg.activeInterfaces() {
		if warning := src.unreadChainWarning(&ic); warning != nil {
			diags = append(diags, authDiagnostic(codeOSPFAuthKeyChain, diagnostic.SeverityWarning, warning))
		}
	}
	return diags
}

// passwordBesideDigestWarning answers the warning about a simple password that kc accepts at
// now although a digest key signs, or nil. It names the password that is accepted longest.
func passwordBesideDigestWarning(kc *keyChainConfig, now time.Time) *opererr.Error {
	keys, _ := resolveChainKeys(kc)
	if !digestSigns(keys, now) {
		return nil
	}
	var longest *resolvedKey
	for i := range keys {
		k := &keys[i]
		if !k.answers(packet.AuTypeSimple, true) {
			continue
		}
		if !k.acceptsAt(now) {
			continue
		}
		if longest == nil || k.acceptStop.After(longest.acceptStop) {
			longest = k
		}
	}
	// refuse-by-default: guards keyChainDiagnostics -- no simple password is accepted at now, so there is nothing to warn of
	if longest == nil {
		return nil
	}
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str("OSPF key chain ").Quoted(kc.Name).Str(" signs with a digest and accepts the simple password of key ").
			Uint32(longest.keyID).Str(" until ").Str(longest.acceptStop.Format(time.RFC3339)).String(),
		"The password went over the link in clear. Until that time, a person who captured it can send OSPF packets that Ze accepts and inject routes. Delete the key when every neighbor signs with the digest",
		"delete "+keyPath(kc, longest.keyID))
}

// unreadChainWarning answers the warning about an interface in mode inherit that names a key
// chain of its own while its area names another one, or nil. The interface signs with the
// chain of the area.
func (s authSources) unreadChainWarning(ic *interfaceConfig) *opererr.Error {
	if ic.Authentication.Mode != authModeInherit {
		return nil
	}
	own, area := ic.Authentication.KeyChain, s.areas[ic.AreaID]
	if own == "" {
		return nil
	}
	if area == "" {
		return nil // refuseNoChain refuses it.
	}
	if own == area {
		return nil
	}
	// The mode that reads the own chain is the fix, unless a commit would refuse it.
	fix := "delete " + interfaceAuthPath(ic) + " key-chain"
	reads := *ic
	reads.Authentication.Mode = s.modeForChain(own)
	if _, refusal := s.resolve(&reads); refusal == nil {
		fix = "set " + interfaceAuthPath(ic) + " mode " + reads.Authentication.Mode
	}
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str("OSPF interface ").Quoted(ic.Name).Str(" names the key chain ").Quoted(own).
			Str(" and signs with the key chain ").Quoted(area).Str(" of its area").String(),
		"The mode of the interface is inherit, which reads the key chain of the area and not the one of the interface",
		fix)
}

// checkOSPFGracefulRestartNVS is the registered doctor check for the Graceful Restart NVS
// runtime dependency (spec-ospf-ext-9). It fires only when the restarter is enabled and the
// daemon-owned restart-fact storage is unavailable or unreadable.
func checkOSPFGracefulRestartNVS(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	ospfTree := tree.GetContainer(Namespace)
	if ospfTree == nil {
		return nil
	}
	data, err := json.Marshal(map[string]any{Namespace: ospfTree.ToMap()})
	if err != nil {
		return nil
	}
	cfg, err := parseOSPFConfig([]configSection{{Root: Namespace, Data: string(data)}}, systemRouterIDSource{})
	if err != nil {
		return nil
	}
	if !grRestarterConfigured(&cfg) {
		return nil
	}
	if ctx.Store == nil {
		return grNVSDiagnostics(cfg, false)
	}
	if err := checkGRState(ctx.Store); err != nil {
		diags := grNVSDiagnostics(cfg, false)
		for i := range diags {
			diags[i].Message = fmt.Sprintf("%s: %v", diags[i].Message, err)
		}
		return diags
	}
	return nil
}

// stateReader permits doctor to inspect the supplied read-only store offline,
// or the daemon's RPC-backed key reader at runtime. It never opens a store.
type stateReader interface {
	ReadKey(string) ([]byte, error)
	ListKeys(string) ([]string, error)
}

func checkGRState(store stateReader) error {
	keys, err := store.ListKeys(grRestartFactKeyPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		data, err := store.ReadKey(key)
		if err != nil {
			return err
		}
		var fact restartFact
		if err := json.Unmarshal(data, &fact); err != nil {
			return fmt.Errorf("decode %s: %w", key, err)
		}
	}
	return nil
}

// grNVSDiagnostics warns when a configured restarter cannot read durable state.
func grNVSDiagnostics(cfg ospfConfig, storeReadable bool) []diagnostic.Diagnostic {
	if storeReadable {
		return nil
	}
	if !grRestarterConfigured(&cfg) {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeOSPFGracefulRestartNVS,
		Severity: diagnostic.SeverityWarning,
		Message:  "ospf graceful-restart restarter is enabled but its durable state is unavailable or unreadable; startup and planned restart preparation require acknowledged state",
	}}
}

func grRestarterConfigured(cfg *ospfConfig) bool {
	if cfg.GracefulRestart.restarterEnabled() {
		return true
	}
	if cfg.V6 != nil {
		if grRestarterConfigured(cfg.V6) {
			return true
		}
	}
	for i := range cfg.V6Extra {
		if grRestarterConfigured(&cfg.V6Extra[i].cfg) {
			return true
		}
	}
	return false
}

// bfdEnabledInterfaceCount returns how many interfaces (across both address families) opt
// into BFD, used by the informational BFD-plugin-absent doctor check.
func bfdEnabledInterfaceCount(cfg ospfConfig) int {
	count := 0
	for _, ic := range cfg.Interfaces {
		if ic.BFD.Enabled {
			count++
		}
	}
	if cfg.V6 != nil {
		count += bfdEnabledInterfaceCount(*cfg.V6)
	}
	return count
}

// ospfConfigDiagnostics returns the config-sanity diagnostics for a resolved OSPF config
// (router-id resolvable, every interface bound to a declared area). It is a no-op when
// OSPF is not present.
func ospfConfigDiagnostics(cfg ospfConfig) []diagnostic.Diagnostic {
	if !cfg.present {
		return nil
	}
	var diags []diagnostic.Diagnostic
	if cfg.RouterID == (types.RouterID{}) {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeOSPFRouterIDMissing,
			Severity: diagnostic.SeverityWarning,
			Message:  "ospf is configured but has no router-id and none can be derived from an interface IPv4 address",
		})
	}
	areas := cfg.areaSet()
	for _, ic := range cfg.Interfaces {
		if _, ok := areas[ic.AreaID]; ok {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("ospf interface ").Quoted(ic.Name).Str(" is bound to undeclared area ").Str(ic.AreaID.String())
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeOSPFInterfaceAreaUnbound,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
		})
	}
	diags = append(diags, authDiagnostics(cfg)...)
	diags = append(diags, authWaitDiagnostics(cfg, time.Now())...)
	// Informational: BFD enabled on an interface but the BFD plugin is not loaded in this
	// process (api.GetService nil). OSPF still forms adjacencies on the Hello/Dead timers;
	// only sub-second BFD failure detection is unavailable until the bfd plugin runs.
	if n := bfdEnabledInterfaceCount(cfg); n > 0 && api.GetService() == nil {
		var tb textbuf.Buffer
		tb.Str("bfd is enabled on ").Int(int64(n)).Str(" ospf interface(s) but the BFD plugin is not loaded; ospf runs on the hello/dead timers")
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeOSPFBFDPluginAbsent,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
		})
	}
	return diags
}

// checkOSPFConfigSanity is the registered doctor check (spec-ospf-13 AC-14). It resolves
// the OSPF config the same way the engine does (parseOSPFConfig with the live interface
// router-id source) so the verdict matches runtime, and stays silent when OSPF is not
// configured or the config has a structural error the YANG layer already flagged.
func checkOSPFConfigSanity(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	ospfTree := tree.GetContainer(Namespace)
	if ospfTree == nil {
		return nil
	}
	data, err := json.Marshal(map[string]any{Namespace: ospfTree.ToMap()})
	// refuse-by-default: guards config.VerifyPluginConfig -- it marshals the same section, and reports one it cannot read as config-plugin-verify
	if err != nil {
		return nil
	}
	cfg, err := parseOSPFConfig([]configSection{{Root: Namespace, Data: string(data)}}, systemRouterIDSource{})
	// refuse-by-default: guards verifyOSPFConfigSections -- it parses the same section, and its refusal is reported as config-plugin-verify
	if err != nil {
		return nil
	}
	diags := ospfConfigDiagnostics(cfg)
	if !cfg.present {
		return diags
	}
	borrowers, err := treeUnnumberedDonors(tree)
	if err != nil {
		return diags // the interface section's own verify reports its error.
	}
	return append(diags, unnumberedDonorDiagnostics(cfg, borrowers)...)
}

// treeUnnumberedDonors reads the unnumbered borrowers of the interface section
// in tree. No interface section means no borrower.
func treeUnnumberedDonors(tree *config.Tree) (map[string]ifcomp.UnnumberedDonor, error) {
	ifaceTree := tree.GetContainer(ifcomp.ConfigRoot)
	if ifaceTree == nil {
		return map[string]ifcomp.UnnumberedDonor{}, nil
	}
	data, err := json.Marshal(map[string]any{ifcomp.ConfigRoot: ifaceTree.ToMap()})
	if err != nil {
		return nil, err
	}
	return ifcomp.UnnumberedDonorsOf([]sdk.ConfigSection{{Root: ifcomp.ConfigRoot, Data: string(data)}})
}
