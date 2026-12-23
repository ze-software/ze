// Design: docs/guide/authentication.md -- which credential the REST and gRPC API checks
// Overview: loader_extract.go -- APIConfig, ExtractAPIConfig
// Related: mcp_target.go -- the MCP form of the same judgment
// Related: validate_semantic.go -- the `ze doctor` route to this answer
//
// A configuration does not hold every API credential: ze also takes a token from
// ze.api-server.token, and a user from its own store, where `ze init` puts one.
// The running daemon knows whether its store holds a user and records it here,
// so a commit is judged with it. An offline check cannot see that user, so it
// warns instead of refusing.

package config

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// APICredentialFix names the ways to give the REST and gRPC API a credential. The
// boot guard, the reload refusal and the commit check of a running daemon print
// it, and so do both API constructors (api.CredentialFix), so every surface names
// the same fix. A server that did not start also needs a restart, which the
// surface that reports it adds (privilege.ThenRestart).
//
//nolint:gosec // G101: the fix text names the settings, no credential
const APICredentialFix = "set environment api-server token <token>, or start ze with ZE_API_SERVER_TOKEN=<token>, or create a user with ze init"

// The words of the check that cannot read the store. Its fix leaves out
// `ze init`: an operator who creates a user with it still gets this warning.
//
//nolint:gosec // G101: the fix text names the settings, no credential
const (
	apiOfflineCredentialFix = "set environment api-server token <token>, or run this check and ze with ZE_API_SERVER_TOKEN=<token>"
	apiOfflineCredentialWhy = "ze starts no REST or gRPC listener without a credential to check, on 127.0.0.1 and ::1 too; " +
		"this check cannot see a user stored by ze init, so ignore this warning if the router has one"
)

// daemonStoredUser is whether the store of this daemon holds a user. Nil means
// that this process recorded no answer, as every process but a daemon does.
var daemonStoredUser atomic.Pointer[bool]

// SetDaemonStoredUser records whether the daemon's store holds a user who can log
// in to the REST and gRPC API, and answers the function that restores the earlier
// record. The answer is read at each check, so the daemon MAY record it after it
// built a DaemonValidationContext. Safe for concurrent use.
func SetDaemonStoredUser(stored bool) (restore func()) {
	previous := daemonStoredUser.Swap(&stored)
	return func() { daemonStoredUser.Store(previous) }
}

// APIExposure is the input of the one exposure rule (network.Exposure) for the
// REST and gRPC listeners: each MUST authenticate, on loopback too. The transport
// rules off loopback (REST refuses it, gRPC needs TLS) belong to the constructors.
func APIExposure(addrs []string, authenticated bool) network.Exposure {
	return network.Exposure{
		Service:       "API",
		Addrs:         addrs,
		Authenticated: authenticated,
		AuthFix:       APICredentialFix,
	}
}

// ValidateAPICredential judges whether the REST and gRPC listeners the
// configuration enables have a credential to check. It counts the configured
// token, ze.api-server.token and the `system authentication user` list. Without
// one of them:
//
//   - a daemon whose store holds a user passes;
//   - a daemon whose store holds none refuses, one error for each address, with
//     the words of the boot guard;
//   - a check that does not know the store warns, and says what it cannot see.
//
// It judges the transports the configuration enables. One that only
// ze.api-server.rest.enabled or ze.api-server.grpc.enabled starts is judged at
// start.
func ValidateAPICredential(tree *Tree, vctx ValidationContext) []diagnostic.Diagnostic {
	cfg, ok := ExtractAPIConfig(tree)
	// refuse-by-default: guards ValidateSemantics -- a block that is absent or off opens no listener, so no finding is the answer
	if !ok {
		return nil
	}
	if cfg.Token != "" {
		return nil
	}
	if env.Get("ze.api-server.token") != "" {
		return nil
	}
	if treeHasLocalUser(tree) {
		return nil
	}
	addrs := cfg.listenAddrs()
	if vctx.IsDaemon() {
		if stored := daemonStoredUser.Load(); stored != nil {
			return apiCredentialRefusals(addrs, *stored)
		}
	}
	var message textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     diagnostic.CodeConfigAPICredential,
		Severity: diagnostic.SeverityWarning,
		Message: message.Str("environment api-server enables an API listener on ").Join(addrs, ", ").
			Str(" and names no token and no user").String(),
		Help: apiOfflineCredentialWhy,
		Fix:  apiOfflineCredentialFix,
	}}
}

// apiCredentialRefusals answers one error for each address a daemon would leave
// down, none when its store holds a user.
func apiCredentialRefusals(addrs []string, storedUser bool) []diagnostic.Diagnostic {
	refusals := APIExposure(addrs, storedUser).Refusals()
	diags := make([]diagnostic.Diagnostic, 0, len(refusals))
	for _, refusal := range refusals {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     diagnostic.CodeConfigAPICredential,
			Severity: diagnostic.SeverityError,
			Message:  refusal.Problem(),
			Help:     refusal.Why(),
			Fix:      refusal.Fix(),
		})
	}
	return diags
}

// listenAddrs answers the addresses of the transports the configuration enables.
func (c APIConfig) listenAddrs() []string {
	addrs := make([]string, 0, len(c.REST)+len(c.GRPC))
	if c.RESTOn {
		for _, endpoint := range c.REST {
			addrs = append(addrs, endpoint.Listen())
		}
	}
	if c.GRPCOn {
		for _, endpoint := range c.GRPC {
			addrs = append(addrs, endpoint.Listen())
		}
	}
	return addrs
}

// treeHasLocalUser reports whether the configuration declares a
// `system authentication user`, the users the daemon adds to the stored ones.
func treeHasLocalUser(tree *Tree) bool {
	system := tree.GetContainer("system")
	if system == nil {
		return false
	}
	authentication := system.GetContainer("authentication")
	if authentication == nil {
		return false
	}
	return len(authentication.GetList("user")) > 0
}
