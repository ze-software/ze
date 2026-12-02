// Design: docs/architecture/api/process-protocol.md -- redistevents drain disposition coverage
// Related: all.go -- links every compiled-in plugin and route producer
//
// VALIDATES: in the full build linking internal/component/plugin/all, the
// redistevents registry holds "ospf", "bgp", and "isis" (control: an empty or
// reduced registry fails); every registered protocol declares a valid drain
// disposition (`drained by <plugin>` or `no drain: <reason>`); and every
// `drained by <plugin>` names a plugin present in the static registry.
// PREVENTS: a new route-producing protocol registering without a stop-drain
// disposition, or naming a nonexistent plugin in `drained by`.

package all

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/redistevents"
)

func TestRedistRegistryDeclaresDrain(t *testing.T) {
	require.NoError(t, redistevents.CheckDrainDispositions())

	disps := redistevents.DrainDispositions()
	require.NotEmpty(t, disps, "redistevents registry is empty")

	byName := make(map[string]redistevents.DrainDisposition, len(disps))
	for _, entry := range disps {
		byName[entry.Name] = entry.Disposition
	}

	// Control assertion: an empty or reduced registry fails loudly.
	for _, required := range []string{"bgp", "isis", "ospf"} {
		_, present := byName[required]
		require.Truef(t, present,
			"control: expected protocol %q in redistevents registry (run with full feature build tags)", required)
	}

	registeredPlugins := make(map[string]bool)
	for _, reg := range registry.AllWithoutYANG() {
		registeredPlugins[reg.Name] = true
	}

	for _, entry := range disps {
		assert.Truef(t, entry.Disposition.IsValid(),
			"protocol %q has no valid drain disposition (%s)", entry.Name, entry.Disposition.String())
		if !entry.Disposition.IsDrained() {
			continue
		}
		pluginName := entry.Disposition.Plugin()
		assert.Truef(t, registeredPlugins[pluginName],
			"protocol %q declares drained by %q, which is not in the static plugin registry",
			entry.Name, pluginName)
	}
}
