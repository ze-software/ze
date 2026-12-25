// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- IS-IS config-sanity doctor checks.
// Related: config.go -- applyTree/Config and validateInterfaceLevels.
// Related: transport/doctor.go -- the SEPARATE raw-socket check (isis-3 owns it)
//
// This file owns ONLY the IS-IS config-sanity doctor CHECK FUNCTION (spec-isis-13):
// doctor-isis-net-missing (the `isis` block is present but carries no `net`),
// doctor-isis-system-id-mismatch (an explicit `system-id` does not match the
// System ID derivable from the first NET), doctor-isis-interface-level-mismatch
// (an enabled interface has no level in common with the instance), and
// doctor-isis-key-chain-no-usable-key (a key chain in use holds no key valid now, or
// a key chain holds a fault that a commit and the start refuse).
// The CAP_NET_RAW / raw-socket check
// and its doctor-isis-raw-socket code are OWNED by isis-3 (transport/doctor.go)
// and only surfaced by `ze doctor`; this file MUST NOT re-register them
// (ai/rules/repo-maintenance.md, one code one owner). The check gates on the `isis`
// container being present so a BGP-only node sees no spurious IS-IS warning. The
// init() that registers this check lives in register.go (registerISISDoctor).

package isis

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// codeNETMissing fires when `isis {}` is configured with no `net` leaf. IS-IS
	// cannot derive a System ID or originate LSPs without a NET (config.go AC-3).
	codeNETMissing = "doctor-isis-net-missing"
	// codeSystemIDMismatch fires when an explicit `system-id` disagrees with the
	// System ID embedded in the first NET (config.go AC-4/AC-9).
	codeSystemIDMismatch = "doctor-isis-system-id-mismatch"
	// codeInterfaceLevelMismatch fires when an enabled interface's requested
	// levels have no intersection with the instance's enabled levels.
	codeInterfaceLevelMismatch = "doctor-isis-interface-level-mismatch"
)

// checkISISConfigSanity checks the NET, explicit System ID, interface levels
// and key chains across both top-level `isis` and every named network
// instance's `network { instance <name> { isis { ... } } }` block before the
// engine starts. It is a no-op when IS-IS is not configured anywhere, so a
// node that does not run IS-IS gets no warning (R-4). It reads each block
// through the same applyTreeWithPrefix path the engine uses so the doctor
// verdict matches what the engine would resolve.
func checkISISConfigSanity(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	now := time.Now()
	var diags []diagnostic.Diagnostic
	if isisTree := tree.GetContainer(configRoot); isisTree != nil {
		diags = append(diags, checkISISBlockSanity(isisTree.ToMap(), "", configRoot, now)...)
	}
	for _, block := range instanceISISBlocks(tree.ToPluginMap()) {
		diags = append(diags, checkISISBlockSanity(block.fields, block.instance, block.path, now)...)
	}
	return diags
}

// checkISISBlockSanity runs config-sanity checks on one IS-IS block (either
// top-level `isis` with empty instance and prefix "isis", or a named network
// instance with prefix "network instance <name> isis"). Default-instance
// messages stay verbatim; named-instance diagnostics carry the instance path
// and exact `set`/`delete network instance <name> isis ...` fix commands.
func checkISISBlockSanity(fields map[string]any, instance, prefix string, now time.Time) []diagnostic.Diagnostic {
	cfg := Config{
		Level:              DefaultLevel,
		LSPLifetime:        DefaultLSPLifetime,
		LSPRefreshInterval: DefaultLSPRefreshInterval,
	}
	// applyTreeWithPrefix parses leaves the same way OnConfigVerify does. A
	// structural error (a malformed NET/system-id) is the per-leaf YANG
	// validator's job to report; here a parse error means we cannot reason about
	// NET/system-id, so we emit no config-sanity diagnostic (the YANG layer
	// already flagged the bad leaf).
	if fields != nil {
		// refuse-by-default: guards checkISISConfigSanity -- a malformed leaf is already reported by the YANG validator, so config-sanity emits no duplicate finding
		if err := applyTreeWithPrefix(&cfg, fields, prefix); err != nil {
			return nil
		}
	}

	var diags []diagnostic.Diagnostic
	if len(cfg.NETs) == 0 {
		msg := "IS-IS is configured but no net is set; add at least one net (e.g. 49.0001.0000.0000.0001.00)"
		var fix string
		if isNamedInstanceName(instance) {
			msg = prefix + ": IS-IS is configured in network instance " + instance +
				" but no net is set; add at least one net (e.g. 49.0001.0000.0000.0001.00)"
			fix = "set " + prefix + " net 49.0001.0000.0000.0001.00"
		}
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeNETMissing,
			Severity: diagnostic.SeverityError,
			Message:  msg,
			Fix:      fix,
		})
	} else if cfg.systemIDFromConfig && cfg.SystemID != cfg.NETs[0].SystemID() {
		msg := "IS-IS system-id does not match the System ID embedded in the first net; remove system-id or align it with the net"
		var fix string
		if isNamedInstanceName(instance) {
			msg = prefix + ": IS-IS system-id in network instance " + instance +
				" does not match the System ID embedded in the first net; remove system-id or align it with the net"
			fix = "delete " + prefix + " system-id"
		}
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeSystemIDMismatch,
			Severity: diagnostic.SeverityError,
			Message:  msg,
			Fix:      fix,
		})
	}
	if err := validateInterfaceLevelsWithPrefix(cfg, prefix); err != nil {
		diags = append(diags, refusalDiagnostic(codeInterfaceLevelMismatch, err))
	}
	return append(diags, checkKeyChainsWithPrefix(cfg, prefix, now)...)
}

