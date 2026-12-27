// Design: docs/guide/bfd.md -- a client opting into BFD needs BFD running
//
// The goal is the owner decision of 2026-10-12: an OSPF interface with
// `bfd { enabled true }` opts into BFD, so a candidate config whose bfd section
// is absent or sets `enabled false` is refused at commit, and the refusal names
// every interface still opting in, on both address families. The method runs
// the OSPF commit check over the sections a commit delivers: the ospf section
// and the bfd section OSPF reads.
// VALIDATES: a BFD opt-in is refused at commit while bfd is absent or disabled.
// PREVENTS: BFD removed from under a protected client, which then runs unmonitored.
package ospf

import (
	"strings"
	"testing"

	// The bfd plugin registers the real enabled check (api.CheckOptIns).
	_ "github.com/ze-software/ze/internal/component/bfd"
)

const ospfBFDOptInConfig = `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},` +
	`"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"enabled":"true"}},"eth1":{"area":"0"}}},` +
	`"address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},` +
	`"interfaces":{"interface":{"eth2":{"area":"0","bfd":{"enabled":"true"}}}}}}}}`

func TestOSPFCommitRefusesBFDOptInWithoutBFD(t *testing.T) {
	cases := []struct {
		name    string
		bfd     string
		refusal string
	}{
		{"bfd running", `{"bfd":{}}`, ""},
		{"bfd disabled", `{"bfd":{"enabled":"false"}}`, "bfd { enabled false }"},
		{"no bfd section", "", "the config has no bfd section"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sections := []configSection{{Root: "ospf", Data: ospfBFDOptInConfig}}
			if tc.bfd != "" {
				sections = append(sections, configSection{Root: "bfd", Data: tc.bfd})
			}
			cfg, err := parseOSPFConfig(sections, nil)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			err = checkBFDOptIns(cfg, sections)
			if tc.refusal == "" {
				if err != nil {
					t.Fatalf("commit refused with BFD running: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.refusal) {
				t.Fatalf("commit error = %v, want %q", err, tc.refusal)
			}
			for _, iface := range []string{"ospf interface eth0", "interface eth2"} {
				if !strings.Contains(err.Error(), iface) {
					t.Errorf("commit error = %v, want %q named", err, iface)
				}
			}
			if strings.Contains(err.Error(), "eth1") {
				t.Errorf("commit error = %v names eth1, which does not opt in", err)
			}
		})
	}
}

// VALIDATES: spec-yang-feature-opt-in-missing-build-refusal AC-16 -- an OSPF
// interface (OSPFv2, OSPFv3, or named network instance) naming an undefined BFD
// profile is refused at commit naming the profiles that exist, and one naming a
// passive BFD profile is refused per RFC 5881 Section 3; a defined active
// profile, a bare `bfd {}` (BFD defaults), and a suspended `bfd { enabled false }`
// are accepted.
// PREVENTS: an OSPF interface committing with an undefined or passive BFD
// profile that would fail only at runtime when the neighbor reaches Full.
func TestOSPFBFDProfileCommitCheck(t *testing.T) {
	const bfdWithProfiles = `{"bfd":{"profile":{"fast":{"detect-multiplier":"3"},"quiet":{"passive":"true"}}}}`

	cases := []struct {
		name      string
		rootPath  string
		ospfJSON  string
		wantError []string
	}{
		{
			name:     "v2 defined profile accepted",
			ospfJSON: `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"profile":"fast"}}}}}}`,
		},
		{
			name:     "v2 bare bfd block uses defaults and is accepted",
			ospfJSON: `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{}}}}}}`,
		},
		{
			name:     "v2 disabled bfd skips profile check",
			ospfJSON: `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"enabled":"false","profile":"typo"}}}}}}`,
		},
		{
			name:      "v2 undefined profile refused naming existing profiles",
			ospfJSON:  `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"profile":"typo"}}}}}}`,
			wantError: []string{"ospf interface eth0", `profile "typo" is not defined`, "fast"},
		},
		{
			name:      "v2 passive profile refused for single-hop",
			ospfJSON:  `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"profile":"quiet"}}}}}}`,
			wantError: []string{"ospf interface eth0", `profile "quiet" sets passive`},
		},
		{
			name:      "v6 undefined profile refused naming address-family and interface",
			ospfJSON:  `{"ospf":{"router-id":"10.0.0.1","address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth2":{"area":"0","bfd":{"profile":"typo"}}}}}}}}`,
			wantError: []string{"ospf address-family ipv6-unicast interface eth2", `profile "typo" is not defined`, "fast"},
		},
		{
			name:      "v6 passive profile refused for single-hop",
			ospfJSON:  `{"ospf":{"router-id":"10.0.0.1","address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth2":{"area":"0","bfd":{"profile":"quiet"}}}}}}}}`,
			wantError: []string{"ospf address-family ipv6-unicast interface eth2", `profile "quiet" sets passive`},
		},
		{
			name:      "named instance undefined profile refused naming instance path",
			rootPath:  "network instance red ospf",
			ospfJSON:  `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth1":{"area":"0","bfd":{"profile":"typo"}}}}}}`,
			wantError: []string{"network instance red ospf interface eth1", `profile "typo" is not defined`, "fast"},
		},
		{
			name:      "named instance passive profile refused naming instance path",
			rootPath:  "network instance red ospf",
			ospfJSON:  `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth1":{"area":"0","bfd":{"profile":"quiet"}}}}}}`,
			wantError: []string{"network instance red ospf interface eth1", `profile "quiet" sets passive`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sections := []configSection{
				{Root: "ospf", Data: tc.ospfJSON},
				{Root: "bfd", Data: bfdWithProfiles},
			}
			cfg, err := parseOSPFConfig(sections, nil)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			err = checkBFDOptInsWithPath(cfg, tc.rootPath, sections)
			if len(tc.wantError) == 0 {
				if err != nil {
					t.Fatalf("unexpected commit refusal: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected commit refusal containing %v, got nil", tc.wantError)
			}
			for _, sub := range tc.wantError {
				if !strings.Contains(err.Error(), sub) {
					t.Errorf("commit error = %v, want %q", err, sub)
				}
			}
		})
	}
}
