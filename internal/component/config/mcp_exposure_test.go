// Design: docs/guide/authentication.md -- the management-listener exposure rule, MCP's inputs
// Related: loader_extract.go -- MCPExposure
// Related: mcp_target.go -- MCPListenConfig.ExposureRefusals, SetDaemonMCPSecret
// Related: validate_semantic.go -- the `ze doctor` route to the same refusals

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// mcpRemoteHost is a documentation address, reachable from off-box by the
// loopback rule, so the exposure rule applies to it.
const mcpRemoteHost = "192.0.2.1"

// mcpTree builds an enabled environment.mcp block with one server entry.
// bind-remote is set whenever host is not loopback, because without it the
// extractor clamps every entry to 127.0.0.1. authMode and token are written
// only when non-empty; withTLS names both TLS files.
func mcpTree(host, authMode, secret string, withTLS bool) *Tree {
	tree := NewTree()
	mcp := tree.GetOrCreateContainer("environment").GetOrCreateContainer("mcp")
	mcp.Set("enabled", "true")
	if host != loopbackIP {
		mcp.Set("bind-remote", "true")
	}
	if authMode != "" {
		mcp.Set("auth-mode", authMode)
	}
	if secret != "" {
		mcp.Set("secret", secret)
	}
	if withTLS {
		tls := mcp.GetOrCreateContainer("tls")
		tls.Set("cert", "/etc/ze/mcp.pem")
		tls.Set("key", "/etc/ze/mcp.key")
	}
	srv := NewTree()
	srv.Set("ip", host)
	srv.Set("port", "8443")
	mcp.AddListEntry("server", "main", srv)
	return tree
}

// VALIDATES: the MCP inputs to the one exposure rule. A non-loopback MCP
// listener that authenticates (secret, secret-list, oauth, or a secret with no
// mode) and names no TLS, or only half of it, is refused with the TLS fix; the
// same listener with both TLS files, and an authenticated loopback listener
// without TLS, pass. A listener that does not authenticate is refused with the
// authentication fix on loopback too, and for both when it is not loopback.
// PREVENTS: MCP judging remote exposure by a rule of its own that disagrees
// with gNMI's, the defect where a remote secret MCP listener without TLS was
// refused offline but only disabled at boot.
func TestMCPListenConfigRefusalsRequireTLSOffLoopback(t *testing.T) {
	remote := []ServerEndpoint{{Host: mcpRemoteHost, Port: "8443"}}
	loopback := []ServerEndpoint{{Host: loopbackIP, Port: "8443"}}
	tlsPair := MCPTLSConfig{Cert: "/etc/ze/mcp.pem", Key: "/etc/ze/mcp.key"}
	oauth := MCPOAuthConfig{AuthorizationServer: "https://as.example/", Audience: "https://mcp.example/"}
	identities := []MCPIdentity{{Name: "alice", Secret: "alice-secret"}}

	tests := []struct {
		name     string
		cfg      MCPListenConfig
		wantFixs []string
	}{
		{"secret remote without TLS", MCPListenConfig{Servers: remote, BindRemote: true, AuthMode: "secret", Secret: "s3cret"}, []string{MCPTLSFix}},
		{"secret remote with cert only", MCPListenConfig{Servers: remote, BindRemote: true, AuthMode: "secret", Secret: "s3cret", TLS: MCPTLSConfig{Cert: "/etc/ze/mcp.pem"}}, []string{MCPTLSFix}},
		{"secret without mode remote without TLS", MCPListenConfig{Servers: remote, BindRemote: true, Secret: "s3cret"}, []string{MCPTLSFix}},
		{"secret-list remote without TLS", MCPListenConfig{Servers: remote, BindRemote: true, AuthMode: "secret-list", Identities: identities}, []string{MCPTLSFix}},
		{"oauth remote without TLS", MCPListenConfig{Servers: remote, BindRemote: true, AuthMode: "oauth", OAuth: oauth}, []string{MCPTLSFix}},
		{"none remote without TLS", MCPListenConfig{Servers: remote, BindRemote: true, AuthMode: "none", Secret: "ignored"}, []string{MCPAuthFix, MCPTLSFix}},
		{"secret remote with TLS", MCPListenConfig{Servers: remote, BindRemote: true, AuthMode: "secret", Secret: "s3cret", TLS: tlsPair}, nil},
		{"secret loopback without TLS", MCPListenConfig{Servers: loopback, AuthMode: "secret", Secret: "s3cret"}, nil},
		{"no credential on loopback", MCPListenConfig{Servers: loopback}, []string{MCPAuthFix}},
		{"removed none value on loopback", MCPListenConfig{Servers: loopback, AuthMode: "none", Secret: "ignored"}, []string{MCPAuthFix}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refusals := tt.cfg.ExposureRefusals(DaemonValidationContext(true))
			fixes := make([]string, 0, len(refusals))
			for _, r := range refusals {
				fixes = append(fixes, r.Fix())
				assert.Contains(t, r.Problem(), tt.cfg.Servers[0].Listen(), "the refusal names the listener")
			}
			if len(tt.wantFixs) == 0 {
				assert.Empty(t, fixes)
				return
			}
			assert.Equal(t, tt.wantFixs, fixes)
		})
	}
}

