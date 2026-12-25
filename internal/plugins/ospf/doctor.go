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
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/config"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/configtext"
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
	// doctorSeverityWarning is the RPC doctor finding severity string for warnings.
	doctorSeverityWarning = "warning"
)

// authWaitDiagnostics reports each interface of cfg that sends packets and waits at now for
// the send-lifetime of a key to start.
func authWaitDiagnostics(cfg ospfConfig, now time.Time) []diagnostic.Diagnostic {
	return authWaitDiagnosticsWithPath(cfg, Namespace, now)
}

func authWaitDiagnosticsWithPath(cfg ospfConfig, rootPath string, now time.Time) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	src := newAuthSourcesWithPath(&cfg, rootPath)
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
			Fix: "delete " + keyPathFor(rootPath, kc, keys[first].keyID) + " " + leafSendLifetime + " start",
		})
	}
	return diags
}

// authDiagnosticsWithPath reports each interface of cfg that exchanges packets,
// has authentication configured and has no key to use, with the same judgment
// the key store and the commit make. It reports the key chains that do not work
// as written too.
func authDiagnosticsWithPath(cfg ospfConfig, rootPath string) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	src := newAuthSourcesWithPath(&cfg, rootPath)
	for _, ic := range cfg.activeInterfaces() {
		if _, refusal := src.resolve(&ic); refusal != nil {
			diags = append(diags, authDiagnostic(codeOSPFAuthNoUsableKey, diagnostic.SeverityError, refusal))
		}
	}
	return append(diags, keyChainDiagnosticsWithPath(&cfg, rootPath, time.Now())...)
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
	return chainFaultWarningsWithPath(cfg, Namespace)
}

func chainFaultWarningsWithPath(cfg *ospfConfig, rootPath string) []*opererr.Error {
	var warnings []*opererr.Error
	used := newAuthSourcesWithPath(cfg, rootPath).usedChains(cfg)
	for i := range cfg.KeyChains {
		kc := &cfg.KeyChains[i]
		fault := chainFaultWithPath(rootPath, kc, true)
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
	return keyChainDiagnosticsWithPath(cfg, Namespace, now)
}

func keyChainDiagnosticsWithPath(cfg *ospfConfig, rootPath string, now time.Time) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	for _, fault := range chainFaultWarningsWithPath(cfg, rootPath) {
		diags = append(diags, authDiagnostic(codeOSPFAuthKeyChain, diagnostic.SeverityWarning, fault))
	}
	src := newAuthSourcesWithPath(cfg, rootPath)
	used := src.usedChains(cfg)
	for i := range cfg.KeyChains {
		kc := &cfg.KeyChains[i]
		for j := range kc.Keys {
			if warning := md5SecretWarningWithPath(rootPath, kc, &kc.Keys[j]); warning != nil {
				diags = append(diags, authDiagnostic(codeOSPFAuthKeyChain, diagnostic.SeverityWarning, warning))
			}
		}
		if !used[kc.Name] {
			continue
		}
		if warning := passwordBesideDigestWarningWithPath(rootPath, kc, now); warning != nil {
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
	return passwordBesideDigestWarningWithPath(Namespace, kc, now)
}

func passwordBesideDigestWarningWithPath(rootPath string, kc *keyChainConfig, now time.Time) *opererr.Error {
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
		"delete "+keyPathFor(rootPath, kc, longest.keyID))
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
	authPath := interfaceAuthPathFor(s.rootPath, ic)
	fix := "delete " + authPath + " key-chain"
	reads := *ic
	reads.Authentication.Mode = s.modeForChain(own)
	if _, refusal := s.resolve(&reads); refusal == nil {
		fix = "set " + authPath + " mode " + reads.Authentication.Mode
	}
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str("OSPF interface ").Quoted(ic.Name).Str(" names the key chain ").Quoted(own).
			Str(" and signs with the key chain ").Quoted(area).Str(" of its area").String(),
		"The mode of the interface is inherit, which reads the key chain of the area and not the one of the interface",
		fix)
}

