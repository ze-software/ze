// VALIDATES: spec-fleet-ui-9 WP 5 -- ExtractHubConfig returns a zero plugin.HubConfig
// when bus/hub is absent, seeds DefaultHubTasksConfig when bus/hub omits tasks,
// parses explicit bus/hub/tasks max-finished overrides (1, 200, 384), and refuses
// 0 and 385 (or invalid strings) through both YANG loading and raw extraction.
// PREVENTS: non-zero HubConfig with no bus/hub block, omitted tasks retention
// defaulting to 0, or invalid max-finished bounds passing validation.

package config

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

func TestHubTasksConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub-tasks.conf")

	t.Run("absent bus hub returns zero HubConfig", func(t *testing.T) {
		hub, err := ExtractHubConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, plugin.HubConfig{}, hub)
	})

	t.Run("server without tasks block gets defaults", func(t *testing.T) {
		result, err := LoadConfig(hubLabelConfig(""), path, nil)
		require.NoError(t, err)

		hub, err := ExtractHubConfig(result.Tree)
		require.NoError(t, err)
		assert.Equal(t, plugin.DefaultHubTasksConfig(), hub.Tasks)
	})

	t.Run("empty tasks block preserves default", func(t *testing.T) {
		result, err := LoadConfig("bus { hub { tasks { } } }", path, nil)
		require.NoError(t, err)

		hub, err := ExtractHubConfig(result.Tree)
		require.NoError(t, err)
		assert.Equal(t, plugin.DefaultHubTasksConfig(), hub.Tasks)
	})

	t.Run("explicit max-finished overrides including boundaries", func(t *testing.T) {
		for _, want := range []int{1, 200, 384} {
			cfgText := `bus {
				hub {
					server central {
						client edge-01 { secret ` + labelTestSecret + `; }
					}
					tasks {
						max-finished ` + strconv.Itoa(want) + `;
					}
				}
			}`
			result, err := LoadConfig(cfgText, path, nil)
			require.NoError(t, err)

			hub, err := ExtractHubConfig(result.Tree)
			require.NoError(t, err)
			assert.Equal(t, plugin.HubTasksConfig{MaxFinished: want}, hub.Tasks)
		}
	})

	t.Run("YANG range bounds enforced for 0 and 385", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			leaf string
		}{
			{"below min (0)", "max-finished 0;"},
			{"above max (385)", "max-finished 385;"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := LoadConfig("bus { hub { tasks { "+tc.leaf+" } } }", path, nil)
				require.Error(t, err)
			})
		}
	})

	t.Run("ExtractHubConfig refuses invalid and out-of-range raw tree values", func(t *testing.T) {
		makeTree := func(val string) *Tree {
			root := NewTree()
			bus := NewTree()
			hub := NewTree()
			tasks := NewTree()
			tasks.Set("max-finished", val)
			hub.SetContainer("tasks", tasks)
			bus.SetContainer("hub", hub)
			root.SetContainer("bus", bus)
			return root
		}

		for _, tc := range []struct {
			name    string
			val     string
			wantErr string
		}{
			{"non-integer", "abc", "set bus hub tasks max-finished 200"},
			{"below min", "0", "set bus hub tasks max-finished 1"},
			{"above max", "385", "set bus hub tasks max-finished 384"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := ExtractHubConfig(makeTree(tc.val))
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})
}