// VALIDATES: a secret supplied by ze.mcp.secret satisfies the offline check of a
// block that names none, and the check refuses the same block without it, from
// the `ze doctor` route. The refusal says that the check cannot see --mcp-secret
// and where the secret has to be, and its fix does not offer the flag.
// PREVENTS: an enabled MCP block with no credential passing `ze doctor`, one
// whose secret is in the environment being refused, and a fix that leaves the
// same refusal standing.
func TestValidateSemanticsReportsMCPWithoutCredential(t *testing.T) {
	setMCPSecretEnv(t, "")
	found := mcpFindings(mcpTree(loopbackIP, "", "", false))
	require.Len(t, found, 1, "an enabled loopback MCP block with no credential must be refused once")
	assert.Contains(t, found[0].Message, `"127.0.0.1:8443" without authentication`)
	assert.Contains(t, found[0].Help, "this check cannot see --mcp-secret, "+
		"so the secret has to be in the configuration or in ZE_MCP_SECRET")
	assert.Equal(t, "set environment mcp auth-mode secret and set environment mcp secret <secret>, "+
		"or run this check and ze with ZE_MCP_SECRET=<secret>", found[0].Fix)

	setMCPSecretEnv(t, "env-secret")
	assert.Empty(t, mcpFindings(mcpTree(loopbackIP, "", "", false)),
		"ze.mcp.secret is the credential of a block that names none")
}

// setMCPSecretEnv sets ze.mcp.secret for the rest of the test and restores it.
func setMCPSecretEnv(t *testing.T, secret string) {
	t.Helper()
	orig := env.Get("ze.mcp.secret")
	t.Cleanup(func() { require.NoError(t, env.Set("ze.mcp.secret", orig)) })
	require.NoError(t, env.Set("ze.mcp.secret", secret))
}

// mcpFindings answers the MCP findings of the `ze doctor` route.
func mcpFindings(tree *Tree) []diagnostic.Diagnostic {
	var found []diagnostic.Diagnostic
	diags := ValidateSemantics(tree)
	for i := range diags {
		if diags[i].Code == diagnostic.CodeConfigMCPInvalid {
			found = append(found, diags[i])
		}
	}
	return found
}

