//go:build linux && !ze_appliance

// Design: docs/architecture/hub-architecture.md -- reload host mutation deferral
// Related: main_reload.go -- runReloadContext
//
// Ze writes resolv.conf on Linux only, and never on the appliance.

package hub

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

// TestRunReloadDefersHostMutationsUntilAfterPromotion proves that host-side
// reload effects (such as applyResolvConf) run only after candidate promotion
// succeeds, never before.
//
// VALIDATES: a failed promoteReloadCandidate leaves host-side state (resolv.conf)
// on the accepted configuration instead of the rejected candidate.
// PREVENTS: a rolled-back commit mutating host state (resolv.conf, tuning,
// hostname, schedulers) before promotion confirms acceptance.
func TestRunReloadDefersHostMutationsUntilAfterPromotion(t *testing.T) {
	keepPublishedNameServers(t)
	resetAAABundleForTest(t)
	clearAPIEnv(t)
	t.Cleanup(func() {
		stopArchiveScheduler()
		stopSmartManager()
		_ = zepki.Load(nil)
	})
	require.NoError(t, zepki.Load(nil))

	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")
	running := nameServerTree(dir, "192.0.2.1")
	srv, cp := reloadDriver(t, running.ToPluginMap())
	cp.SetRoot("system", map[string]any{"authentication": map[string]any{}})
	resolveCandidate := liveLocalUsers(nil, func() ([]authz.UserConfig, error) {
		return liveConfigUsers(cp)
	}, nil)
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil, resolveCandidate, "accepted-token"))

	configPath := filepath.Join(dir, "router.conf")
	store := newTestStore(t, dir)
	oldStamp := "20261017-090000.000"
	require.NoError(t, store.WriteFile(configPath, []byte("active-file"), 0o600))
	require.NoError(t, store.WriteVersion(configPath, []byte("active-version"), mustParseReloadStamp(t, oldStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigActive, oldStamp)
	loadTree := func(tree *zeconfig.Tree) func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			pluginMap := tree.ToPluginMap()
			return pluginMap, tree, nil, nil
		}
	}

	// Accepted reload promotes and applies resolv.conf.
	_, err := storage.WriteCandidateVersion(store, configPath, []byte("accepted"), mustParseReloadStamp(t, "20261017-100000.000"))
	require.NoError(t, err)
	err = runReloadContext(t.Context(), reloadSourceCommit, srv, nil, cp, store, configPath,
		loadTree(nameServerTree(dir, "198.51.100.1")), nil)
	require.NoError(t, err)
	written, err := os.ReadFile(resolvPath)
	require.NoError(t, err, "accepted reload must write resolv.conf")
	assert.Contains(t, string(written), "nameserver 198.51.100.1")

	// Failed promotion rolls back and must NOT overwrite resolv.conf with candidate.
	_, err = storage.WriteCandidateVersion(store, configPath, []byte("refused"), mustParseReloadStamp(t, "20261017-110000.000"))
	require.NoError(t, err)
	err = runReloadContext(t.Context(), reloadSourceCommit, srv, nil, cp, failAcquireStorage{Storage: store}, configPath,
		loadTree(nameServerTree(dir, "203.0.113.99")), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "promote candidate")
	// The committer is told the change was not saved, why, and what to run.
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "a promotion failure must answer an operator error, got %T: %v", err, err)
	assert.Contains(t, refusal.Problem(), "could not be saved")
	assert.Contains(t, refusal.Why(), "puts back the config it ran before")
	assert.Equal(t, "run ze doctor, fix what it reports (disk space, store integrity), then apply the change again", refusal.Fix())

	afterFailure, err := os.ReadFile(resolvPath)
	require.NoError(t, err)
	assert.Contains(t, string(afterFailure), "nameserver 198.51.100.1", "accepted resolver entry must remain after failed promotion")
	assert.NotContains(t, string(afterFailure), "203.0.113.99", "rejected candidate must not mutate resolv.conf before promotion")
}
