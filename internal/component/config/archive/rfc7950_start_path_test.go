// Design: docs/architecture/config/yang-config-design.md -- Validation
// Related: ../service_blocks.go -- excludeInvalidServiceBlocks, which decides what a start does with each refusal
// Related: ../rfc7950_datastore_test.go -- the strict loader, which refuses the whole configuration
//
// `ze start` reads its configuration through ReadConfigForStart
// (cmd/ze/hub/main.go::runYANGConfig). The cases here drive that function. They
// are in this package because it registers the service block system/archive[*], and
// it links config/system, which registers the closed block that they use. The test
// binary of package config must not link either: with them come rules that refuse
// the texts of other tests there.
package archive_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/config/archive" // registers the service block system/archive[*]
	_ "github.com/ze-software/ze/internal/component/config/system"  // registers the closed block system/rir/delegation-source[*]/url
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
	_ "github.com/ze-software/ze/internal/component/plugin/yang" // declares bus endpoint
)

const (
	startPathHost   = "start-path-host"
	startPathSystem = "system"
	startPathOnsite = "onsite"
	// startPathRefusedTimeout is a string, which is all that the YANG type of
	// the leaf asks for. The archive-timeout ze:validate rule refuses it.
	startPathRefusedTimeout = "start-refused-timeout"
)

// startPathConfig is a host name and two archive entries. The entry onsite is
// always valid, and the entry offsite holds the timeout of the case.
func startPathConfig(timeout string) string {
	return `system {
	host ` + startPathHost + `;
	archive ` + startPathOnsite + ` {
		timeout 30s;
	}
	archive offsite {
		timeout ` + timeout + `;
	}
}
`
}

// startPathFile is the name of the configuration. Nothing reads or writes it.
func startPathFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "start.conf")
}

// startPathText serializes tree to the text that a configuration file holds.
func startPathText(t *testing.T, tree *config.Tree) string {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	return config.Serialize(tree, schema)
}

// requireStartPathHost checks that tree holds the host name.
func requireStartPathHost(t *testing.T, tree *config.Tree) {
	t.Helper()
	system := tree.GetContainer(startPathSystem)
	require.NotNil(t, system, "the tree holds the system section")
	host, held := system.Get("host")
	require.True(t, held, "the tree holds a host name")
	require.Equal(t, startPathHost, host)
}

// startPathArchives answers the timeout of each archive entry in tree.
func startPathArchives(t *testing.T, tree *config.Tree) map[string]string {
	t.Helper()
	system := tree.GetContainer(startPathSystem)
	require.NotNil(t, system, "the tree holds the system section")
	timeouts := make(map[string]string)
	for name, entry := range system.GetList("archive") {
		timeout, held := entry.Get("timeout")
		require.True(t, held, "archive %s holds a timeout", name)
		timeouts[name] = timeout
	}
	return timeouts
}

// VALIDATES: a start runs all of a configuration that every rule accepts. The
// tree of the start is compared with the tree of the parser, which applies no
// ze:validate rule and leaves nothing out.
// PREVENTS: a start that leaves out a valid block, which the negative tests
// below cannot see.
//
// RFC 7950 Section 8.1: "The running configuration datastore MUST always be valid."
//
// RFC requirement: RFC7950-8.1-2 positive -- ReadConfigForStart, the loader of `ze start`, answers for a valid text the same configuration as the parser alone, its host name and both archive entries included, and reports no block as left out.
func TestRFC7950StartRunsAValidConfigWhole(t *testing.T) {
	text := startPathConfig("45s")

	result, err := config.ReadConfigForStart(text, startPathFile(t), nil)
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Empty(t, result.ExcludedBlocks, "no block is left out")
	assert.Empty(t, result.ExcludedDataPlane, "no data-plane feature is left out")
	assert.Equal(t, map[string]string{startPathOnsite: "30s", "offsite": "45s"}, startPathArchives(t, result.Tree))
	requireStartPathHost(t, result.Tree)

	parsed, err := config.ParseTreeForValidation(text)
	require.NoError(t, err)
	assert.Equal(t, startPathText(t, parsed), startPathText(t, result.Tree), "the start runs the whole text")
}

