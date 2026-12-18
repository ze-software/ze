// Design: docs/architecture/wire/nlri.md -- `ze plugin bgp-nlri-srpolicy`

package srpolicy

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: `--nlri` prints the decoded policy as JSON, a list for a section
// of two, one line for each NLRI with `--text`, and refuses a malformed section
// on stderr with exit 1 and an empty stdout.
// PREVENTS: a decode that prints a partial answer, or exits 0 over a refusal.
func TestRunCLIDecode(t *testing.T) {
	var out, errOut bytes.Buffer
	require.Equal(t, 0, RunCLIDecode(wireIPv4Policy, "ipv4/sr-policy", false, &out, &errOut))
	require.Empty(t, errOut.String())
	var one map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &one))
	require.InDelta(t, 100, one[fieldColor], 0)
	require.Equal(t, "10.0.0.1", one[fieldEndpoint])

	out.Reset()
	require.Equal(t, 0, RunCLIDecode(wireIPv4Policy+wireIPv4PolicyB, "ipv4/sr-policy", false, &out, &errOut))
	var two []map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &two))
	require.Len(t, two, 2)
	require.Equal(t, "10.0.0.3", two[1][fieldEndpoint])

	out.Reset()
	require.Equal(t, 0, RunCLIDecode(wireIPv4Policy+wireIPv4PolicyB, "ipv4/sr-policy", true, &out, &errOut))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	require.Contains(t, lines[0], "10.0.0.1")
	require.Contains(t, lines[1], "10.0.0.3")

	out.Reset()
	require.Equal(t, 1, RunCLIDecode("5800", "ipv4/sr-policy", false, &out, &errOut))
	require.Empty(t, out.String())
	require.Contains(t, errOut.String(), "length 88 bits")
}

// VALIDATES: the registered handler runs the engine, which refuses to start
// without the hub token a forked plugin is given.
// PREVENTS: the stub that returned 0 at once, so `process separate;` started a
// process that ended before it connected.
func TestCLIHandlerRunsTheEngine(t *testing.T) {
	reg := registry.Lookup("bgp-nlri-srpolicy")
	require.NotNil(t, reg)
	require.Equal(t, 0, reg.CLIHandler([]string{"--features"}))
	require.Equal(t, 1, reg.CLIHandler(nil))
}