// checkOSPFGracefulRestartNVS is the registered doctor check for the Graceful Restart NVS
// runtime dependency (spec-ospf-ext-9). It inspects both top-level `ospf` and every named
// network instance's `network { instance <name> { ospf { ... } } }`, firing only when the
// restarter is enabled and the daemon-owned restart-fact storage is unavailable or unreadable.
func checkOSPFGracefulRestartNVS(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	var diags []diagnostic.Diagnostic
	if ospfTree := tree.GetContainer(Namespace); ospfTree != nil {
		if data, err := json.Marshal(map[string]any{Namespace: ospfTree.ToMap()}); err == nil {
			if cfg, err := parseOSPFConfig([]configSection{{Root: Namespace, Data: string(data)}}, systemRouterIDSource{}); err == nil {
				diags = append(diags, checkGRNVSForBlock(ctx.Store, cfg, "")...)
			}
		}
	}
	for _, block := range instanceOSPFBlocks(tree.ToPluginMap()) {
		cfg, err := parseOSPFBlock(block.fields, instanceRouterIDSource{instance: block.instance})
		if err != nil {
			continue
		}
		diags = append(diags, checkGRNVSForBlock(ctx.Store, cfg, block.instance)...)
	}
	return diags
}

func checkGRNVSForBlock(store stateReader, cfg ospfConfig, instance string) []diagnostic.Diagnostic {
	if !grRestarterConfigured(&cfg) {
		return nil
	}
	if store == nil {
		return grNVSDiagnosticsForInstance(cfg, instance, false)
	}
	if err := checkGRStateForInstance(store, instance); err != nil {
		diags := grNVSDiagnosticsForInstance(cfg, instance, false)
		for i := range diags {
			diags[i].Message += ": " + err.Error()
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
	return decodeGRStateKeys(store, keys)
}

// checkGRStateForInstance validates every persisted restart-fact blob belonging
// to instance ("" or "default" checks default keys `v4-*`/`v6-*`; a named
// instance checks `<name>-v4-*`/`<name>-v6-*` without matching sibling names).
func checkGRStateForInstance(store stateReader, instance string) error {
	prefix := grRestartFactKeyPrefix
	if isNamedInstanceName(instance) {
		prefix = grRestartFactKeyPrefix + instance + "-"
	}
	keys, err := store.ListKeys(prefix)
	if err != nil {
		return err
	}
	var matching []string
	for _, key := range keys {
		suffix, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		if strings.HasPrefix(suffix, "v4") || strings.HasPrefix(suffix, "v6") {
			matching = append(matching, key)
		}
	}
	return decodeGRStateKeys(store, matching)
}

func decodeGRStateKeys(store stateReader, keys []string) error {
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
	return grNVSDiagnosticsForInstance(cfg, "", storeReadable)
}

func grNVSDiagnosticsForInstance(cfg ospfConfig, instance string, storeReadable bool) []diagnostic.Diagnostic {
	if storeReadable {
		return nil
	}
	if !grRestarterConfigured(&cfg) {
		return nil
	}
	if isNamedInstanceName(instance) {
		return []diagnostic.Diagnostic{{
			Code:     codeOSPFGracefulRestartNVS,
			Severity: diagnostic.SeverityWarning,
			Message:  "ospf graceful-restart restarter in network instance " + instance + " is enabled but its durable state is unavailable or unreadable; startup and planned restart preparation require acknowledged state",
			Fix:      "ze show network instance " + configtext.QuoteCommandWord(instance) + " ospf graceful-restart",
		}}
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
	return ospfConfigDiagnosticsWithScope(cfg, "", Namespace)
}

func ospfConfigDiagnosticsWithScope(cfg ospfConfig, instance, rootPath string) []diagnostic.Diagnostic {
	if !cfg.present {
		return nil
	}
	if rootPath == "" {
		rootPath = Namespace
	}
	named := isNamedInstanceName(instance)
	var diags []diagnostic.Diagnostic
	if cfg.RouterID == (types.RouterID{}) {
		if named {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeOSPFRouterIDMissing,
				Severity: diagnostic.SeverityWarning,
				Message:  rootPath + " is configured but has no router-id and none can be derived from an interface IPv4 address in network instance " + instance,
				Fix:      "set " + rootPath + " router-id 192.0.2.1",
			})
		} else {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeOSPFRouterIDMissing,
				Severity: diagnostic.SeverityWarning,
				Message:  "ospf is configured but has no router-id and none can be derived from an interface IPv4 address",
				Fix:      "set ospf router-id 192.0.2.1",
			})
		}
	}
	areas := cfg.areaSet()
	for _, ic := range cfg.Interfaces {
		if _, ok := areas[ic.AreaID]; ok {
			continue
		}
		var tb textbuf.Buffer
		if named {
			tb.Str(rootPath).Str(" interface ").Quoted(ic.Name).Str(" is bound to undeclared area ").Str(ic.AreaID.String())
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeOSPFInterfaceAreaUnbound,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Fix:      "set " + rootPath + " areas area " + ic.AreaID.String(),
			})
		} else {
			tb.Str("ospf interface ").Quoted(ic.Name).Str(" is bound to undeclared area ").Str(ic.AreaID.String())
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeOSPFInterfaceAreaUnbound,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Fix:      "set ospf areas area " + ic.AreaID.String(),
			})
		}
	}
	diags = append(diags, authDiagnosticsWithPath(cfg, rootPath)...)
	diags = append(diags, authWaitDiagnosticsWithPath(cfg, rootPath, time.Now())...)
	// Informational: BFD enabled on an interface but the BFD plugin is not loaded in this
	// process (api.GetService nil). OSPF still forms adjacencies on the Hello/Dead timers;
	// only sub-second BFD failure detection is unavailable until the bfd plugin runs.
	if n := bfdEnabledInterfaceCount(cfg); n > 0 && api.GetService() == nil {
		var tb textbuf.Buffer
		if named {
			tb.Str("bfd is enabled on ").Int(int64(n)).Str(" ").Str(rootPath).Str(" interface(s) but the BFD plugin is not loaded; ospf runs on the hello/dead timers")
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeOSPFBFDPluginAbsent,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Fix:      "set bfd enabled true",
			})
		} else {
			tb.Str("bfd is enabled on ").Int(int64(n)).Str(" ospf interface(s) but the BFD plugin is not loaded; ospf runs on the hello/dead timers")
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeOSPFBFDPluginAbsent,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Fix:      "set bfd enabled true",
			})
		}
	}
	return diags
}

