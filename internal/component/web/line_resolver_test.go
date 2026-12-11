// Design: docs/architecture/api/commands.md -- a rendering surface reads its formatter's line with the dispatcher's resolver.
package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
)

// errResolverRefused is what refusingLineResolver answers, so a surface that
// reads its line with the resolver it was handed shows it as the pipe error.
var errResolverRefused = errors.New("the dispatcher resolver refused this line")

// refusingLineResolver records each call and refuses every line: a surface
// whose formatter read the line with this resolver answers its refusal and
// never dispatches, while one that read it with the process resolver
// dispatches the line.
func refusingLineResolver(calls *int) command.CommandResolver {
	return func([]string) (command.CommandResolution, error) {
		*calls++
		return command.CommandResolution{}, errResolverRefused
	}
}

// TestWebFormattersReadWithTheDispatcherResolver asks whether each web
// surface that builds a formatter for a line it dispatches reads that line
// with the dispatcher's resolver it was handed (EditorManager.LineResolver,
// command.RenderOptions.Resolve), rather than with this process's own.
//
// Method: a resolver that refuses every line. Each surface must call it and
// answer its refusal, and its dispatcher must receive no line.
//
// MUTATION: build any of the three formatters with RenderOptions{} (the
// process resolver); that surface then dispatches the line, the resolver is
// never called, and its subtest goes red.
func TestWebFormattersReadWithTheDispatcherResolver(t *testing.T) {
	const line = "show test web-typed-line | json"

	t.Run("terminal", func(t *testing.T) {
		var lines []string
		var callers []plugin.CallerIdentity
		calls := 0
		output, rendered, _, complete, err := executeTerminalOperationalResult(t.Context(), typedLineDispatch(&lines, &callers), refusingLineResolver(&calls), "alice", "127.0.0.1", line, "")
		defer rendered.TransportComplete()
		require.Error(t, err)
		assert.False(t, complete)
		assert.Positive(t, calls, "the terminal formatter did not read the line with the dispatcher resolver")
		assert.Contains(t, output, errResolverRefused.Error())
		assert.Empty(t, lines, "a line the dispatcher resolver refused reached the dispatcher")
	})

	t.Run("tool page", func(t *testing.T) {
		var lines []string
		var callers []plugin.CallerIdentity
		calls := 0
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/tools/ping/", nil)
		data := dispatchToolCommand(request, typedLineDispatch(&lines, &callers), refusingLineResolver(&calls), line)
		assert.Positive(t, calls, "the tool page formatter did not read the line with the dispatcher resolver")
		assert.Contains(t, data.Error, errResolverRefused.Error())
		assert.Empty(t, lines, "a line the dispatcher resolver refused reached the dispatcher")
	})

	t.Run("related tool through the editor manager", func(t *testing.T) {
		schema, err := config.YANGSchema()
		require.NoError(t, err)
		tree := buildPeerTree(t, "thomas", "10.0.0.1")
		mgr := newTestEditorManager(t)
		calls := 0
		mgr.SetLineResolver(refusingLineResolver(&calls))
		var lines []string
		var callers []plugin.CallerIdentity
		handler := HandleRelatedToolRun(testRenderer(t), schema, tree, mgr, typedLineDispatch(&lines, &callers))
		form := url.Values{"tool_id": {"peer-detail"}, "context_path": {"bgp/peer/thomas"}}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, toolsRequest(t, "/tools/related/run", form, "alice"))
		assert.Positive(t, calls, "the related-tool formatter did not read the line with the manager's resolver")
		assert.Contains(t, recorder.Body.String(), errResolverRefused.Error())
		assert.Empty(t, lines, "a line the dispatcher resolver refused reached the dispatcher")
	})
}
