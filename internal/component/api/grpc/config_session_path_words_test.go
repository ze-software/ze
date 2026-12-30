// Design: docs/architecture/api/architecture.md -- gRPC config session path words
// Related: server.go -- SetConfig, DeleteConfig, validateGRPCConfigPath

package grpc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

type recordingPathEditor struct {
	sets    [][]string
	deletes [][]string
	value   string
	diff    string
}

func (e *recordingPathEditor) SetValue(path []string, key, value string) error {
	words := make([]string, 0, len(path)+1)
	words = append(words, path...)
	words = append(words, key)
	e.sets = append(e.sets, words)
	e.value = value
	e.diff = "+changed\n"
	return nil
}

func (e *recordingPathEditor) DeleteByPath(fullPath []string) error {
	words := make([]string, len(fullPath))
	copy(words, fullPath)
	e.deletes = append(e.deletes, words)
	e.diff = "-deleted\n"
	return nil
}

func (e *recordingPathEditor) EnableDeltaTracking()              {}
func (e *recordingPathEditor) Diff() string                      { return e.diff }
func (e *recordingPathEditor) ClearCandidate() error             { return nil }
func (e *recordingPathEditor) MarkCommittedContent(string) error { return nil }
func (e *recordingPathEditor) Discard() error                    { return nil }
func (e *recordingPathEditor) OriginalContent() string           { return "" }
func (e *recordingPathEditor) WorkingContent() string            { return "" }
func (e *recordingPathEditor) CommitDelta(sourceaccess.CommitOrigin, func(string, string) error) ([]string, error) {
	return nil, nil
}
func (e *recordingPathEditor) VerifyDelta(sourceaccess.CommitOrigin, func(string, string) error) (previous, candidate string, err error) {
	return "", "", nil
}

func (e *recordingPathEditor) StageDeltaCandidate(time.Time, sourceaccess.CommitOrigin, func(string, string) error) (string, string, []string, error) {
	return "", "v1", nil, nil
}
func (e *recordingPathEditor) LockoutConfigMaps() (map[string]any, map[string]any, error) {
	return nil, nil, nil
}

// VALIDATES: AC-40 and AC-42 for gRPC config sessions: keys holding dots,
// slashes, and colons arrive as single words; empty words and single dotted
// words are refused with InvalidArgument and the repeated path fix.
// PREVENTS: gRPC splitting IP address keys or accepting legacy dotted paths.
func TestConfigSessionPathWords(t *testing.T) {
	editor := &recordingPathEditor{}
	cfg := startTestServerWithSessionFactory(t, "secret", func() (api.ConfigEditor, error) {
		return editor, nil
	})
	md := metadata.Pairs("authorization", "Bearer secret")
	ctx := metadata.NewOutgoingContext(t.Context(), md)

	sessResp, err := cfg.EnterSession(ctx, &zepb.Empty{})
	require.NoError(t, err)
	id := sessResp.GetSessionId()

	cases := []struct {
		name  string
		words []string
	}{
		{"dotted ipv4 key", []string{"system", "name-server", "192.0.2.53", "source-address"}},
		{"slash key", []string{"policy", "prefix-list", "edge/in", "description"}},
		{"colon ipv6 key", []string{"system", "name-server", "2001:db8::53", "source-address"}},
	}
	for _, tc := range cases {
		_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{SessionId: id, Path: tc.words, Value: "auto"})
		require.NoError(t, err, tc.name)
		assert.Equal(t, tc.words, editor.sets[len(editor.sets)-1], tc.name)

		delWords := tc.words[:len(tc.words)-1]
		_, err = cfg.DeleteConfig(ctx, &zepb.ConfigDeleteRequest{SessionId: id, Path: delWords})
		require.NoError(t, err, tc.name)
		assert.Equal(t, delWords, editor.deletes[len(editor.deletes)-1], tc.name)
	}

	setsBefore := len(editor.sets)
	deletesBefore := len(editor.deletes)

	_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{SessionId: id, Path: []string{"system", "", "name-server"}, Value: "auto"})
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Contains(t, err.Error(), "empty word")

	_, err = cfg.DeleteConfig(ctx, &zepb.ConfigDeleteRequest{SessionId: id, Path: []string{"system", ""}})
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Contains(t, err.Error(), "empty word")

	_, err = cfg.SetConfig(ctx, &zepb.ConfigSetRequest{SessionId: id, Path: []string{"bgp.router-id"}, Value: "10.0.0.1"})
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Contains(t, err.Error(), `path "bgp.router-id" is one text`)
	assert.Contains(t, err.Error(), `fix: path: "bgp" path: "router-id"`)

	_, err = cfg.DeleteConfig(ctx, &zepb.ConfigDeleteRequest{SessionId: id, Path: []string{"bgp.router-id"}})
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Contains(t, err.Error(), `path "bgp.router-id" is one text`)
	assert.Contains(t, err.Error(), `fix: path: "bgp" path: "router-id"`)

	assert.Len(t, editor.sets, setsBefore)
	assert.Len(t, editor.deletes, deletesBefore)
}
