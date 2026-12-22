// Design: docs/contributing/gh-pages.md -- preserve the published routing settings.
package site

import (
	"strings"
	"testing"
)

// PREVENTS: moving an excerpt outside the session or checking a replacement setting.
func TestSiteRoutingSessionContext(t *testing.T) {
	for _, tc := range []struct{ kind, body, before string }{
		{"ze-routing-session", "session {\n  family { stale; }\n}", "session {\n" + siteRoutingASN},
		{"ze-routing-family", "family { stale; }", siteRoutingASN},
		{"ze-routing-capability", "capability { stale; }", siteRoutingFamilies},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			body := "# keep this comment\n" + tc.body
			got, err := siteExampleInput(tc.kind, body)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, "peer transit-a {") || !strings.Contains(got, tc.before) ||
				strings.Count(got, "session {") != 1 || strings.Count(got, siteRoutingASN) != 1 {
				t.Fatalf("missing or duplicated session context in %q", got)
			}
			if tc.kind == "ze-routing-session" {
				got = strings.Replace(got, "\n"+siteRoutingASN+"\n", "", 1)
			}
			if strings.Count(got, body) != 1 {
				t.Fatalf("lost the original excerpt %q in %q", body, got)
			}
		})
	}
}

// VALIDATES: the exact policy and import rule reach Ze with the required protocols.
func TestSiteRoutingRedistributionContext(t *testing.T) {
	for _, tc := range []struct {
		kind, destination, source string
		context                   []string
	}{
		{"ze-routing-redist-bgp", "bgp", "static", []string{"peer transit-a {"}},
		{"ze-routing-redist-ospf", "ospf", "static", []string{"ospf {", "interface eth0 { area 0.0.0.0;"}},
		{"ze-routing-redist-bgp-isis", "isis", "bgp", []string{"peer transit-a {", "net 49.0001.0000.0000.0001.00;"}},
		{"ze-routing-redist-bgp-isis-ospf", "ospf", "bgp", []string{"peer transit-a {", "isis {", "ospf {", "address-family { ipv6 {"}},
		{"ze-routing-redist-bgp-pppoe", "bgp", "pppoe", []string{"peer transit-a {", "ethernet eth0 {", "pppoe { enabled true; interface eth0 {"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			body := "# import policy\npolicy { statement accept-all { rule any { action accept; } } }\n" +
				"redistribute {\n  destination " + tc.destination + " { import " + tc.source + " { filters [ accept-all ]; } }\n}\n"
			got, err := siteExampleInput(tc.kind, body)
			if err != nil {
				t.Fatal(err)
			}
			before, ok := strings.CutSuffix(got, body)
			if !ok || strings.Contains(before, "redistribute {") {
				t.Fatalf("expected the original rules once at the end of %q", got)
			}
			for _, setting := range tc.context {
				if !strings.Contains(before, setting) {
					t.Errorf("missing %q in %q", setting, before)
				}
			}
		})
	}
}

// VALIDATES: each protocol receives its prerequisites beside the published drain setting.
// PREVENTS: validating a drain excerpt after one protocol disappears from it.
func TestSiteRoutingDrainContext(t *testing.T) {
	const body = "# drain\nbgp { drain-on-shutdown 15; }\nospf { drain-on-shutdown stale; }\nisis { drain-on-shutdown 17; }\n"
	got, err := siteExampleInput("ze-routing-drain", body)
	if err != nil {
		t.Fatal(err)
	}
	const want = "# drain\nbgp {\nrouter-id 192.0.2.1;\n drain-on-shutdown 15; }\n" +
		"ospf {\nrouter-id 10.0.0.1;\n" + siteOSPFArea + "\n drain-on-shutdown stale; }\n" +
		"isis {\nnet 49.0001.0000.0000.0001.00;\n drain-on-shutdown 17; }\n"
	if got != want {
		t.Fatalf("drain input %q, want %q", got, want)
	}
	for _, removed := range []string{
		"bgp { drain-on-shutdown 15; }\n",
		"ospf { drain-on-shutdown stale; }\n",
		"isis { drain-on-shutdown 17; }\n",
	} {
		if _, err := siteExampleInput("ze-routing-drain", strings.Replace(body, removed, "", 1)); err == nil {
			t.Errorf("accepted the excerpt without %q", removed)
		}
	}
}

// PREVENTS: a comment, empty rule or obsolete label validating only the synthetic peer.
func TestSiteRoutingContextRefusals(t *testing.T) {
	for _, tc := range []struct{ kind, body string }{
		{"ze-routing-session", "# session {\nfamily { stale; }"},
		{"ze-routing-family", "family { }"},
		{"ze-routing-capability", "session { stale; }"},
		{"ze-routing-redist-bgp", "# redistribute {\npolicy { statement test { default deny; } }"},
		{"ze-routing-redist-ospf", "redistribute {\n# removed\n}"},
		{"ze-routing-redist-bgp-unknown", "redistribute { destination bgp { import static; } }"},
	} {
		if _, err := siteExampleInput(tc.kind, tc.body); err == nil {
			t.Errorf("%s accepted %q", tc.kind, tc.body)
		}
	}
}
