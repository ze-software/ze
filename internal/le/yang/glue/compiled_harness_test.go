// Design: docs/architecture/config/yang-config-design.md -- YANG for built-in test plugins.

package yangglue

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGenerateIncludesOnlyCompiledTestPluginSchemas(t *testing.T) {
	root := compiledFixture(t)
	const fixture = "internal/test/plugins/sample/yang/"
	const external = "internal/test/external/sample/yang/"
	const testdata = "internal/test/plugins/sample/testdata/yang/"
	write(t, root, fixture+"ze-sample-conf.yang", `module ze-sample-conf {
		namespace "urn:ze:test:sample";
		prefix sample;
		container sample { leaf enabled { type boolean; } }
	}`)
	write(t, root, external+"external.yang", "malformed YANG for a parser fixture")
	write(t, root, testdata+"negative.yang", "malformed YANG for a parser fixture")

	_, err := WriteCompiled(root)
	require.NoError(t, err)
	require.Contains(t, readCompiledFixtureFile(t, root, fixture+registerFileName),
		"configyang.RegisterCompiledModule(ZeSampleConf)")
	require.NoFileExists(t, filepath.Join(root, external, compiledFileName))
	require.NoFileExists(t, filepath.Join(root, testdata, compiledFileName))
}
