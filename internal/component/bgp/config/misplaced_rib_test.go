// Design: docs/architecture/config/syntax.md -- AC-19 misplaced rib block parse refusal on BGP nodes
// Related: register.go -- MustRegisterMisplacedBlock registrations for BGP paths

package bgpconfig_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/config"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
)

// TestMisplacedRIBUnderBGPNodesRefused verifies AC-19: writing bus rib rules
// (`rib { to ...; }` or `rib { from ...; }`) under bgp, bgp > peer,
// bgp > group, bgp > group > peer, or inside any of their bus blocks is refused
// in both brace and set syntax, naming the line and pointing to
// bus { participant <path> { rib { to disable; } } }.
//
// VALIDATES: C-13 / AC-19 parse-time refusal of bus rib exchange rules under
// all BGP schema paths (both under existing bgp/.../rib containers and under
// bgp/.../bus blocks) in hierarchical and set-format parsers.
// PREVENTS: Leaking rib into participant-bus or giving misleading retired-leaf
// or closest-key hints when an operator writes bus rib rules under bgp.
func TestMisplacedRIBUnderBGPNodesRefused(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	const wantFix = "bus { participant <path> { rib { to disable; } } }"

	cases := []struct {
		name       string
		braceCfg   string
		setCfg     string
		wantParent string
	}{
		{
			name: "bgp rib to",
			braceCfg: `bgp {
	rib {
		to disable;
	}
}
`,
			setCfg:     "set bgp rib to disable\n",
			wantParent: "to is not allowed under bgp rib",
		},
		{
			name: "bgp rib from",
			braceCfg: `bgp {
	rib {
		from disable;
	}
}
`,
			setCfg:     "set bgp rib from disable\n",
			wantParent: "from is not allowed under bgp rib",
		},
		{
			name: "bgp peer rib to",
			braceCfg: `bgp {
	peer edge1 {
		rib {
			to disable;
		}
	}
}
`,
			setCfg:     "set bgp peer edge1 rib to disable\n",
			wantParent: "to is not allowed under bgp peer rib",
		},
		{
			name: "bgp peer rib from",
			braceCfg: `bgp {
	peer edge1 {
		rib {
			from disable;
		}
	}
}
`,
			setCfg:     "set bgp peer edge1 rib from disable\n",
			wantParent: "from is not allowed under bgp peer rib",
		},
		{
			name: "bgp group rib to",
			braceCfg: `bgp {
	group transit {
		rib {
			to disable;
		}
	}
}
`,
			setCfg:     "set bgp group transit rib to disable\n",
			wantParent: "to is not allowed under bgp group rib",
		},
		{
			name: "bgp group peer rib to",
			braceCfg: `bgp {
	group transit {
		peer edge1 {
			rib {
				to disable;
			}
		}
	}
}
`,
			setCfg:     "set bgp group transit peer edge1 rib to disable\n",
			wantParent: "to is not allowed under bgp group peer rib",
		},
		{
			name: "bgp peer bus rib",
			braceCfg: `bgp {
	peer edge1 {
		bus {
			rib {
				to disable;
			}
		}
	}
}
`,
			setCfg:     "set bgp peer edge1 bus rib to disable\n",
			wantParent: "rib is not allowed under bgp peer bus",
		},
		{
			name: "bgp group bus rib",
			braceCfg: `bgp {
	group transit {
		bus {
			rib {
				to disable;
			}
		}
	}
}
`,
			setCfg:     "set bgp group transit bus rib to disable\n",
			wantParent: "rib is not allowed under bgp group bus",
		},
		{
			name: "bgp group peer bus rib",
			braceCfg: `bgp {
	group transit {
		peer edge1 {
			bus {
				rib {
					to disable;
				}
			}
		}
	}
}
`,
			setCfg:     "set bgp group transit peer edge1 bus rib to disable\n",
			wantParent: "rib is not allowed under bgp group peer bus",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, form := range []struct {
				label string
				parse func() error
			}{
				{"brace", func() error { _, pErr := config.NewParser(schema).Parse(tc.braceCfg); return pErr }},
				{"set", func() error { _, pErr := config.NewSetParser(schema).Parse(tc.setCfg); return pErr }},
			} {
				t.Run(form.label, func(t *testing.T) {
					parseErr := form.parse()
					require.Error(t, parseErr)
					msg := parseErr.Error()
					assert.Contains(t, msg, "line ")
					assert.Contains(t, msg, tc.wantParent)
					assert.Contains(t, msg, wantFix)
					assert.False(t, strings.Contains(msg, "is no longer a leaf of"), "must not use retired-leaf wording: %s", msg)
					assert.False(t, strings.Contains(msg, "did you mean"), "must not fall back to closest-key guess: %s", msg)
				})
			}
		})
	}
}
