// Design: ai/rules/evidence.md -- the exposure guard, re-run on every reload
// Related: mgmt_guard.go -- the boot-time classifier these reloaders re-answer for
// Related: listener_migrate.go -- authReloader, authReporter, reloadListeners
//
// How each management surface's authentication is resolved from a RELOADED
// config tree. The boot guard (mgmt_guard.go) answers the same question once,
// from flags, environment variables, and the config file together. A SIGHUP
// reload can change only the config file, so each reloader here re-answers the
// config half against the boot answer for the other two, captured in
// mgmtAuthInputs.
//
// Keeping the precedence in one place is the point. A second implementation
// that disagreed with boot would make the migrator report changes the daemon
// would never make, or miss ones it would.

package hub

import (
	"context"
	"fmt"
	"reflect"

	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

// mgmtAuthInputs carries boot precedence answers a reload cannot re-derive and
// the candidate credential resolver used to classify the final API mode.
type mgmtAuthInputs struct {
	// webFollowsConfig is true when the config file's `insecure` leaf decided
	// the web authentication switch at boot. It is false when a flag or an
	// environment variable supplied the listen address, because the boot path
	// then never consults the leaf, and a reload must not consult it either.
	webFollowsConfig bool

	// mcpTokenBase is the MCP token after the flag and the environment variable
	// were applied, before the config block filled a blank.
	mcpTokenBase string
	// mcpConfigBase is the MCP settings snapshot used to construct the listener.
	// Its authentication and TLS material remain fixed until restart.
	mcpConfigBase zeconfig.MCPListenConfig
	// mcpEnabledAtBoot is the config block's `enabled` answer at boot. It is
	// compared on reload only when mcpFollowsConfig is true.
	mcpEnabledAtBoot bool
	// mcpFollowsConfig is true when the config block decided whether MCP runs.
	// It is false when a flag or an environment variable (--mcp, ze.mcp.listen,
	// ze.mcp.enabled) supplied the address: the boot path then starts MCP
	// whatever the `enabled` leaf says, so a reload must not read that leaf as
	// a request to start or stop the listener.
	mcpFollowsConfig bool

	// apiTokenEnv is ze.api-server.token. It fills a blank config token, exactly
	// as it does at boot.
	apiTokenEnv string

	// apiCandidateUsers reads the provider only while runReload stages the
	// candidate generation. Its result selects the candidate auth mode.
	apiCandidateUsers func() ([]authz.UserConfig, error)
}

// markMgmtAuth hands the boot guard's classification to the listener migrator,
// both ways. The negative stops a SIGHUP migration moving an unauthenticated
// surface to a non-loopback address. The positive matters just as much: a
// surface the migrator has no record for is one the guard never declared, and
// the reload guard leaves it alone rather than treating silence as
// authenticated.
//
// It runs BEFORE any server handle reaches the migrator, and that ordering is
// the guard's, not a convenience. checkReloadExposure SKIPS a service it has no
// record for, which is its permissive branch, so a handle installed while the
// record is still missing can be migrated to a non-loopback address with no
// authentication.
//
// A surface the daemon never builds is therefore classified here like any
// other, and dropped at RELOAD time instead: resolveAuthIntents skips a name
// with no handle, so no intent is produced for it and checkAuthRebuildable
// cannot refuse over it. The API's two transports are the case that needs it.
// One `api-server` block answers for REST and gRPC together, so a config that
// enables REST alone classifies gRPC as well; gRPC cannot rebuild its
// authentication without a handle, and an operator removing the API token was
// told "grpc cannot change its authentication while running" by a daemon
// running no gRPC server at all.
func markMgmtAuth(lm *listenerMigrator, classified map[string]bool) {
	// Map order is irrelevant: each name writes its own key.
	for name, authenticated := range classified {
		if authenticated {
			lm.markAuthenticated(name)
			continue
		}
		lm.markUnauthenticated(name)
	}
}

// registerMgmtAuthReloaders teaches the listener migrator how to re-answer each
// management surface's authentication question from a reloaded config tree.
//
// The looking glass is deliberately absent from authReloaders and
// checkServiceExposure: `auth-mode open` is an intentionally public surface
// whose listeners may migrate to another public address on reload. Immutable
// running looking-glass auth settings (`auth-mode`, `secret`) are refused
// before PKI load and plugin apply by checkLGAuthReload, and non-loopback
// credential-mode TLS exposure is enforced by checkLGTransport. Running gNMI
// auth, TLS, and enabled settings are likewise checked before apply by
// checkGNMIAuthReload.
func registerMgmtAuthReloaders(lm *listenerMigrator, in *mgmtAuthInputs) {
	lm.setAuthReloader(svcWeb, webAuthReloader(in))
	lm.setAuthReloader(svcMCP, mcpAuthReloader(in))

	// REST and gRPC read one api-server block, so they share one answer.
	api := apiAuthReloader(in)
	lm.setAuthReloader(svcREST, api)
	lm.setAuthReloader(svcGRPC, api)
}

// webAuthReloader resolves whether the web server the reloaded config describes
// gates every request. A secure web listener carries auth middleware and its own
// no-users refusal, so only the insecure path is unauthenticated -- the same
// rule the boot guard applies.
func webAuthReloader(in *mgmtAuthInputs) authReloader {
	return func(tree *zeconfig.Tree) (authIntent, bool, error) {
		if !in.webFollowsConfig {
			// A flag or an environment variable owns this answer for the life of
			// the process. Reporting a config leaf as the new intent here would
			// announce a change the daemon would never make.
			return authIntent{}, false, nil
		}
		cfg, ok := zeconfig.ExtractWebConfig(tree)
		if !ok {
			return authIntent{}, false, nil
		}
		return authIntent{authenticated: !cfg.Insecure}, true, nil
	}
}

// mcpAuthReloader rejects settings that the running MCP handler cannot apply.
// Address migration and toggling `enabled` apply live; authentication and TLS
// require restart. Removing the block closes the listener while retaining its
// fixed boot credentials for a later re-enable.
func mcpAuthReloader(in *mgmtAuthInputs) authReloader {
	boot := mcpFixedSettings(in.mcpConfigBase, in.mcpTokenBase)
	return func(tree *zeconfig.Tree) (authIntent, bool, error) {
		cfg, ok := zeconfig.ExtractMCPSettings(tree)
		if !ok {
			return authIntent{}, false, nil
		}
		candidate := mcpFixedSettings(cfg, in.mcpTokenBase)
		if !reflect.DeepEqual(boot, candidate) {
			if candidate.LacksCredential() {
				return authIntent{}, false, opererr.New(
					"mcp authentication cannot change while running, and this change leaves MCP without a credential",
					"MCP serves nobody who did not log in, so ze would not start MCP again after a restart",
					boot.KeepCredentialFix(),
				)
			}
			return authIntent{}, false, fmt.Errorf("mcp authentication or TLS settings cannot change while running; restart ze to apply them")
		}
		return authIntent{authenticated: mcpListenerAuthenticated(true, cfg.AuthMode, candidate.Secret)}, true, nil
	}
}

// checkMCPWrittenExposure refuses a reload whose environment mcp block names a
// non-loopback listener without TLS, with the refusal `ze config validate` and a
// commit give for the same text (zeconfig.ValidateMCP).
//
// The change set cannot ask this. It holds the addresses the daemon binds, and
// --mcp and ze.mcp.listen outrank the ones the block names, so a block that asks
// for 0.0.0.0 in clear text leaves no change to judge and the reload would report
// success over an address Ze never opened.
//
// Authentication is not judged here, because checkReloadExposure does that with
// the credential the running server checks. Nor is a reload that brings back a
// configuration Ze already ran: refusing it would block a confirmed-commit
// revert. A daemon with no MCP server keeps running whatever its block says, as
// it does at a start.
func (m *listenerMigrator) checkMCPWrittenExposure(ctx context.Context, tree *zeconfig.Tree) error {
	if !m.hasService(svcMCP) {
		return nil
	}
	if transaction.ReloadOriginFrom(ctx).Cause != transaction.ReloadApplies {
		return nil
	}
	cfg, enabled := zeconfig.ExtractMCPConfig(tree)
	// refuse-by-default: guards reloadListenersMode -- a block that is absent or off asks for no listener, so it exposes none
	if !enabled {
		return nil
	}
	addrs := make([]string, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		addrs = append(addrs, server.Listen())
	}
	refusals := zeconfig.MCPExposure(addrs, true, tlsPathsConfigured(cfg.TLS.Cert, cfg.TLS.Key)).Refusals()
	if len(refusals) == 0 {
		return nil
	}
	return refusals[0]
}

// mcpFixedSettings excludes the fields the live listener migrator applies and
// resolves the immutable flag/environment secret with startup precedence.
func mcpFixedSettings(cfg zeconfig.MCPListenConfig, secret string) zeconfig.MCPListenConfig {
	cfg = zeconfig.MCPEffectiveSettings(cfg, secret)
	cfg.Servers = nil
	cfg.ListenerCandidates = mcpOAuthSourceCandidates(cfg)
	cfg.BindRemote = false
	// An accepted reload swaps the source access lists on the running listeners
	// (listenerMigrator.applySourceAccess).
	cfg.AllowFrom = nil
	cfg.DenyFrom = nil
	return cfg
}

// mcpOAuthSourceCandidates answers the server entry whose address the running
// MCP handler took as the source of its OAuth connections, or nil when the
// configuration names none. The handler resolved that address when it was built,
// so moving that one entry needs a restart. Every other entry moves live.
func mcpOAuthSourceCandidates(cfg zeconfig.MCPListenConfig) []zeconfig.ListenerCandidate {
	if cfg.OAuth.SourceListener == "" {
		return nil
	}
	var named []zeconfig.ListenerCandidate
	for _, candidate := range cfg.ListenerCandidates {
		if candidate.Name == cfg.OAuth.SourceListener {
			named = append(named, candidate)
		}
	}
	return named
}

// apiAuthReloader resolves only the final authentication mode for exposure
// checks. Candidate tokens and users remain in the unpublished identity state.
// A present block re-resolves config-over-environment token precedence. An
// absent block retains the accepted token because an environment- or
// flag-started transport remains live, but still resolves candidate users so
// deleting the final user cannot silently expose that listener.
func apiAuthReloader(in *mgmtAuthInputs) authReloader {
	return func(tree *zeconfig.Tree) (authIntent, bool, error) {
		cfg, present := zeconfig.ExtractAPISettings(tree)
		if in.apiCandidateUsers == nil {
			return authIntent{}, false, fmt.Errorf("resolve candidate API users: %w", errNoLiveConfigProvider)
		}
		users, err := in.apiCandidateUsers()
		if err != nil {
			return authIntent{}, false, fmt.Errorf("resolve candidate API users: %w", err)
		}

		retainedToken := ""
		if !present {
			accepted := acceptedLocalIdentity.Load()
			if accepted == nil {
				return authIntent{}, false, fmt.Errorf("resolve retained API token: %w", errNoAcceptedLocalIdentity)
			}
			retainedToken = accepted.apiToken
		}
		token := candidateAPIToken(cfg.Token, present, retainedToken, in.apiTokenEnv)
		return authIntent{authenticated: len(users) > 0 || token != ""}, true, nil
	}
}

// candidateAPIToken is shared by exposure classification and final identity
// publication so both answer from identical absent-block retention and
// config-over-environment precedence.
func candidateAPIToken(configToken string, blockPresent bool, retainedToken, environmentToken string) string {
	if !blockPresent {
		return retainedToken
	}
	if configToken != "" {
		return configToken
	}
	return environmentToken
}

const (
	lgAuthReloadWhy   = "a running looking glass keeps its boot authentication settings until ze restarts"
	gnmiAuthReloadWhy = "a running gNMI server keeps its boot authentication and TLS settings until ze restarts"
)

func mgmtAuthReloadRefusal(leaf, service, why string) *opererr.Error {
	return opererr.New(
		leaf+" cannot change while "+service+" is running",
		why,
		privilege.RestartRemedy(),
	)
}

// checkLGAuthReload refuses a reload that changes a running looking glass's
// effective auth-mode or secret, before candidate PKI installation and before
// any plugin receives verify/apply callbacks (AC-12). An absent block retains
// the running listener's credentials, and an unchanged open-mode looking glass
// remains free to migrate to another public address.
func (m *listenerMigrator) checkLGAuthReload(tree *zeconfig.Tree) error {
	if !m.lgAuthRunning {
		return nil
	}
	if tree == nil {
		return nil
	}
	_, hasBlock := zeconfig.ExtractLGSettings(tree)
	// refuse-by-default: guards runReloadContext -- an absent environment looking-glass block retains the running listener's boot auth-mode and secret without stripping credentials, matching MCP and API absent-block retention
	if !hasBlock {
		return nil
	}
	eff, err := zeconfig.ResolveEffectiveLG(tree)
	if err != nil {
		return err
	}
	if eff.AuthMode != m.lgAuthBase.AuthMode {
		return mgmtAuthReloadRefusal("environment looking-glass auth-mode", "looking glass", lgAuthReloadWhy)
	}
	if eff.Secret != m.lgAuthBase.Secret {
		return mgmtAuthReloadRefusal("environment looking-glass secret", "looking glass", lgAuthReloadWhy)
	}
	return nil
}

// checkGNMIAuthReload refuses a reload that changes a running gNMI server's
// effective auth-mode, secret, or TLS file paths before candidate PKI
// installation and before any plugin receives verify/apply callbacks (AC-12).
// Toggling config-driven `enabled` applies live by closing or reopening gNMI
// listeners (AC-24). When gNMI is not running, editing a dormant environment
// gnmi block is permitted.
func (m *listenerMigrator) checkGNMIAuthReload(tree *zeconfig.Tree) error {
	if !m.gnmiRunning {
		return nil
	}
	if tree == nil {
		return nil
	}
	_, hasBlock := zeconfig.ExtractGNMISettings(tree)
	// refuse-by-default: guards runReloadContext -- an absent environment gnmi block closes listeners via listenerMigrator while retaining boot auth-mode, secret, and TLS settings for a later re-enable
	if !hasBlock {
		return nil
	}
	candidate, _ := zeconfig.ResolveGNMIConfig(tree)
	if candidate.EffectiveAuthMode() != m.gnmiAuthBase.EffectiveAuthMode() {
		return mgmtAuthReloadRefusal("environment gnmi auth-mode", "gNMI", gnmiAuthReloadWhy)
	}
	if candidate.Secret != m.gnmiAuthBase.Secret {
		return mgmtAuthReloadRefusal("environment gnmi secret", "gNMI", gnmiAuthReloadWhy)
	}
	certChanged := candidate.TLS.Cert != m.gnmiAuthBase.TLS.Cert
	keyChanged := candidate.TLS.Key != m.gnmiAuthBase.TLS.Key
	if certChanged && keyChanged {
		return mgmtAuthReloadRefusal("environment gnmi tls cert and environment gnmi tls key", "gNMI", gnmiAuthReloadWhy)
	}
	if certChanged {
		return mgmtAuthReloadRefusal("environment gnmi tls cert", "gNMI", gnmiAuthReloadWhy)
	}
	if keyChanged {
		return mgmtAuthReloadRefusal("environment gnmi tls key", "gNMI", gnmiAuthReloadWhy)
	}
	return nil
}
