// Design: docs/architecture/config/yang-config-design.md -- cold compiler benchmark stages.

package compiler_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// VALIDATES: AC-19. Cold pattern stages compile every expression again after
// ForgetCompiledPatterns, and repeated compilation still reuses the cache.
// PREVENTS: A pattern stage measurement that times cache hits.
func TestForgetCompiledPatternsEmptiesTheCache(t *testing.T) {
	patterns := []string{"[a-z]+-forget-test", "[0-9]+-forget-test"}
	cached := make([]*regexp.Regexp, len(patterns))
	for i, pattern := range patterns {
		first, err := yang.CompilePattern(pattern)
		require.NoError(t, err)
		again, err := yang.CompilePattern(pattern)
		require.NoError(t, err)
		require.Same(t, first, again, "before clearing %q", pattern)
		cached[i] = first
	}

	yang.ForgetCompiledPatterns()

	for i, pattern := range patterns {
		fresh, err := yang.CompilePattern(pattern)
		require.NoError(t, err)
		require.NotSame(t, cached[i], fresh, "after clearing %q", pattern)
		again, err := yang.CompilePattern(pattern)
		require.NoError(t, err)
		require.Same(t, fresh, again, "after rebuilding %q", pattern)
	}
}
