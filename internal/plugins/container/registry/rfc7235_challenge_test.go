// Design: docs/architecture/container/image-store.md -- RFC 7235 Section 2.1 challenge parameter parsing
// Related: auth.go -- parseChallenge, answerChallenge

package registry

import (
	"strings"
	"testing"
)

// VALIDATES: parseChallenge matches parameter names case-insensitively and rejects challenges that repeat any parameter name.
// PREVENTS: a duplicate parameter silently overwriting an earlier realm or scope value in a WWW-Authenticate challenge.
//
// RFC requirement: RFC7235-2.1-1 positive -- parseChallenge parses name=value authentication parameters and normalizes parameter names case-insensitively (e.g. REALM, Service, sCoPe) when each parameter name appears once.
// RFC requirement: RFC7235-2.1-1 negative -- parseChallenge and answerChallenge reject challenges where any parameter name occurs more than once (identical or differing case) or where a parameter name is empty.
func TestRFC7235ChallengeParameterCaseAndUniqueness(t *testing.T) {
	scheme, params, err := parseChallenge(`Bearer REALM="https://auth.example/token", Service="registry.example", sCoPe=repository:team/app:pull`)
	if err != nil {
		t.Fatalf("parseChallenge valid mixed-case params failed: %v", err)
	}
	if scheme != "Bearer" {
		t.Errorf("scheme = %q, want Bearer", scheme)
	}
	if params["realm"] != "https://auth.example/token" {
		t.Errorf("params[realm] = %q, want https://auth.example/token", params["realm"])
	}
	if params["service"] != "registry.example" {
		t.Errorf("params[service] = %q, want registry.example", params["service"])
	}
	if params["scope"] != "repository:team/app:pull" {
		t.Errorf("params[scope] = %q, want repository:team/app:pull", params["scope"])
	}

	c := newClient(t, Config{Registry: "registry.example", Credentials: NewCredentials("operator", "pass")})
	o := &origin{host: "registry.example", scheme: schemeHTTPS, credentials: NewCredentials("operator", "pass")}
	if err := c.answerChallenge(t.Context(), o, `Basic REALM="registry.example", Charset="UTF-8"`, ""); err != nil {
		t.Fatalf("answerChallenge valid mixed-case Basic params failed: %v", err)
	}

	invalidChallenges := []struct {
		name    string
		header  string
		wantSub string
	}{
		{
			name:    "duplicate lowercase realm",
			header:  `Bearer realm="https://good.example/token", realm="https://evil.example/token"`,
			wantSub: "duplicate parameter realm",
		},
		{
			name:    "duplicate mixed-case realm",
			header:  `Bearer Realm="https://good.example/token", REALM="https://evil.example/token"`,
			wantSub: "duplicate parameter realm",
		},
		{
			name:    "duplicate mixed-case scope",
			header:  `Bearer realm="https://auth.example/token", scope="a", SCOPE="b"`,
			wantSub: "duplicate parameter scope",
		},
		{
			name:    "duplicate Basic parameter",
			header:  `Basic realm="a", Realm="b"`,
			wantSub: "duplicate parameter realm",
		},
		{
			name:    "empty parameter name",
			header:  `Bearer ="https://auth.example/token"`,
			wantSub: "no name",
		},
	}
	for _, tc := range invalidChallenges {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := parseChallenge(tc.header); err == nil {
				t.Fatalf("parseChallenge(%q) succeeded, want error containing %q", tc.header, tc.wantSub)
			} else if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("parseChallenge(%q) error = %q, want substring %q", tc.header, err.Error(), tc.wantSub)
			}

			orig := &origin{host: "registry.example", scheme: schemeHTTPS, credentials: NewCredentials("operator", "pass")}
			err := c.answerChallenge(t.Context(), orig, tc.header, "")
			failure := requireFailure(t, err, FailureAuthRefused)
			if !strings.Contains(failure.Why(), tc.wantSub) {
				t.Errorf("answerChallenge(%q) why = %q, want substring %q", tc.header, failure.Why(), tc.wantSub)
			}
		})
	}
}
