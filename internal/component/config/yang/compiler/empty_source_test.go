// Design: docs/architecture/config/yang-config-design.md -- YANG source admission.

package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoaderRefusesSourceWithoutDeclaration(t *testing.T) {
	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("valid.yang", `module valid {
		yang-version 1.1; namespace "urn:test:valid"; prefix valid;
	}`))
	require.ErrorContains(t, loader.AddModuleFromText("empty.yang", ""),
		"empty.yang: no module or submodule declaration")
	require.ErrorContains(t, loader.AddModuleFromText("comment.yang", "// no declaration"),
		"comment.yang: no module or submodule declaration")
}
