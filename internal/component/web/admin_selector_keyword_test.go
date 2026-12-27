// Design: docs/architecture/api/commands.md -- a posted selector reaches the command that requires it
package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestAdminExecuteSelectorFieldReachesTheCommand asks whether the selector an
// operator posts in the web admin form runs the command on it, when the command
// itself declares the leaf, as `clear bgp rib in` does.
//
// Method: the form handler over the real dispatcher, because a stub cannot give
// the selector guard's refusal.
//
// VALIDATES: the command's handler sees the posted selector.
// PREVENTS: the form refusing a filled field as a missing selector.
// MUTATION: return nil at the top of placeSelector (plugin/server).
func TestAdminExecuteSelectorFieldReachesTheCommand(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	selector := commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))
	tree := &command.Node{Children: map[string]*command.Node{
		"clear": {Name: "clear", Children: map[string]*command.Node{
			"demo": {Name: "demo", WireMethod: "ze-test:clear-demo", ArgDefs: []command.ArgDef{selector}},
		}},
	}}
	d := plugindispatch.NewDispatcher()
	var peers []string
	require.NoError(t, d.RegisterWithOptions("clear demo", func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		peers = append(peers, ctx.PeerSelector())
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{"cleared": true}), nil
	}, "Clear one table", plugindispatch.RegisterOptions{RequiresSelector: true, ArgDefs: []command.ArgDef{selector}}))
	handler := HandleAdminExecute(renderer, func(_ context.Context, _ plugin.CallerIdentity, input string) (*plugin.Response, error) {
		return d.Dispatch(&plugindispatch.CommandContext{}, input)
	}, StaticCommandTree(tree))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/clear/demo", strings.NewReader("selector=192.0.2.7"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"192.0.2.7"}, peers, rec.Body.String())
}
