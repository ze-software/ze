// Design: docs/architecture/mcp/overview.md -- which credential an MCP listener checks
// Overview: loader_extract.go -- MCPListenConfig, MCPExposure
// Related: lg_transport.go -- ValidationContext, DaemonValidationContext
// Related: validate_semantic.go -- the `ze doctor` route to these answers
//
// A configuration does not hold every MCP credential: ze also takes one from
// --mcp-secret and from ze.mcp.secret. This file answers what a configuration
// check may know of those two, so a commit is judged with the credential the
// running daemon holds, and an offline check says what it cannot see.

package config

import (
	"errors"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// mcpOfflineAuthFix is MCPAuthFix without the flag: an operator who adds
	// --mcp-secret to the start command still gets this refusal from a check that
	// runs outside the daemon.
	mcpOfflineAuthFix = "set environment mcp auth-mode secret and set environment mcp secret <secret>, " +
		"or run this check and ze with ZE_MCP_SECRET=<secret>"
	// mcpOfflineAuthNote is the reason that fix names no flag.
	mcpOfflineAuthNote = "this check cannot see --mcp-secret, " +
		"so the secret has to be in the configuration or in ZE_MCP_SECRET"
)

// daemonMCPSecret is the --mcp-secret this process runs with as a daemon, empty
// when it was started without one. Nil means this process is no daemon.
var daemonMCPSecret atomic.Pointer[string]

// SetDaemonMCPSecret records the MCP secret the daemon was started with on its
// command line, empty for none, and answers the function that restores the
// earlier record. The daemon MUST call it before it builds its first
// DaemonValidationContext, because a context keeps the secret it was built with.
// Safe for concurrent use.
func SetDaemonMCPSecret(secret string) (restore func()) {
	previous := daemonMCPSecret.Swap(&secret)
	return func() { daemonMCPSecret.Store(previous) }
}

// startMCPSecret answers the recorded --mcp-secret, empty when there is none.
func startMCPSecret() string {
	recorded := daemonMCPSecret.Load()
	if recorded == nil {
		return ""
	}
	return *recorded
}

// mcpProcessTarget answers the context of a check that is given none: the daemon
// when this process is one, and no deployment target otherwise.
func mcpProcessTarget() ValidationContext {
	if daemonMCPSecret.Load() == nil {
		return DetachedValidationContext()
	}
	return ValidationContext{target: validationTargetDaemon, mcpSecret: startMCPSecret()}
}

// MCPEffectiveSettings answers cfg as a ze that holds secret from its start runs
// it. secret is --mcp-secret or ze.mcp.secret, and it overrides the configured
// one. An explicit auth-mode always wins, and a blank one with a secret infers
// secret. Boot, reload and every configuration check read this one precedence.
func MCPEffectiveSettings(cfg MCPListenConfig, secret string) MCPListenConfig {
	if secret != "" {
		cfg.Secret = secret
	}
	if cfg.AuthMode == "" {
		if cfg.Secret != "" {
			cfg.AuthMode = mcpAuthSecret
		}
	}
	return cfg
}

// ForTarget answers c as the ze that vctx describes runs it. Its secret comes
// from --mcp-secret when vctx is a daemon started with one, then from
// ze.mcp.secret, then from the configuration. Validate MUST judge this answer
// and not c, or it refuses an auth-mode whose secret the daemon already holds.
func (c MCPListenConfig) ForTarget(vctx ValidationContext) MCPListenConfig {
	secret := vctx.mcpSecret
	if secret == "" {
		secret = env.Get("ze.mcp.secret")
	}
	return MCPEffectiveSettings(c, secret)
}

// SettingsRefusal is Validate for the ze that vctx describes: it judges the
// answer of ForTarget, so a secret the daemon holds counts. A setting that names
// no credential gives the fix for that ze, and outside the daemon the reason says
// what the check cannot see. Nil means the settings are consistent.
func (c MCPListenConfig) SettingsRefusal(vctx ValidationContext) error {
	effective := c.ForTarget(vctx)
	if vctx.IsDaemon() {
		return effective.validate(mcpStartAdvice)
	}
	return effective.validate(mcpCredentialAdvice{note: mcpOfflineAuthNote, fix: mcpOfflineAuthFix})
}

