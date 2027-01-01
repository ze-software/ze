// Design: docs/architecture/testing/runner-architecture.md -- unit test for stop-device/start-device server control hook

package webtesting

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServerControlActions(t *testing.T) {
	t.Parallel()

	b := newBrowser("https://127.0.0.1:0")
	err := executeAction(b, &WBAction{Kind: "stop-device"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires a server control hook")

	var called []string
	ctx := WithServerControl(t.Context(), func(_ context.Context, action string, values map[string]string) error {
		called = append(called, action+":"+values["name"])
		return nil
	})
	b.ctx = ctx

	require.NoError(t, executeAction(b, &WBAction{Kind: "stop-device", Values: map[string]string{"name": "edge-01"}}))
	require.NoError(t, executeAction(b, &WBAction{Kind: "start-device"}))
	require.NoError(t, executeAction(b, &WBAction{Kind: "push-config"}))
	require.NoError(t, executeAction(b, &WBAction{Kind: "push-rejected-config"}))
	require.NoError(t, executeAction(b, &WBAction{Kind: "push-relay-config"}))
	assert.Equal(t, []string{"stop-device:edge-01", "start-device:", "push-config:", "push-rejected-config:", "push-relay-config:"}, called)
}
