// Design: docs/architecture/hub-architecture.md -- what a start leaves out of the configuration
// Related: start_omission.go -- recordStartOmission
// Related: main_reload_auth_test.go -- reloadDriver, the server these reloads run on

package hub

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/runningconfig"
	"github.com/ze-software/ze/internal/test/yangtest"
)

const omissionProbe = "omission-probe"

// probeAsked asks what a health row asks: does the configuration ask for the
// probe component?
func probeAsked() bool {
	return runningconfig.Asks(func(tree map[string]any) bool {
		_, ok := tree[omissionProbe]
		return ok
	})
}

// VALIDATES: a block that the start left out still counts as configured. A
// refused reload keeps it counted, and an accepted reload ends it.
// PREVENTS: `show health` losing the row of a service whose block was refused
// at start, and keeping the row after the operator removed the block.
// METHOD: a probe block in the written text, absent from the running tree, and
// runReloadContext over a configuration without it.
// MUTATION: dropping ClearStartOmission from acceptPublished turns the last
// check red, and dropping the RecordStartOmission call the third.
func TestStartOmissionEndsWithAnAcceptedReload(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-test-omission-conf.yang", `module ze-test-omission-conf {
		namespace "urn:ze:test:omission";
		prefix tom;
		container omission-probe { leaf host { type string; } }
	}`))
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	clearAPIEnv(t)
	keepPublishedNameServers(t)
	require.NoError(t, zepki.Load(nil))
	runningconfig.ClearStartOmission()

	tree := nameServerTree(t.TempDir())
	config := tree.ToPluginMap()
	server, provider := reloadDriver(t, config)
	applyLoadedTreeToProvider(provider, config)
	previous := registry.GetPluginServer()
	registry.SetPluginServer(server)
	t.Cleanup(func() {
		registry.SetPluginServer(previous)
		runningconfig.ClearStartOmission()
		resetServicesNotStarted()
		require.NoError(t, zepki.Load(nil))
	})
	require.False(t, probeAsked(), "the running configuration does not hold the probe")

	written := []byte("omission-probe {\n\thost edge;\n}\n")
	recordStartOmission(written, &zeconfig.LoadConfigResult{})
	require.False(t, probeAsked(), "a start that left nothing out records nothing")

	leftOut := &zeconfig.LoadConfigResult{ExcludedBlocks: []zeconfig.ExcludedBlock{{
		Path: omissionProbe, Service: "omission probe", Cause: errors.New("a test refuses the block"),
	}}}
	recordStartOmission(written, leftOut)
	require.True(t, probeAsked(), "the operator wrote the probe and the start left it out")

	var identityErr error
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil,
		func() ([]aaa.UserCredential, error) { return nil, identityErr }, "accepted-token"))
	reload := func() error {
		return runReloadContext(t.Context(), reloadSourceCommit, server, nil, provider, nil, "",
			func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
				candidate := tree.ToPluginMap()
				return candidate, tree, nil, nil
			}, nil)
	}
	identityErr = errors.New("the login users cannot be read")
	require.ErrorIs(t, reload(), identityErr)
	require.True(t, probeAsked(), "a refused reload leaves the start's configuration in force")

	identityErr = nil
	require.NoError(t, reload())
	require.False(t, probeAsked(), "the accepted configuration holds no probe")
}

// VALIDATES: a written configuration that cannot be read again keeps every row.
// PREVENTS: a parse failure hiding a service that is down.
// MUTATION: returning before RecordStartOmission(nil) turns this red.
func TestStartOmissionKeepsRowsWhenTheTextCannotBeRead(t *testing.T) {
	server, _ := reloadDriver(t, map[string]any{})
	previous := registry.GetPluginServer()
	registry.SetPluginServer(server)
	runningconfig.ClearStartOmission()
	t.Cleanup(func() {
		registry.SetPluginServer(previous)
		runningconfig.ClearStartOmission()
	})
	require.False(t, probeAsked(), "nothing asks for the probe")

	recordStartOmission([]byte("no-such-root-of-any-schema {"), &zeconfig.LoadConfigResult{
		ExcludedBlocks: []zeconfig.ExcludedBlock{{
			Path: omissionProbe, Service: "omission probe", Cause: errors.New("a test refuses the block"),
		}},
	})
	require.True(t, probeAsked(), "nobody can tell what the operator wrote")
}
