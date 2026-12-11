// VALIDATES: every flag the YANG tools read is declared under the root path
//            and the local-data path alike, with the value it takes.
// PREVENTS: a local route that refuses undeclared flags refusing a flag the
//           handler reads, and `--min-prefix <n>` judged as a word of the
//           command because its value was not declared.

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/registry"
)

func TestYANGToolFlagsAreDeclaredOnBothPaths(t *testing.T) {
	for _, tc := range []struct {
		tool       string
		flag       string
		takesValue bool
	}{
		{"tree", "--commands", false},
		{"tree", "--config", false},
		{"completion", "--min-prefix", true},
		{"doc", "--list", false},
	} {
		for _, path := range []string{"yang " + tc.tool, "show yang " + tc.tool} {
			flag, declared := registry.CommandFlag(path, tc.flag)
			require.True(t, declared, "%s does not declare %s", path, tc.flag)
			require.Equal(t, tc.takesValue, flag.TakesValue(), "%s %s", path, tc.flag)
		}
	}
}
