// Design: docs/architecture/config/syntax.md -- misplaced-block parse hints, bus rib validation, and on-exit preservation
// Related: misplaced_block.go -- MustRegisterMisplacedBlock and RegisterMisplacedBlockForTest
// Related: bus_validate.go -- parseSingleEndpointConfig, checkBusBlockConflictResolved, mergeBusBlocks

package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestMisplacedBlockHintBothParsers verifies that a registered misplaced-block
// hint fires in both hierarchical brace syntax and set syntax on both
// containers and list entries, naming the line and replacement without using
// retired-leaf or closest-key wording.
//
// VALIDATES: MustRegisterMisplacedBlock hooks ContainerNode and ListNode in
// schemaFromResolved and surfaces at parseContainer, parseListFieldBlock, and
// SetParser.movedFieldHint.
// PREVENTS: Falling back to "is no longer a leaf of" or "did you mean" when an
// operator writes a forbidden block under a parent node.
func TestMisplacedBlockHintBothParsers(t *testing.T) {
	restoreContainer := RegisterMisplacedBlockForTest(
		[]string{"bus", "hub"},
		"rib",
		"bus { participant <path> { rib { to disable; } } }",
	)
	t.Cleanup(restoreContainer)

	restoreList := RegisterMisplacedBlockForTest(
		[]string{"bus", "hub", "server"},
		"rib",
		"bus { participant <path> { rib { to disable; } } }",
	)
	t.Cleanup(restoreList)

	schema, err := YANGSchema()
	require.NoError(t, err)

	cases := []struct {
		name      string
		braceCfg  string
		setCfg    string
		wantParts []string
	}{
		{
			name: "container parent",
			braceCfg: `bus {
	hub {
		rib {
			to disable;
		}
	}
}
`,
			setCfg: "set bus hub rib to disable\n",
			wantParts: []string{
				"rib is not allowed under bus hub",
				"bus { participant <path> { rib { to disable; } } }",
			},
		},
		{
			name: "list parent",
			braceCfg: `bus {
	hub {
		server local {
			rib {
				to disable;
			}
		}
	}
}
`,
			setCfg: "set bus hub server local rib to disable\n",
			wantParts: []string{
				"rib is not allowed under bus hub server",
				"bus { participant <path> { rib { to disable; } } }",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, form := range []struct {
				label string
				parse func() error
			}{
				{"brace", func() error { _, pErr := NewParser(schema).Parse(tc.braceCfg); return pErr }},
				{"set", func() error { _, pErr := NewSetParser(schema).Parse(tc.setCfg); return pErr }},
			} {
				t.Run(form.label, func(t *testing.T) {
					parseErr := form.parse()
					require.Error(t, parseErr)
					msg := parseErr.Error()
					assert.Contains(t, msg, "line ")
					for _, part := range tc.wantParts {
						assert.Contains(t, msg, part)
					}
					assert.False(t, strings.Contains(msg, "is no longer a leaf of"), "misplaced block must not use retired-leaf phrasing: %s", msg)
					assert.False(t, strings.Contains(msg, "did you mean"), "misplaced block must not fall back to closest-key guess: %s", msg)
				})
			}
		})
	}
}

