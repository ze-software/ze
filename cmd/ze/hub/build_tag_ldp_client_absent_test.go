// Design: docs/architecture/plugin/feature-gates.md -- refusing OSPF ldp-sync when LDP is compiled out
//
//go:build !ze_ldp && ze_ospf

package hub

// VALIDATES: AC-6 -- a build with ze_ospf and without ze_ldp refuses OSPF
// interface `ldp-sync` at parse time with the three-line refusal naming
// `ldp-sync` and build tag `ze_ldp`, while the same interface without
// `ldp-sync` parses cleanly.
// PREVENTS: a build compiled without LDP accepting `ldp-sync` and holding an
// OSPF link at maximum cost forever.

import (
	"strings"
	"testing"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
)

func TestBuildTag_LDP_AbsentRefusesOSPFLDPSync(t *testing.T) {
	if pluginreg.Has("ldp") {
		t.Fatal("non-ze_ldp build: ldp plugin unexpectedly registered")
	}
	if !pluginreg.Has("ospf") {
		t.Fatal("test build requires ze_ospf so OSPF interface config parses")
	}

	const withoutLDPSync = `ospf {
	router-id 10.0.0.1;
	interfaces {
		interface eth0 {
			area 0.0.0.0;
		}
	}
}
`
	const withLDPSync = `ospf {
	router-id 10.0.0.1;
	interfaces {
		interface eth0 {
			area 0.0.0.0;
			ldp-sync {
				enabled true;
			}
		}
	}
}
`

	if _, err := zeconfig.ParseTreeWithYANG(withoutLDPSync, nil); err != nil {
		t.Fatalf("OSPF interface without ldp-sync unexpectedly failed to parse: %v", err)
	}

	_, err := zeconfig.ParseTreeWithYANG(withLDPSync, nil)
	if err == nil {
		t.Fatal("non-ze_ldp build unexpectedly accepted OSPF interface ldp-sync")
	}

	msg := err.Error()
	wants := []string{
		"unknown field in interface: ldp-sync",
		"ldp-sync is configured by a plugin this build of ze was compiled without, so the keyword is unknown here",
		"fix: rebuild ze with build tag ze_ldp added to its -tags list, or remove the ldp-sync block from the config",
	}
	for _, want := range wants {
		if !strings.Contains(msg, want) {
			t.Errorf("parse refusal missing %q\ngot:\n%s", want, msg)
		}
	}
}
