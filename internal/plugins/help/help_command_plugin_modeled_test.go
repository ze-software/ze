//go:build ze_container

// VALIDATES: AC-3 for a plugin command the YANG model DOES describe. The
// container plugin declares the restart under the path of its YANG command
// node, `request container restart name`, so the catalog publishes it once,
// from that node, with the model's authored long help and a usage line that
// repeats the last keyword as the leaf name (`name <name>`).
// PREVENTS: three regressions. The first version of this enumeration published
// the plugin's one-line summary over the model's authored help, and it set the
// usage line from command.Usage, which answers nil for a node with no wire
// method and so replaced a good invocation form with "". The third is the usage
// line itself: the catalog published `request container restart` as a
// complete command while the restart needs a container's name. That entry was
// the plugin's declaration of a path short of the node's keyword; the plugin
// now declares the node's own path, so the catalog MUST name no such entry.
//
// Tagged ze_container because `request container restart` is behind that gate.
// The normal unit run carries every feature tag (internal/le/go/toolchain,
// Toolchain.TestTags).

package help_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/help"
)

func TestHelpCommandKeepsTheModelHelpOfAPluginCommand(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderHelpCommandJSON(&out, nil))

	var entries []help.CommandEntry
	require.NoError(t, json.Unmarshal(out.Bytes(), &entries))

	const path = "request container restart name"
	const incomplete = "request container restart"
	found := false
	for _, entry := range entries {
		assert.NotEqual(t, incomplete, entry.Path,
			"the catalog publishes %q, which names no container, as a complete command", incomplete)
		if entry.Path != path {
			continue
		}
		found = true
		assert.NotEmpty(t, entry.Description, "%q lost the long help its node declares", path)
		assert.Equal(t, "request container restart name <name>", entry.Usage,
			"%q published a usage line the command does not answer to", path)
	}
	if !found {
		t.Fatalf("the catalog names no %q", path)
	}
}