// TestBusRIBValidationAndConflictRules verifies that bus endpoint and central
// participant rib blocks parse, validate, merge cleanly when complementary, and
// refuse conflicting explicit values under Refusal 6.
//
// VALIDATES: Valid rib blocks under bus > endpoint and bus > participant pass
// ValidateBusConfig; complementary to/from merge cleanly; conflicting explicit
// values on the same participant fail with Refusal 6.
// PREVENTS: Rejecting valid bus rib syntax or silently dropping Refusal 6
// conflicts on rib settings.
func TestBusRIBValidationAndConflictRules(t *testing.T) {
	registerBusTestPlugins(t)

	schema, err := YANGSchema()
	require.NoError(t, err)

	validCfg := `
bus {
	endpoint producer {
		external {
			run "/usr/bin/true";
		}
		rib {
			to disable;
			from enable;
		}
	}
	participant /bus/endpoint/producer {
		rib {
			to disable;
			from enable;
		}
	}
}
`
	tree, err := NewParser(schema).Parse(validCfg)
	require.NoError(t, err)
	require.NoError(t, ValidateBusConfig(tree))

	busCfg, err := plugin.ExtractBusConfigFromMap(tree.ToMap())
	require.NoError(t, err)
	assert.Equal(t, plugin.BusRIBDisable, busCfg.Endpoints["producer"].RIB.To)
	assert.Equal(t, plugin.BusRIBEnable, busCfg.Endpoints["producer"].RIB.From)
	assert.Equal(t, plugin.BusRIBDisable, busCfg.Participants["/bus/endpoint/producer"].Block.RIB.To)
	assert.Equal(t, plugin.BusRIBEnable, busCfg.Participants["/bus/endpoint/producer"].Block.RIB.From)

	// Complementary explicit fields (to on endpoint, from on participant) merge cleanly.
	complementaryCfg := `
bus {
	endpoint producer {
		external {
			run "/usr/bin/true";
		}
		rib {
			to disable;
		}
	}
	participant /bus/endpoint/producer {
		rib {
			from disable;
		}
	}
}
`
	compTree, err := NewParser(schema).Parse(complementaryCfg)
	require.NoError(t, err)
	require.NoError(t, ValidateBusConfig(compTree))

	// Conflicting explicit fields on the same participant are refused by Refusal 6.
	conflictCfg := `
bus {
	endpoint producer {
		external {
			run "/usr/bin/true";
		}
		rib {
			to disable;
		}
	}
	participant /bus/endpoint/producer {
		rib {
			to enable;
		}
	}
}
`
	conflictTree, err := NewParser(schema).Parse(conflictCfg)
	require.NoError(t, err)
	conflictErr := ValidateBusConfig(conflictTree)
	require.Error(t, conflictErr)
	opErr, ok := errors.AsType[*opererr.Error](conflictErr)
	require.True(t, ok, "Refusal 6 must return an *opererr.Error")
	assert.Contains(t, opErr.Error(), "rib > to")
	assert.Contains(t, opErr.Error(), "disable")
	assert.Contains(t, opErr.Error(), "enable")
}

// TestEndpointOnExitPreservesExplicitWithdrawVsOmitted verifies that
// ExtractPluginsFromTree preserves an operator-written `on-exit withdraw;` as
// "withdraw" while keeping an omitted `on-exit` leaf as "".
//
// VALIDATES: A-5 distinction between omitted on-exit ("") and explicit
// on-exit withdraw ("withdraw") in parseSingleEndpointConfig and YANG schema.
// PREVENTS: Collapsing explicit on-exit withdraw into omitted or injecting a
// schema default that overrides runtime exit disposition.
func TestEndpointOnExitPreservesExplicitWithdrawVsOmitted(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)

	cfg := `
bus {
	endpoint omitted-ep {
		external {
			run "/usr/bin/true";
		}
	}
	endpoint withdraw-ep {
		external {
			run "/usr/bin/true";
			on-exit withdraw;
		}
	}
	endpoint keep-ep {
		external {
			run "/usr/bin/true";
			on-exit keep;
		}
	}
}
`
	tree, err := NewParser(schema).Parse(cfg)
	require.NoError(t, err)

	eps, err := ExtractPluginsFromTree(tree)
	require.NoError(t, err)
	require.Len(t, eps, 3)

	byName := make(map[string]plugin.PluginConfig, len(eps))
	for _, ep := range eps {
		byName[ep.Name] = ep
	}
	assert.Equal(t, "", byName["omitted-ep"].OnExit, "omitted on-exit must stay empty so runtime exit disposition applies")
	assert.Equal(t, plugin.OnExitWithdraw, byName["withdraw-ep"].OnExit, "explicit on-exit withdraw must stay \"withdraw\" to override runtime disposition")
	assert.Equal(t, plugin.OnExitKeep, byName["keep-ep"].OnExit)
}
