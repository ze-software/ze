package commit

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
)

// VALIDATES: AC-4 — cmd/commit threads ctx.Instance through start, list, show,
// and end so same-named commits ("batch1") in default and VRF "red" stay
// isolated, default responses omit network-instance, and doctor messages name
// the VRF for named-instance open commits.
// PREVENTS: named route commit handlers from colliding across network instances.
func TestCommitHandlersNetworkInstanceIsolation(t *testing.T) {
	defCtx := newTestContext(&mockReactor{})
	redCtx := *defCtx
	redCtx.Instance = "red"

	requireMap := func(resp *plugin.Response) plugin.Map {
		t.Helper()
		m, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "expected plugin.Map response data, got %T", resp.Data)
		return m
	}

	resp, err := handleCommit(defCtx, commandtest.Args("start", "batch1"))
	require.NoError(t, err)
	defData := requireMap(resp)
	_, hasInst := defData[jsonKeyNetworkInstance]
	assert.False(t, hasInst, "default start must omit network-instance")

	resp, err = handleCommit(&redCtx, commandtest.Args("start", "batch1"))
	require.NoError(t, err)
	redData := requireMap(resp)
	assert.Equal(t, "red", redData[jsonKeyNetworkInstance])

	// List in each instance sees only its own commit.
	defList, err := handleCommit(defCtx, commandtest.Args("list"))
	require.NoError(t, err)
	assert.Equal(t, 1, requireMap(defList)["count"])

	redList, err := handleCommit(&redCtx, commandtest.Args("list"))
	require.NoError(t, err)
	assert.Equal(t, 1, requireMap(redList)["count"])

	// Show in each instance returns its own metadata.
	defShow, err := handleCommit(defCtx, commandtest.Args("show", "batch1"))
	require.NoError(t, err)
	_, hasDefShowInst := requireMap(defShow)[jsonKeyNetworkInstance]
	assert.False(t, hasDefShowInst)

	redShow, err := handleCommit(&redCtx, commandtest.Args("show", "batch1"))
	require.NoError(t, err)
	assert.Equal(t, "red", requireMap(redShow)[jsonKeyNetworkInstance])

	// End red does not close default.
	_, err = handleCommit(&redCtx, commandtest.Args("end", "batch1"))
	require.NoError(t, err)

	redListAfter, err := handleCommit(&redCtx, commandtest.Args("list"))
	require.NoError(t, err)
	assert.Equal(t, 0, requireMap(redListAfter)["count"])

	defShowAfter, err := handleCommit(defCtx, commandtest.Args("show", "batch1"))
	require.NoError(t, err)
	assert.Equal(t, "batch1", requireMap(defShowAfter)[jsonKeyCommit])

	// Doctor message mentions network-instance for named VRF open commit.
	msg := formatOpenCommitMessage(transaction.OpenCommit{
		NetworkInstance: "red",
		Name:            "batch1",
		Age:             2 * time.Minute,
		Queued:          1,
	})
	assert.Contains(t, msg, "in network-instance red")
}
