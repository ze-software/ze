// Design: docs/architecture/plugin/feature-gates.md -- refusing client opt-ins when owner is compiled out
//
//go:build !ze_bfd && ze_bgp && ze_ospf

package hub

// VALIDATES: AC-3 and AC-4 -- a build without ze_bfd refuses BFD client opt-in
// blocks on BGP peers, OSPF interfaces, and static next hops at parse time with
// the three-line refusal naming `bfd` and build tag `ze_bfd`, while the same
// client configurations without the `bfd` block parse cleanly.
// PREVENTS: a build compiled without BFD accepting BFD client opt-ins in the
// schema or refusing them without naming `ze_bfd`.

import (
	"strings"
	"testing"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
)

const (
	bfdCompiledOutLine = "bfd is configured by a plugin this build of ze was compiled without, so the keyword is unknown here"
	bfdFixLine         = "fix: rebuild ze with build tag ze_bfd added to its -tags list, or remove the bfd block from the config"
)

func TestBuildTag_BFD_AbsentRefusesClientOptIns(t *testing.T) {
	if pluginreg.Has("bfd") {
		t.Fatal("non-ze_bfd build: bfd plugin unexpectedly registered")
	}
	if !pluginreg.Has("bgp") {
		t.Fatal("test build requires ze_bgp so BGP peer config parses")
	}
	if !pluginreg.Has("ospf") {
		t.Fatal("test build requires ze_ospf so OSPF interface config parses")
	}

	cases := []struct {
		name         string
		withBFD      string
		withoutBFD   string
		unknownBlock string
	}{
		{
			name:         "bgp peer connection bfd",
			unknownBlock: "unknown field in connection: bfd",
			withBFD: `bgp {
	router-id 10.0.0.1;
	session {
		asn {
			local 65001;
		}
	}
	peer p1 {
		connection {
			remote {
				ip 192.0.2.1;
			}
			bfd {
				profile fast;
			}
		}
		session {
			asn {
				remote 65002;
			}
		}
	}
}
`,
			withoutBFD: `bgp {
	router-id 10.0.0.1;
	session {
		asn {
			local 65001;
		}
	}
	peer p1 {
		connection {
			remote {
				ip 192.0.2.1;
			}
		}
		session {
			asn {
				remote 65002;
			}
		}
	}
}
`,
		},
		{
			name:         "ospf interface bfd",
			unknownBlock: "unknown field in interface: bfd",
			withBFD: `ospf {
	router-id 10.0.0.1;
	interfaces {
		interface eth0 {
			area 0.0.0.0;
			bfd {
				profile fast;
			}
		}
	}
}
`,
			withoutBFD: `ospf {
	router-id 10.0.0.1;
	interfaces {
		interface eth0 {
			area 0.0.0.0;
		}
	}
}
`,
		},
		{
			name:         "static next-hop bfd",
			unknownBlock: "unknown field in hop: bfd",
			withBFD: `static {
	table default {
		route 10.0.0.0/24 {
			next {
				hop 192.0.2.1 {
					bfd {
						profile fast;
					}
				}
			}
		}
	}
}
`,
			withoutBFD: `static {
	table default {
		route 10.0.0.0/24 {
			next {
				hop 192.0.2.1 {
				}
			}
		}
	}
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := zeconfig.ParseTreeWithYANG(tc.withoutBFD, nil); err != nil {
				t.Fatalf("config without bfd unexpectedly failed to parse: %v", err)
			}

			_, err := zeconfig.ParseTreeWithYANG(tc.withBFD, nil)
			if err == nil {
				t.Fatalf("non-ze_bfd build unexpectedly accepted %s", tc.name)
			}

			msg := err.Error()
			for _, want := range []string{tc.unknownBlock, bfdCompiledOutLine, bfdFixLine} {
				if !strings.Contains(msg, want) {
					t.Errorf("parse refusal missing %q\ngot:\n%s", want, msg)
				}
			}
		})
	}
}
