// Design: docs/architecture/plugin/plugin-system.md -- the data-plane writer boot adds
// Related: startup_autoload.go -- ConfigDataPlane, appendDataPlaneWriterWithReason

package server

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestUnregisteredDataPlaneSelectorIsReported runs the config-path selection of
// a boot whose build registers no data-plane selector.
//
// VALIDATES: ConfigDataPlane answers a refusal with its cause, and boot answers
// that refusal when a route producer needs a writer. A plugin that needs no
// writer still starts.
// PREVENTS: a selector nobody registered read as "no data plane", which refuses
// the start with the empty name of a data plane.
// MUTATION: drop the DataPlaneRefusal branch of appendDataPlaneWriterWithReason.
func TestUnregisteredDataPlaneSelectorIsReported(t *testing.T) {
	registerExplicitProducerFixtures(t) // It registers no selector.

	plane, refusal := ConfigDataPlane(map[string]any{"interface": map[string]any{"backend": explicitPlane}})
	require.NotNil(t, refusal)
	require.Empty(t, plane)
	require.ErrorIs(t, refusal, config.ErrNoPrimaryDataPlane)

	bootWith := func(path string) *Server {
		return &Server{
			config: &ServerConfig{
				ConfigNeedHolds:  holdsForEmptyConfig,
				ConfiguredPaths:  []string{path},
				DataPlane:        plane,
				DataPlaneRefusal: refusal,
			},
			registry:      plugin.NewPluginRegistry(),
			loadedPlugins: make(map[string]bool),
		}
	}
	_, err := bootWith(explicitProducerRoot).getConfigPathPlugins()
	require.ErrorIs(t, err, config.ErrNoPrimaryDataPlane)

	require.False(t, registry.NeedsDataPlane(explicitWriter))
	started, err := bootWith(explicitWriterRoot).getConfigPathPlugins()
	require.NoError(t, err)
	require.NotEmpty(t, started, "a plugin that needs no data plane starts without a selector")
}

// TestReloadReportsAnUnregisteredDataPlaneSelector adds the section of a route
// producer at a reload, in a build that registers no data-plane selector.
//
// VALIDATES: the reload is refused with the reason the start gives.
// PREVENTS: a reload refused with the empty name of a data plane.
// MUTATION: in judgeReloadWriters, drop the `if refusal != nil` block.
func TestReloadReportsAnUnregisteredDataPlaneSelector(t *testing.T) {
	registerExplicitProducerFixtures(t) // It registers no selector.

	s := newReloadWriterTestServer(t, nil, nil)
	newTree := map[string]any{explicitProducerRoot: map[string]any{}}
	_, err := s.selectReloadAutoLoadWithReasons(map[string]any{}, newTree, []string{explicitProducerRoot}, nil, nil, true)
	require.ErrorIs(t, err, config.ErrNoPrimaryDataPlane)
}

// TestUnreadDataPlaneFixFollowsItsCause proves that only a build with no
// selector is told to change the build.
//
// VALIDATES: each cause gets a fix that can repair it.
// PREVENTS: an operator told to install another build for a selector this build
// has and could not read.
// MUTATION: drop the errors.Is condition of unreadDataPlane.
func TestUnreadDataPlaneFixFollowsItsCause(t *testing.T) {
	require.Contains(t, unreadDataPlane(config.ErrNoPrimaryDataPlane).Fix(), "interface component")
	require.Equal(t, "ze config validate", unreadDataPlane(errors.New("selector leaf not found")).Fix())
}
