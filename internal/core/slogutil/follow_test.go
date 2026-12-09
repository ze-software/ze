// Design: docs/guide/logging.md -- a logger that follows a package logger swapped at run time
// Related: follow.go -- Follow, the logger under test

package slogutil

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFollowWritesThroughTheCurrentLogger proves a Follow logger built before
// its package installs a logger, and kept across a second install, writes each
// record through the logger installed last, at that logger's level, with the
// attributes and groups added to it in order.
// VALIDATES: Follow reads the current logger at each record and each Enabled.
// PREVENTS: a long-lived value (a panic guard) built once keeping the discard
// logger its package starts with, or the logger of an earlier start whose level
// `request log level` no longer reaches.
func TestFollowWritesThroughTheCurrentLogger(t *testing.T) {
	var current atomic.Pointer[slog.Logger]
	current.Store(DiscardLogger())
	followed := Follow(current.Load).With("component", "test").WithGroup("panic")

	ctx := context.Background()
	require.False(t, followed.Enabled(ctx, slog.LevelError), "a Follow logger over the discard logger is enabled")

	var first, second bytes.Buffer
	firstLevel, secondLevel := &slog.LevelVar{}, &slog.LevelVar{}
	current.Store(slog.New(slog.NewJSONHandler(&first, &slog.HandlerOptions{Level: firstLevel})))
	current.Store(slog.New(slog.NewJSONHandler(&second, &slog.HandlerOptions{Level: secondLevel})))

	secondLevel.Set(slog.LevelError)
	require.False(t, followed.Enabled(ctx, slog.LevelWarn), "the level of the logger installed last does not reach the Follow logger")
	secondLevel.Set(slog.LevelInfo)
	require.True(t, followed.Enabled(ctx, slog.LevelInfo), "the level of the logger installed last does not reach the Follow logger")

	followed.Info("contained", "task", "receive")
	require.Zero(t, first.Len(), "a record went to the logger installed first: %q", first.String())
	var line map[string]any
	require.NoError(t, json.Unmarshal(second.Bytes(), &line), "record is not one JSON line: %q", second.String())
	require.Equal(t, "test", line["component"], "an attribute added before the group is missing")
	require.Equal(t, map[string]any{"task": "receive"}, line["panic"], "the record's attribute is not inside the group")
}
