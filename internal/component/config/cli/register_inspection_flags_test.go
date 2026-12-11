// VALIDATES: the flags the `show config` local-data handlers read are declared
//            under the path the local routes judge, with the value each takes,
//            and a handler that reads none declares none; `config import
//            --name` takes the word after it, as cmd_import.go reads it.
// PREVENTS: a local route that refuses undeclared flags refusing
//           `show config dump --strip-private` or `show config fmt --check`,
//           a flag declared on a path whose handler would drop it, and a
//           value-taking flag whose value is judged as a word of the command.

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/registry"
)

func TestShowConfigHandlersDeclareTheFlagsTheyRead(t *testing.T) {
	for _, tc := range []struct {
		path       string
		flag       string
		takesValue bool
	}{
		{"show config dump", "--strip-private", false},
		{"show config fmt", "-w", false},
		{"show config fmt", "--check", false},
		{"show config fmt", "--diff", false},
		{"show config fmt", "--user", true},
		{"show config graph", "--user", true},
		{"config import", "--name", true},
	} {
		flag, declared := registry.CommandFlag(tc.path, tc.flag)
		require.True(t, declared, "%s does not declare %s", tc.path, tc.flag)
		require.Equal(t, tc.takesValue, flag.TakesValue(), "%s %s", tc.path, tc.flag)
	}

	// dataDump reads --strip-private alone; --user is the root's.
	_, declared := registry.CommandFlag("show config dump", "--user")
	require.False(t, declared, "show config dump reads no --user")
	for _, path := range []string{
		"show config validation", "show config diff", "show config history",
		"show config list", "show config cat",
	} {
		require.Empty(t, registry.CommandFlags(path), "%s reads no flag", path)
	}
}