// ValidateMCP answers every reason the ze that vctx describes would not open the
// MCP listeners the configuration enables: its settings (SettingsRefusal), then
// each exposure (ExposureRefusals). Every finding is an error. `ze config
// validate`, `ze doctor` and the editor commit all call it, so the three give one
// answer.
func ValidateMCP(tree *Tree, vctx ValidationContext) []diagnostic.Diagnostic {
	cfg, ok := ExtractMCPConfig(tree)
	// refuse-by-default: guards ValidateSemantics -- a block that is absent or off opens no listener, so no finding is the answer
	if !ok {
		return nil
	}
	var diags []diagnostic.Diagnostic
	if err := cfg.SettingsRefusal(vctx); err != nil {
		if refusal, isRefusal := errors.AsType[*opererr.Error](err); isRefusal {
			diags = append(diags, mcpDiagnostic(refusal))
		} else {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     diagnostic.CodeConfigMCPInvalid,
				Severity: diagnostic.SeverityError,
				Message:  err.Error(),
				Fix:      "edit environment mcp, correct the setting this message names, then commit",
			})
		}
	}
	for _, refusal := range cfg.ExposureRefusals(vctx) {
		diags = append(diags, mcpDiagnostic(refusal))
	}
	return diags
}

// mcpDiagnostic answers refusal as the finding every MCP check reports.
func mcpDiagnostic(refusal *opererr.Error) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     diagnostic.CodeConfigMCPInvalid,
		Severity: diagnostic.SeverityError,
		Message:  refusal.Problem(),
		Help:     refusal.Why(),
		Fix:      refusal.Fix(),
	}
}

// LacksCredential reports whether c names nothing to check a caller against: no
// mode, or a mode without the secret, the identity or the authorization server it
// needs. An unknown mode is a wrong value, which Validate refuses, so it answers
// false here. The caller MUST pass the settings ForTarget or MCPEffectiveSettings
// answers.
func (c MCPListenConfig) LacksCredential() bool {
	switch c.AuthMode {
	case "":
		return true
	case mcpAuthSecret:
		return c.Secret == ""
	case mcpAuthSecretList:
		return len(c.Identities) == 0
	case mcpAuthOAuth:
		return c.OAuth.AuthorizationServer == ""
	default:
		return false
	}
}

// KeepCredentialFix answers the commands that keep the credential mode c runs
// with, for a change that would leave MCP with none. It never prints a secret.
func (c MCPListenConfig) KeepCredentialFix() string {
	switch c.AuthMode {
	case mcpAuthSecretList:
		return "keep an identity: set environment mcp auth-mode secret-list and " +
			"set environment mcp identity <name> secret <secret>"
	case mcpAuthOAuth:
		return "keep the authorization server: set environment mcp auth-mode oauth and " +
			"set environment mcp oauth authorization-server <url> and " +
			"set environment mcp oauth audience <url> and " +
			"set environment mcp oauth source-address auto"
	default:
		return "keep the secret MCP checks now: set environment mcp auth-mode secret and " +
			"set environment mcp secret <secret>"
	}
}

// ExposureRefusals answers every exposure the configuration asks for, one
// operator error per breach, from the rule the daemon opens its listeners by
// (MCPExposure).
//
// It reads the servers the configuration names (clamped to 127.0.0.1 unless
// bind-remote is set) and the credential ForTarget answers. A check outside the
// daemon cannot see --mcp-secret, so its refusal says where the secret has to be.
// A daemon started with `--mcp` or ze.mcp.listen binds those addresses as well,
// and the boot guard judges that resolved listener.
func (c MCPListenConfig) ExposureRefusals(vctx ValidationContext) []*opererr.Error {
	effective := c.ForTarget(vctx)
	addrs := make([]string, 0, len(effective.Servers))
	for _, s := range effective.Servers {
		addrs = append(addrs, s.Listen())
	}
	tlsSet := effective.TLS.Cert != ""
	if tlsSet {
		tlsSet = effective.TLS.Key != ""
	}
	exposure := MCPExposure(addrs, MCPAuthModeAuthenticates(effective.AuthMode), tlsSet)
	if !vctx.IsDaemon() {
		exposure.AuthFix = mcpOfflineAuthFix
		exposure.AuthNote = mcpOfflineAuthNote
	}
	return exposure.Refusals()
}