// VALIDATES: a daemon context carries the secret SetDaemonMCPSecret recorded, so
// a block with no secret, a block whose auth-mode is secret and a bind-remote
// block with no mode are judged with it, and so is the doctor route of the same
// process. A detached and a local context never carry it, a daemon with no
// credential refuses with the fix that offers the flag, and restoring the record
// ends its effect. An explicit auth-mode the flag does not serve keeps its mode.
// PREVENTS: a daemon that holds a credential from --mcp-token refusing every
// commit, and an offline check passing a configuration on a flag it never saw.
func TestMCPExposureRefusalsReadTheDaemonSecret(t *testing.T) {
	setMCPSecretEnv(t, "")
	loopback := MCPListenConfig{Servers: []ServerEndpoint{{Host: loopbackIP, Port: "8443"}}}
	fixes := func(cfg MCPListenConfig, vctx ValidationContext) []string {
		var out []string
		for _, r := range cfg.ExposureRefusals(vctx) {
			out = append(out, r.Fix())
		}
		return out
	}

	t.Cleanup(SetDaemonMCPSecret(""))
	assert.Equal(t, []string{MCPAuthFix}, fixes(loopback, DaemonValidationContext(true)),
		"a daemon with no credential refuses, and its fix may name the flag")

	restore := SetDaemonMCPSecret("flag-secret")
	daemon := DaemonValidationContext(false)
	assert.Empty(t, fixes(loopback, daemon), "the flag is the credential of a block that names none")
	assert.Equal(t, []string{mcpOfflineAuthFix}, fixes(loopback, DetachedValidationContext()))
	assert.Equal(t, []string{mcpOfflineAuthFix}, fixes(loopback, LocalFileValidationContext()))
	assert.Empty(t, mcpFindings(mcpTree(loopbackIP, "", "", false)), "the daemon's own doctor knows its flag")

	noSecret := MCPListenConfig{AuthMode: mcpAuthSecret}
	assert.NoError(t, noSecret.ForTarget(daemon).Validate(), "auth-mode secret takes the flag's secret")
	assert.ErrorContains(t, noSecret.ForTarget(DetachedValidationContext()).Validate(),
		"auth-mode=secret requires secret, in the configuration or in ZE_MCP_SECRET")
	remote := MCPListenConfig{BindRemote: true}
	assert.NoError(t, remote.ForTarget(daemon).Validate(), "the flag infers a mode")
	list := MCPListenConfig{AuthMode: mcpAuthSecretList}
	assert.Equal(t, mcpAuthSecretList, list.ForTarget(daemon).AuthMode, "an explicit auth-mode wins over the flag")
	assert.Error(t, list.ForTarget(daemon).Validate(), "the flag gives a secret-list no identity")

	restore()
	assert.Equal(t, []string{MCPAuthFix}, fixes(loopback, DaemonValidationContext(true)),
		"the restored record holds no secret")
}

// VALIDATES: `ze doctor`'s route (ValidateSemantics) reports a remote secret
// MCP listener without TLS as config-mcp-invalid carrying exactly the problem,
// why and fix that MCPExposure answers, the declaration the boot guard reads,
// and reports nothing once both TLS files are named.
// PREVENTS: doctor and the boot guard wording, or deciding, the MCP exposure
// differently.
func TestValidateSemanticsReportsMCPExposureFromTheRule(t *testing.T) {
	want := MCPExposure([]string{mcpRemoteHost + ":8443"}, true, false).Refusals()
	require.Len(t, want, 1)

	var got []diagnostic.Diagnostic
	for _, d := range ValidateSemantics(mcpTree(mcpRemoteHost, "secret", "s3cret", false)) {
		if d.Code == diagnostic.CodeConfigMCPInvalid {
			got = append(got, d)
		}
	}
	require.Len(t, got, 1, "one exposure, one finding: %+v", got)
	assert.Equal(t, want[0].Problem(), got[0].Message)
	assert.Equal(t, want[0].Why(), got[0].Help)
	assert.Equal(t, want[0].Fix(), got[0].Fix)
	assert.Equal(t, diagnostic.SeverityError, got[0].Severity)

	for _, d := range ValidateSemantics(mcpTree(mcpRemoteHost, "secret", "s3cret", true)) {
		assert.NotEqual(t, diagnostic.CodeConfigMCPInvalid, d.Code, "TLS secures the listener: %+v", d)
	}
}
