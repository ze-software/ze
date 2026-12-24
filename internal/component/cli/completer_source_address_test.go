// Design: docs/architecture/config/yang-config-design.md -- source-address completion offers auto and listener

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

// TestSourceAddressCompletesAuto checks that editor completion offers auto for
// zt:source-address and both auto and listener for zt:listener-source-address.
//
// VALIDATES: A-1 -- union of address type and enumeration completes in the editor.
// PREVENTS: operators receiving no completion hint for auto or listener.
func TestSourceAddressCompletesAuto(t *testing.T) {
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(yang.RegisteredCompiledModules()...))
	require.NoError(t, loader.AddModuleFromText("ze-test-source-complete-conf", `module ze-test-source-complete-conf {
		namespace "urn:ze:test:source-complete";
		prefix tsc;
		import ze-types { prefix zt; }

		container test-source-complete {
			container outbound {
				uses zt:source-address;
			}
			container listener-aware {
				uses zt:listener-source-address;
			}
		}
	}`))
	resolved, err := loader.Resolve()
	require.NoError(t, err)

	c := &Completer{schema: resolved}

	outbound := c.Complete(nil, "set test-source-complete outbound source-address ", nil)
	require.NotEmpty(t, outbound)
	assert.Equal(t, "auto", outbound[0].Text)
	assert.NotEmpty(t, outbound[0].ShortHelp)

	aware := c.Complete(nil, "set test-source-complete listener-aware source-address ", nil)
	texts := make([]string, 0, len(aware))
	for _, item := range aware {
		texts = append(texts, item.Text)
	}
	assert.Contains(t, texts, "auto")
	assert.Contains(t, texts, "listener")
}
