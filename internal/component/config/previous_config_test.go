// Design: docs/architecture/config/yang-config-design.md -- a commit whose previous configuration cannot be read
// Related: previous_config.go -- ParsePreviousForValidation, which this file judges
// Related: schema_lists.go -- ListsUnder, which this file judges

package config

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: a commit on a previous configuration that cannot be read is
// accepted, and the log says that nothing compared the two. A previous one that
// can be read, or is empty, logs nothing.
// PREVENTS: a check that needs the earlier configuration and that is left out in
// silence, as if the commit removed nothing.
//
// MUTATION: remove the call of logUncomparedCommit from
// VerifyPluginConfigContentTransition, and the first log is empty. Return a tree
// and no text from ParsePreviousForValidation, and it is too.
func TestCommitOnUnreadablePreviousConfigIsLogged(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	var log bytes.Buffer
	saved := applyEnvLogger
	applyEnvLogger = func() *slog.Logger { return slog.New(slog.NewTextHandler(&log, nil)) }
	t.Cleanup(func() { applyEnvLogger = saved })
	const candidate = `bgp { router-id 1.2.3.4; }`

	require.NoError(t, VerifyPluginConfigContentTransition(`not valid config`, candidate))
	assert.Contains(t, log.String(), "level=WARN")
	assert.Contains(t, log.String(), "the previous configuration cannot be read, so Ze did not compare this commit with it")
	assert.Contains(t, log.String(), "code=config-plugin-verify")

	log.Reset()
	require.NoError(t, VerifyPluginConfigContentTransition(`bgp { router-id 1.2.3.3; }`, candidate))
	require.NoError(t, VerifyPluginConfigContentTransition("", candidate))
	assert.Empty(t, log.String())
}

// VALIDATES: ListsUnder answers the lists under a container, sorted, and leaves
// out its leaves and containers. A path that is no container is an error.
// PREVENTS: a check that finds no interface kind and takes that for a
// configuration with no interface.
//
// MUTATION: drop the comparison with NodeList, and router-id is an answer. Drop
// the sort, and the order can differ.
func TestListsUnder(t *testing.T) {
	lists, err := ListsUnder("bgp")
	require.NoError(t, err)
	assert.IsIncreasing(t, lists)
	assert.Contains(t, lists, "peer")
	assert.Contains(t, lists, "group")
	assert.NotContains(t, lists, "router-id")
	assert.NotContains(t, lists, "session")

	_, err = ListsUnder("bgp/peer")
	require.ErrorContains(t, err, "not a container")
	_, err = ListsUnder("no-such-root")
	require.Error(t, err)
}