// VALIDATES: a start does not run a service block that a ze:validate rule
// refuses. It runs the rest, and it says what it left out and why. The rest is
// then given to the strict loader, which accepts it, so the running
// configuration breaks no rule that the strict loader checks.
// PREVENTS: a start that runs the refused value, or that reports the block as
// left out and runs it all the same.
//
// RFC requirement: RFC7950-8.1-2 negative -- ReadConfigForStart, for a text whose archive entry offsite holds a timeout that the archive-timeout ze:validate rule refuses, answers a tree with the host name and the valid entry onsite and without offsite. ExcludedBlocks holds system/archive[offsite] with the refused value in its cause, and LoadConfig accepts the serialized tree.
func TestRFC7950StartLeavesOutARefusedServiceBlock(t *testing.T) {
	path := startPathFile(t)

	result, err := config.ReadConfigForStart(startPathConfig(startPathRefusedTimeout), path, nil)
	require.NoError(t, err)
	require.NotNil(t, result)

	onsiteAlone := map[string]string{startPathOnsite: "30s"}
	assert.Equal(t, onsiteAlone, startPathArchives(t, result.Tree), "the start runs the valid entry and not the refused one")
	requireStartPathHost(t, result.Tree)

	require.Len(t, result.ExcludedBlocks, 1)
	block := &result.ExcludedBlocks[0]
	assert.Equal(t, "system/archive[offsite]", block.Path)
	assert.Equal(t, "config archive offsite", block.Service)
	assert.Empty(t, block.KeptEffect, "the block is left out, not kept")
	assert.ErrorContains(t, block.Cause, startPathRefusedTimeout)

	strict, err := config.LoadConfig(startPathText(t, result.Tree), path, nil)
	require.NoError(t, err, "the strict loader accepts what the start runs")
	assert.Equal(t, onsiteAlone, startPathArchives(t, strict.Tree))
	requireStartPathHost(t, strict.Tree)
}

// VALIDATES: a start runs nothing when the refused value belongs to no service
// block, because Ze cannot tell what it may leave out. The bus endpoint has no
// registered block.
// PREVENTS: a start that runs a refused value because no block owns it.
//
// RFC requirement: RFC7950-8.1-2 negative -- ReadConfigForStart, for a text whose bus endpoint p1 names the internal plugin "no-such-plugin-here", answers ErrCustomValidation naming that value, and no configuration.
func TestRFC7950StartRefusesAValueWithNoService(t *testing.T) {
	const refused = "no-such-plugin-here"
	text := startPathConfig("45s") + `bus {
	endpoint p1 {
		internal ` + refused + `
	}
}
`
	result, err := config.ReadConfigForStart(text, startPathFile(t), nil)
	require.Error(t, err, "the start ran a refused value")
	require.ErrorIs(t, err, config.ErrCustomValidation)
	require.ErrorContains(t, err, refused)
	require.Nil(t, result, "no configuration comes with the refusal")
}

// VALIDATES: a start keeps a closed block that a ze:validate rule refuses, and
// reports it with what it does until it is corrected. The strict loader refuses
// the same text, so this start runs a configuration that is not valid. That is
// why this test has no tag for the rule of RFC 7950 Section 8.1, and why the row
// of that rule in standards/rfc/short/rfc7950.md is partial.
// PREVENTS: a start that removes a closed block, which would permit more.
func TestRFC7950StartKeepsARefusedClosedBlock(t *testing.T) {
	// Plain HTTP to another host: the YANG pattern of the leaf accepts it, and
	// the delegation-source-url ze:validate rule refuses it.
	const refused = "http://mirror.example.com/delegated-ripencc-extended-latest"
	const text = `system {
	host ` + startPathHost + `;
	rir {
		delegation-source ripencc {
			url "` + refused + `";
			source-address auto;
		}
	}
}
`
	path := startPathFile(t)

	result, err := config.ReadConfigForStart(text, path, nil)
	require.NoError(t, err)
	require.NotNil(t, result)
	requireStartPathHost(t, result.Tree)

	rir := result.Tree.GetContainerPath("system/rir")
	require.NotNil(t, rir, "the section stays in the tree")
	source := rir.GetList("delegation-source")["ripencc"]
	require.NotNil(t, source, "the entry stays in the tree")
	location, held := source.Get("url")
	require.True(t, held, "the url stays in the tree")
	assert.Equal(t, refused, location)

	require.Len(t, result.ExcludedBlocks, 1)
	block := &result.ExcludedBlocks[0]
	assert.Equal(t, "system/rir/delegation-source[ripencc]/url", block.Path)
	assert.Equal(t, "keeps this entry without downloading its delegation file", block.KeptEffect)
	assert.ErrorContains(t, block.Cause, "mirror.example.com")

	_, err = config.LoadConfig(text, path, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation, "the strict loader refuses what this start runs")
}
