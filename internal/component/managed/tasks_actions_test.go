// VALIDATES: spec-fleet-ui-9 AC-1 -- every registered fleet command whose verb is
// neither show nor monitor either creates a task through the hub task store or
// explicitly declares AnswersCallerAtOnce (and multi-device commands never declare
// AnswersCallerAtOnce); only the four named no-device commands are exempted; a
// synthetic fleet command declaring neither fails enforcement.

package managed

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestTaskCreatedForEveryAction audits all registered fleet action commands so
// new fleet mutations cannot bypass task creation or AnswersCallerAtOnce.
func TestTaskCreatedForEveryAction(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)

	disp := server.Dispatcher()

	// The four commands that intentionally act on no target devices:
	// - request fleet disable / enable act on this node's own managed flag
	// - request fleet task id cancel cancels an existing task
	// - request fleet task id retry is checked by the new linked task it creates
	exemptNoDevice := map[string]bool{
		"request fleet disable":        true,
		"request fleet enable":         true,
		"request fleet task id cancel": true,
		"request fleet task id retry":  true,
	}

	// Commands proven by their dedicated task tests to create tasks:
	createsTask := map[string]bool{
		"request fleet command label run": true, // startRelayedLabelTask (cmd_tasks_actions.go)
		"request fleet tool id run":       true, // handleFleetToolRun (cmd_tool.go)
		pathDivergenceRevert:              true, // handleDivergenceRevert -> RecordDivergenceRevertTask
		pathDivergenceAdopt:               true, // handleDivergenceAdopt -> RunDivergenceAdopt
	}

	multiDevicePaths := map[string]bool{
		"request fleet command label run": true,
		"request fleet tool id run":       true,
	}

	checkCommand := func(path string, cmd *plugindispatch.Command) error {
		words := strings.Fields(path)
		if len(words) < 2 {
			return nil
		}
		if words[0] == "show" {
			return nil
		}
		if words[0] == "monitor" {
			return nil
		}
		if !slices.Contains(words, "fleet") {
			return nil
		}
		if multiDevicePaths[path] {
			if cmd.AnswersCallerAtOnce {
				return assert.AnError
			}
		}
		if exemptNoDevice[path] {
			return nil
		}
		if cmd.AnswersCallerAtOnce {
			return nil
		}
		if createsTask[path] {
			return nil
		}
		return assert.AnError
	}

	checkedCount := 0
	for _, cmd := range disp.Commands() {
		words := strings.Fields(cmd.Name)
		if len(words) < 2 {
			continue
		}
		if words[0] == "show" {
			continue
		}
		if words[0] == "monitor" {
			continue
		}
		if slices.Contains(words, "fleet") {
			checkedCount++
			require.NoError(t, checkCommand(cmd.Name, cmd),
				"fleet action %q must either create a task or declare AnswersCallerAtOnce", cmd.Name)
		}
	}
	assert.GreaterOrEqual(t, checkedCount, 6)

	// Verify a command invented by the test with neither task creation nor AnswersCallerAtOnce is caught.
	require.Error(t, checkCommand("request fleet invented widget", &plugindispatch.Command{}))

	// Verify a multi-device command claiming AnswersCallerAtOnce is caught.
	require.Error(t, checkCommand("request fleet command label run", &plugindispatch.Command{
		AnswersCallerAtOnce: true,
	}))
}
