// Design: docs/architecture/container/image-store.md -- RFC 7617 Section 2 Basic challenge unknown parameter handling
// Related: auth.go -- Client.answerChallenge, parseChallenge

package registry

import (
	"encoding/base64"
	"strings"
	"testing"
)

// VALIDATES: the container registry client ignores unknown parameters on a Basic challenge while still rejecting malformed challenges or missing credentials.
// PREVENTS: unknown Basic challenge extension parameters breaking authentication or bypassing syntax validation.
//
// RFC requirement: RFC7617-2-3 positive -- Client.answerChallenge ignores unknown parameters (such as foo="bar", ext=123, and custom="v") in a Basic WWW-Authenticate challenge and produces the Basic Authorization header.
// RFC requirement: RFC7617-2-3 negative -- Client.answerChallenge rejects Basic challenges carrying syntactically malformed unknown parameters (unclosed quote, missing value, duplicate parameter, or more than 16 parameters) and refuses Basic challenges when no credentials are configured.
func TestRFC7617BasicChallengeIgnoresUnknownParameters(t *testing.T) {
	creds := NewCredentials("operator", "basic-pass")
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("operator:basic-pass"))
	c := newClient(t, Config{Registry: "registry.example", Credentials: creds})

	validChallenges := []struct {
		name   string
		header string
	}{
		{
			name:   "quoted unknown parameter",
			header: `Basic realm="registry", foo="bar"`,
		},
		{
			name:   "multiple unknown quoted and token parameters with charset",
			header: `Basic realm="registry", charset="UTF-8", foo="bar", ext=123, X-Custom="hello, world"`,
		},
		{
			name:   "case-insensitive scheme with unknown parameters",
			header: `bAsIc realm="registry", ignored="value"`,
		},
	}
	for _, tc := range validChallenges {
		t.Run(tc.name, func(t *testing.T) {
			o := &origin{host: "registry.example", scheme: schemeHTTPS, credentials: creds}
			if err := c.answerChallenge(t.Context(), o, tc.header, ""); err != nil {
				t.Fatalf("answerChallenge(%q) failed: %v", tc.header, err)
			}
			if o.authorization != wantAuth {
				t.Errorf("authorization = %q, want %q", o.authorization, wantAuth)
			}
		})
	}

	var tooMany strings.Builder
	tooMany.WriteString(`Basic realm="registry"`)
	for i := range challengeParamsMax {
		tooMany.WriteString(", p")
		tooMany.WriteByte(byte('a' + i))
		tooMany.WriteString(`="v"`)
	}

	malformedChallenges := []struct {
		name   string
		header string
		creds  Credentials
	}{
		{
			name:   "unclosed quoted unknown parameter",
			header: `Basic realm="registry", foo="unterminated`,
			creds:  creds,
		},
		{
			name:   "unknown parameter without value",
			header: `Basic realm="registry", orphan`,
			creds:  creds,
		},
		{
			name:   "duplicate unknown parameter",
			header: `Basic realm="registry", foo="1", FOO="2"`,
			creds:  creds,
		},
		{
			name:   "too many unknown parameters",
			header: tooMany.String(),
			creds:  creds,
		},
		{
			name:   "unknown parameters with missing credentials",
			header: `Basic realm="registry", foo="bar"`,
			creds:  Credentials{},
		},
	}
	for _, tc := range malformedChallenges {
		t.Run(tc.name, func(t *testing.T) {
			o := &origin{host: "registry.example", scheme: schemeHTTPS, credentials: tc.creds}
			err := c.answerChallenge(t.Context(), o, tc.header, "")
			checkFailure(t, err, FailureAuthRefused)
			if o.authorization != "" {
				t.Errorf("refused challenge set authorization = %q, want empty", o.authorization)
			}
		})
	}
}
