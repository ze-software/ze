// Design: docs/contributing/gh-pages.md -- preserve published examples through validation.
package site

import (
	"strings"
	"testing"
)

// VALIDATES: Each excerpt receives the context its guide supplies separately.
// PREVENTS: Checking only a replacement example while the reader's text is lost.
func TestSiteExampleInputContext(t *testing.T) {
	for _, tc := range []struct {
		kind, body, context string
	}{
		{"ze-peer", "peer transit-a { session { family { stale; } } }", "remote 64501;"},
		{"ze-peer", "peer transit-a { bus { stale; } }", "endpoint rpki { internal bgp-rpki; }"},
		{"ze-rib", "bus { endpoint script-a { stale; } }", "internal bgp-gr;"},
		{"ze-filter", "filter { export { stale; } }", "peer transit-a {"},
		{"ze-bfd", "bfd { single-hop-session 192.0.2.254 { stale; } }", "profile gateway {"},
		{"ze-relay", "l2tp { relay-realm example.net { stale; } }", "remote lns-retail {"},
		{"ze-exabgp", "bus { endpoint inject-routes { stale; } }", "peer transit-b {"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			got, err := siteExampleInput(tc.kind, "# site example\n"+tc.body)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, tc.context) {
				t.Fatalf("missing %q in %q", tc.context, got)
			}
			for _, marker := range []string{"# site example", "stale;"} {
				if strings.Count(got, marker) != 1 {
					t.Fatalf("expected exactly one copy of %q in %q", marker, got)
				}
			}
		})
	}
}

// VALIDATES: A complete input and every line of the embedded configs survive.
// PREVENTS: Sending an unrelated fixture block, shell command or partial input to Ze.
func TestSiteExampleInputExtraction(t *testing.T) {
	const config = "bgp {\n    router-id 192.0.2.1;\n}\n"
	const set = "set bgp router-id 192.0.2.1\n\nbroken set line\n"
	for _, tc := range []struct {
		kind, body, want string
	}{
		{"ze", config, config},
		{"ze-ci", "stdin=peer:terminator=EOF_PEER\noption=asn:value=65000\nEOF_PEER\n" +
			"stdin=ze-bgp:terminator=EOF_CONF\n" + config + "EOF_CONF\ncmd=foreground", config},
		{"ze-ci", "tmpfs=peer.conf:terminator=EOF_CONF\n" + config + "EOF_CONF", config},
		{"ze-shell", "set -euo pipefail\ncat >>\"$CONFIG_SET\" <<'EOF'\n" + set + "EOF\nexit 1", set},
	} {
		got, err := siteExampleInput(tc.kind, tc.body)
		if err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.kind, got, tc.want)
		}
	}
}

// VALIDATES: A bad label, missing context or missing delimiter returns an error.
// PREVENTS: A documentation edit passing with only the synthetic settings checked.
func TestSiteExampleInputRefusal(t *testing.T) {
	const heredoc = "cat >>out <<'EOF'\nset system host example\n"
	for _, tc := range []struct {
		kind, body string
	}{
		{"ze-unknown", "bgp {}"},
		{"ze", " \n# comment only\n"},
		{"ze-peer", "# peer transit-a {\npeer another { bus {} }"},
		{"ze-peer", "peer transit-a { # missing example\n}"},
		{"ze-rib", "bus { endpoint script-b { rib {} } }"},
		{"ze-filter", "export { final accept; }"},
		{"ze-bfd", "profile gateway {}"},
		{"ze-relay", "relay-realm example.net {}"},
		{"ze-exabgp", "bus { endpoint other {} }"},
		{"ze-ci", "stdin=peer:terminator=EOF_PEER\nbgp {}\nEOF_PEER"},
		{"ze-ci", "tmpfs=ze.conf:terminator=EOF_CONF\nbgp {}"},
		{"ze-ci", "stdin=ze:terminator=EOF_CONF\nEOF_CONF"},
		{"ze-ci", "stdin=a:terminator=EOF_CONF\nbgp {}\nEOF_CONF\nstdin=b:terminator=EOF_CONF\nbgp {}\nEOF_CONF"},
		{"ze-shell", heredoc},
		{"ze-shell", heredoc + "EOF\n" + heredoc + "EOF"},
		{"ze-shell", "cat <<'EOF'\n# nothing\nEOF"},
		{"ze-shell", "cat <<EOF\nset system host example\nEOF"},
	} {
		if _, err := siteExampleInput(tc.kind, tc.body); err == nil {
			t.Errorf("%s accepted %q", tc.kind, tc.body)
		}
	}
}
