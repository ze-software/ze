// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.

package yangglue

import (
	"testing"

	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// VALIDATES: AC-3 and AC-4, built-in participant graft conflicts refuse the build cache.
// PREVENTS: publishing declarations that collide with the bus graft at daemon startup.
func TestGenerateRefusesBuiltinParticipantBusCollision(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		output string
		target model.QualifiedName
	}{
		{"BGP peer", bgpParticipantSource, compiledBGPGo, model.QualifiedName{Module: "ze-bgp-conf", Local: "peer"}},
		{"route server", routeServerParticipantSource, "internal/component/bgp/plugins/rs/yang/compiled.go", model.QualifiedName{Module: "ze-rs-conf", Local: "route-server"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := compiledFixture(t)
			write(t, root, "internal/component/plugin/yang/ze-plugin-conf.yang", `module ze-plugin-conf {
				yang-version 1.1;
				namespace "urn:ze:plugin";
				prefix plug;
				grouping participant-bus { leaf enabled { type boolean; } }
			}`)
			writeParticipantSchemas(t, root, "", "")
			_, err := EnsureCompiled(root)
			require.NoError(t, err)
			originalGo := readCompiledFixtureFile(t, root, tc.output)
			originalManifest := readCompiledFixtureFile(t, root, compiledManifestPath)

			const collision = `leaf bus { type string; }`
			if tc.source == bgpParticipantSource {
				writeParticipantSchemas(t, root, collision, "")
			} else {
				writeParticipantSchemas(t, root, "", collision)
			}
			_, err = EnsureCompiled(root)
			var conflict *configyang.LinkConflict
			require.ErrorAs(t, err, &conflict)
			require.Equal(t, configyang.LinkDuplicateChild, conflict.Kind)
			require.Equal(t, "bus", conflict.Child)
			require.Equal(t, []model.QualifiedName{{Module: "ze-bgp-conf", Local: "bgp"}, tc.target}, conflict.Target)
			require.Equal(t, originalGo, readCompiledFixtureFile(t, root, tc.output))
			require.Equal(t, originalManifest, readCompiledFixtureFile(t, root, compiledManifestPath))
		})
	}
}

const bgpParticipantSource = "internal/component/bgp/yang/ze-bgp-conf.yang"
const routeServerParticipantSource = "internal/component/bgp/plugins/rs/yang/ze-rs-conf.yang"

func writeParticipantSchemas(t *testing.T, root, peer, routeServer string) {
	t.Helper()
	write(t, root, bgpParticipantSource, `module ze-bgp-conf {
		yang-version 1.1;
		namespace "urn:ze:bgp:conf";
		prefix bgp;
		container bgp {
			list peer {
				key name;
				leaf name { type string; }
				`+peer+`
			}
		}
	}`)
	write(t, root, routeServerParticipantSource, `module ze-rs-conf {
		yang-version 1.1;
		namespace "urn:ze:rs:conf";
		prefix rs;
		import ze-bgp-conf { prefix bgp; }
		augment "/bgp:bgp" {
			container route-server { `+routeServer+` }
		}
	}`)
}
