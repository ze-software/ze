// Design: docs/architecture/config/syntax.md -- default-only key parser diagnostics inside network instance bgp
// Related: parser_default_only.go -- defaultOnlyInstanceKeyRefusal

package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/core/opererr"
)

// defaultOnlyBGPTestSchema models top-level `bgp` with router-global blocks
// (`as-notation`, `drain-on-shutdown`, `bmp`, `ls-export`, `epe`,
// `healthcheck`, `rpki`, `route-server`) alongside `/network/instance/*/bgp`
// carrying only the shared per-instance grouping.
const defaultOnlyBGPTestYANG = `module test-bgp-vrf-default-only-conf {
	namespace "urn:test:bgp-vrf-default-only";
	prefix t;

	grouping bgp-instance-config {
		leaf router-id { type string; }
		container session {
			container asn {
				leaf local { type uint32; }
			}
		}
	}

	container bgp {
		leaf as-notation {
			type enumeration {
				enum asplain;
				enum asdot;
			}
		}
		leaf drain-on-shutdown { type uint32; }
		container bmp { leaf enabled { type boolean; } }
		container ls-export { leaf enabled { type boolean; } }
		container epe { leaf enabled { type boolean; } }
		container healthcheck { leaf enabled { type boolean; } }
		container rpki { leaf enabled { type boolean; } }
		container route-server { leaf worker-queue-size { type uint32; } }
		uses bgp-instance-config;
	}

	container network {
		list instance {
			key name;
			leaf name { type string; }
			leaf table { type uint32; }
			container bgp {
				uses bgp-instance-config;
			}
		}
	}
}`

func buildDefaultOnlyBGPTestSchema(t *testing.T) *Schema {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleFromText("test-bgp-vrf-default-only-conf.yang", defaultOnlyBGPTestYANG))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	schema, err := schemaFromResolved(resolved)
	require.NoError(t, err)
	return schema
}

// TestDefaultOnlyKeyNamedInInstance verifies that router-global / default-only
// BGP keys placed inside `network instance <name> bgp` produce an operator
// refusal preserving `"unknown field in bgp: <key>"`, naming the full path,
// stating `"<key> runs in the default instance only"`, and offering the exact
// `delete` fix, while a genuine typo keeps its closest-key suggestion.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-20 -- default-only key parser
// diagnostic derived from schema lookup at top-level bgp.
// PREVENTS: misleading plain unknown-field errors on router-global BGP blocks
// inside VRFs, or breaking vrf-bgp-yang-config-validate.ci steps 6-13.
func TestDefaultOnlyKeyNamedInInstance(t *testing.T) {
	schema := buildDefaultOnlyBGPTestSchema(t)

	defaultOnlyKeys := []struct {
		key  string
		body string
		set  string
	}{
		{"bmp", "bmp { enabled true; }", "set network instance red bgp bmp enabled true"},
		{"ls-export", "ls-export { enabled true; }", "set network instance red bgp ls-export enabled true"},
		{"epe", "epe { enabled true; }", "set network instance red bgp epe enabled true"},
		{"healthcheck", "healthcheck { enabled true; }", "set network instance red bgp healthcheck enabled true"},
		{"drain-on-shutdown", "drain-on-shutdown 30;", "set network instance red bgp drain-on-shutdown 30"},
		{"rpki", "rpki { enabled true; }", "set network instance red bgp rpki enabled true"},
		{"route-server", "route-server { worker-queue-size 2048; }", "set network instance red bgp route-server worker-queue-size 2048"},
	}

	for _, tc := range defaultOnlyKeys {
		t.Run("brace/"+tc.key, func(t *testing.T) {
			cfg := "network {\n\tinstance red {\n\t\ttable 1001;\n\t\tbgp {\n\t\t\trouter-id 192.0.2.1;\n\t\t\t" + tc.body + "\n\t\t}\n\t}\n}\n"
			_, err := NewParser(schema).Parse(cfg)
			require.Error(t, err)
			assert.True(t, RefusesUnknownNode(err), "must remain an unknown-node refusal")
			assert.Contains(t, err.Error(), "unknown field in bgp: "+tc.key)
			assert.Contains(t, err.Error(), "network instance red bgp "+tc.key)
			assert.Contains(t, err.Error(), tc.key+" runs in the default instance only")
			assert.Contains(t, err.Error(), "fix: delete network instance red bgp "+tc.key)

			opErr, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "default-only refusal must carry *opererr.Error")
			assert.Equal(t, "delete network instance red bgp "+tc.key, opErr.Fix())
		})

		t.Run("set/"+tc.key, func(t *testing.T) {
			_, err := NewSetParser(schema).Parse(tc.set)
			require.Error(t, err)
			assert.True(t, RefusesUnknownNode(err))
			assert.Contains(t, err.Error(), "unknown field in bgp: "+tc.key)
			assert.Contains(t, err.Error(), "network instance red bgp "+tc.key)
			assert.Contains(t, err.Error(), tc.key+" runs in the default instance only")
			assert.Contains(t, err.Error(), "fix: delete network instance red bgp "+tc.key)
		})
	}

	// A genuine typo inside network instance red bgp does NOT exist at
	// top-level bgp, so it keeps its normal closest-key suggestion.
	typoCfg := "network {\n\tinstance red {\n\t\ttable 1001;\n\t\tbgp {\n\t\t\trouter-idd 192.0.2.1;\n\t\t}\n\t}\n}\n"
	_, err := NewParser(schema).Parse(typoCfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown field in bgp: router-idd (did you mean router-id?)")
	assert.NotContains(t, err.Error(), "runs in the default instance only")
}

// TestASNotationRouterGlobalOnly verifies AC-46: `as-notation asdot` is
// accepted at top-level `bgp` and refused inside `network instance red bgp` by
// the default-only key diagnostic naming the full path and delete fix.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-46 -- as-notation stays
// router-global under top-level bgp only.
// PREVENTS: as-notation inside a VRF producing a generic typo error or being
// silently accepted.
func TestASNotationRouterGlobalOnly(t *testing.T) {
	schema := buildDefaultOnlyBGPTestSchema(t)

	topValid := "bgp {\n\tas-notation asdot;\n\trouter-id 192.0.2.1;\n}\nnetwork {\n\tinstance red {\n\t\ttable 1001;\n\t\tbgp {\n\t\t\trouter-id 192.0.2.2;\n\t\t}\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(topValid)
	require.NoError(t, err)
	val, ok := tree.GetContainer("bgp").Get("as-notation")
	require.True(t, ok)
	assert.Equal(t, "asdot", val)

	inVRF := "network {\n\tinstance red {\n\t\ttable 1001;\n\t\tbgp {\n\t\t\trouter-id 192.0.2.2;\n\t\t\tas-notation asdot;\n\t\t}\n\t}\n}\n"
	_, err = NewParser(schema).Parse(inVRF)
	require.Error(t, err)
	text := err.Error()
	assert.True(t, strings.Contains(text, "unknown field in bgp: as-notation"), "got: %s", text)
	assert.True(t, strings.Contains(text, "network instance red bgp as-notation: as-notation runs in the default instance only"), "got: %s", text)
	assert.True(t, strings.Contains(text, "fix: delete network instance red bgp as-notation"), "got: %s", text)
}
