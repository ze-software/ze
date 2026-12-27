// Design: docs/architecture/config/syntax.md -- semantic validation for offline checks
// Related: doctor.go -- the doctor check that runs this validator

package config

import (
	"errors"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ValidateSemantics runs side-effect-free semantic validators on a parsed tree.
// It surfaces MCP, gNMI, plugin, and hub configuration errors as diagnostics
// without starting plugins or applying config. BGP validation is excluded
// because it lives in a separate package that would create a circular import.
func ValidateSemantics(tree *Tree) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic

	// Every MCP listener needs authentication, and a non-loopback one TLS too, or
	// the daemon does not open it (MCPExposure, the one rule the boot guard
	// applies). Each exposure is reported with its reason and fix, as gNMI's are
	// below. Inside a daemon the check knows its --mcp-token.
	target := mcpProcessTarget()
	diags = append(diags, ValidateMCP(tree, target)...)

	// A REST or gRPC listener needs a credential too. Inside a daemon the check
	// knows whether the store holds a user; outside one it warns.
	diags = append(diags, ValidateAPICredential(tree, target)...)

	// gNMI mode/companion-secret and non-loopback exposure validation
	// (GNMIListenConfig.Refusals). Reports each refusal once under
	// config-gnmi-invalid. Looking-glass auth-mode and endpoint exposure are
	// owned by the parsed-config lg-listener-protocol check so doctor reports
	// each address once without a duplicate post-config copy.
	if gnmiCfg, ok := ExtractGNMIConfig(tree); ok {
		for _, refusal := range gnmiCfg.Refusals() {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     diagnostic.CodeConfigGNMIInvalid,
				Severity: diagnostic.SeverityError,
				Message:  refusal.Problem(),
				Help:     refusal.Why(),
				Fix:      refusal.Fix(),
			})
		}
	}

	// A failure relayed from the bgp section's plugin extractor is skipped: it
	// is the bgp tree failing to resolve (ResolveBGPTree), which the bgp peer
	// doctor check reports from the same resolver. That check is registered by
	// the package that registers the bgp extractor, so whenever this copy can
	// exist the other one is reported, and listing both told the operator about
	// one fault twice.
	for _, err := range VerifyPluginConfig(tree) {
		if extractErr, isExtraction := errors.AsType[*PluginExtractionError](err); isExtraction && extractErr.Section == string(ConfigTypeBGP) {
			continue
		}
		code := diagnostic.CodeConfigPluginVerify
		isHost := diagnostic.IsHostVerdict(err)
		if isHost {
			code = diagnostic.CodeConfigHostBackend
		}
		diag := diagnostic.Diagnostic{
			Code:     code,
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
			Fix:      "ze config validate",
		}
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			if isHost {
				diag.Message = opErr.Problem()
			}
			diag.Help = opErr.Why()
			if fix := opErr.Fix(); fix != "" {
				diag.Fix = fix
			}
		}
		diags = append(diags, diag)
	}

	if tree.GetContainer("bus") != nil {
		if _, err := ExtractHubConfig(tree); err != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     diagnostic.CodeConfigHubInvalid,
				Severity: diagnostic.SeverityError,
				Message:  err.Error(),
			})
		}
	}

	return diags
}