// refusalDiagnostic reports a config the commit refuses, with the fix the refusal
// names.
func refusalDiagnostic(code string, err error) diagnostic.Diagnostic {
	var fix string
	if issue, ok := errors.AsType[*opererr.Error](err); ok {
		fix = issue.Fix()
	}
	return diagnostic.Diagnostic{
		Code:     code,
		Severity: diagnostic.SeverityError,
		Message:  err.Error(),
		Fix:      fix,
	}
}

// checkKeyChains reports each key chain a commit and the start refuse, as an error. It
// then warns about each other chain in use: a gap between its send windows that is not
// over at now, no key to sign with at now, and no key to accept. It asks the
// validation and the key store the engine uses, so the verdict is what the engine
// does. These are warnings, because they depend on the clock and IS-IS starts with such
// a chain, although a commit refuses the gap.
func checkKeyChains(cfg Config, now time.Time) []diagnostic.Diagnostic {
	return checkKeyChainsWithPrefix(cfg, configRoot, now)
}

// checkKeyChainsWithPrefix is checkKeyChains with the operator config path
// prefix (`isis` for the default instance, or `network instance <name> isis`
// for a named network instance).
func checkKeyChainsWithPrefix(cfg Config, prefix string, now time.Time) []diagnostic.Diagnostic {
	ks := newKeyStore(cfg.withFormedChains())
	var diags []diagnostic.Diagnostic
	for _, kc := range cfg.KeyChains {
		chain := ks.chains[kc.Name]
		used := ks.inUse(chain)
		if err := validateKeyChainWithPrefix(prefix, kc, used); err != nil {
			diags = append(diags, refusalDiagnostic(codeNoUsableKey, err))
			continue
		}
		if !used {
			continue
		}
		if gap := refuseSendGapWithPrefix(prefix, chain, now); gap != nil {
			finding := refusalDiagnostic(codeNoUsableKey, gap)
			finding.Severity = diagnostic.SeverityWarning
			diags = append(diags, finding)
		} else if ks.signerFor(chain, now).state != signingReady {
			diags = append(diags, noUsableKeyDiagnosticWithPrefix(kc, prefix, sendLifetimeLeaf, noSendKeyReason, "sends"))
		}
		if len(chain.acceptKeys(now)) == 0 {
			diags = append(diags, noUsableKeyDiagnosticWithPrefix(kc, prefix, acceptLifetimeLeaf, noAcceptKeyReason, "accepts"))
		}
	}
	return diags
}

// noUsableKeyDiagnosticWithPrefix builds the finding for one direction of a
// chain under prefix (`isis` or `network instance <name> isis`). The fix
// removes the lifetime of the last key. validateKeyChainWithPrefix MUST have
// accepted kc as a chain in use: kc then holds a key, and Ze can use each key
// while its lifetime allows it.
func noUsableKeyDiagnosticWithPrefix(kc KeyChainConfig, prefix, window, reason, action string) diagnostic.Diagnostic {
	path := keyPathWithPrefix(prefix, kc.Name, kc.Keys[len(kc.Keys)-1].KeyID)
	return diagnostic.Diagnostic{
		Code:     codeNoUsableKey,
		Severity: diagnostic.SeverityWarning,
		Message:  prefix + " key-chains " + kc.Name + ": " + reason + ", so IS-IS " + action + " no PDU that needs this chain and its adjacencies go down. " + noEndLeft,
		Fix:      "delete " + path + " " + window,
	}
}