// checkOSPFConfigSanity is the registered doctor check (spec-ospf-13 AC-14). It resolves
// top-level `ospf` and every named network instance's `network { instance <name> { ospf } }`
// the same way the engine does (with the matching instance router-id source) so the verdict
// matches runtime, and stays silent when OSPF is not configured or the config has a
// structural error the YANG layer already flagged.
func checkOSPFConfigSanity(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	borrowers, borrowersErr := treeUnnumberedDonors(tree)
	var diags []diagnostic.Diagnostic
	if ospfTree := tree.GetContainer(Namespace); ospfTree != nil {
		if data, err := json.Marshal(map[string]any{Namespace: ospfTree.ToMap()}); err == nil {
			if cfg, err := parseOSPFConfig([]configSection{{Root: Namespace, Data: string(data)}}, systemRouterIDSource{}); err == nil {
				diags = append(diags, ospfConfigDiagnostics(cfg)...)
				if cfg.present && borrowersErr == nil {
					diags = append(diags, unnumberedDonorDiagnostics(cfg, borrowers)...)
				}
			}
		}
	}
	for _, block := range instanceOSPFBlocks(tree.ToPluginMap()) {
		cfg, err := parseOSPFBlock(block.fields, instanceRouterIDSource{instance: block.instance})
		if err != nil {
			continue
		}
		diags = append(diags, ospfConfigDiagnosticsWithScope(cfg, block.instance, block.path)...)
		if cfg.present && borrowersErr == nil {
			diags = append(diags, unnumberedDonorDiagnosticsWithPath(cfg, block.path, borrowers)...)
		}
	}
	return diags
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
