// Design: docs/architecture/mcp/overview.md -- RFC 7235 Section 2.2 quoted-string realm generation for MCP challenges
// Related: auth.go -- authError.WWWAuthenticate

package mcp

import (
	"strings"
	"testing"
)

// VALIDATES: MCP WWW-Authenticate challenges always format the realm parameter using RFC 7235 quoted-string syntax with quote and backslash escaping.
// PREVENTS: MCP Bearer challenges emitting unquoted token realms or malformed unescaped quoted-strings.
//
// RFC requirement: RFC7235-2.2-1 positive -- authError.WWWAuthenticate always formats the realm parameter using RFC 7235 Section 2.2 quoted-string syntax, escaping embedded double quotes and backslashes.
func TestRFC7235MCPChallengeUsesQuotedStringRealm(t *testing.T) {
	cases := []struct {
		name      string
		realm     string
		errCode   string
		wantExact string
	}{
		{
			name:      "token-only realm uses quoted-string syntax",
			realm:     "mcp",
			wantExact: `Bearer realm="mcp"`,
		},
		{
			name:      "realm with spaces and error code uses quoted-string syntax",
			realm:     "ze mcp",
			errCode:   "invalid_token",
			wantExact: `Bearer realm="ze mcp", error="invalid_token"`,
		},
		{
			name:      "realm with quotes and backslashes escapes both",
			realm:     `ze "mcp" \edge`,
			wantExact: `Bearer realm="ze \"mcp\" \\edge"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ae := &authError{
				Scheme:    "Bearer",
				Realm:     tc.realm,
				ErrorCode: tc.errCode,
			}
			got := ae.WWWAuthenticate()
			if got != tc.wantExact {
				t.Fatalf("WWWAuthenticate() = %q, want %q", got, tc.wantExact)
			}
			if !strings.HasPrefix(got, `Bearer realm="`) {
				t.Errorf("WWWAuthenticate() = %q does not open realm with quoted-string syntax", got)
			}
		})
	}
}
