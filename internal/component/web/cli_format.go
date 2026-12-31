// Design: docs/architecture/web-interface.md -- shared CLI session preferences
package web

import (
	"context"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
)

// sessionFormatCommand changes only this authenticated user's local preference.
// The existing session lock serializes concurrent requests for the same user.
func (m *EditorManager) sessionFormatCommand(username, input string) (string, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return "", err
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	answer, _, err := cli.ExecuteSessionFormat(m.schema, input, us.cliFormat)
	if err != nil {
		return "", err
	}
	us.cliFormat = answer.Format
	return answer.Output, nil
}

func executeTerminalOperationalForUser(ctx context.Context, mgr *EditorManager, dispatch CommandDispatcher, username, remoteAddr, input string) (string, *plugin.RenderedResponse, *terminalSelectedOutput, bool) {
	if _, err := mgr.GetOrCreate(username); err != nil {
		if reporter := mgr.RefusalReporter(); reporter != nil {
			reporter(ctx, plugin.CallerIdentity{
				Username: username, RemoteAddr: remoteAddr, Surface: audit.Web,
			}, input, plugin.RefusalKindUnavailable)
		}
		return "error: " + err.Error(), nil, nil, false
	}
	output, rendered, selected, complete, _ := executeTerminalOperationalResult(ctx, dispatch, mgr.LineResolver(), username, remoteAddr, input, mgr.currentCLIFormat(username), mgr.RefusalReporter()) //nolint:errcheck // Failure is already represented in Output and complete.
	return output, rendered, selected, complete
}

// SetRefusalReporter installs the observer callback used when web surfaces
// refuse a resolved command before reaching the dispatcher. Safe for concurrent use.
func (m *EditorManager) SetRefusalReporter(fn plugin.RefusedLineReporter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refusalReporter = fn
}

// RefusalReporter answers the callback SetRefusalReporter set, or nil. Safe for concurrent use.
func (m *EditorManager) RefusalReporter() plugin.RefusedLineReporter {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.refusalReporter
}

// SetLineResolver sets the resolver of the dispatcher the web's lines go to
// (pluginserver.Dispatcher.LineResolver). The web CLI terminal, the supplied
// inspection, the tool pages and the related-tool overlay build their
// formatter with it (command.RenderOptions.Resolve), so a formatter and the
// dispatcher read one line as one command. The hub calls it before the web
// server serves. Safe for concurrent use.
func (m *EditorManager) SetLineResolver(resolve command.CommandResolver) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lineResolver = resolve
}

// LineResolver answers the resolver SetLineResolver set. Nil, from a manager
// none was set on or from no manager at all, reads a line with this process's
// own resolver (command.RenderOptions.Resolve): the answer for a web server
// with no daemon dispatcher behind it. Safe for concurrent use.
func (m *EditorManager) LineResolver() command.CommandResolver {
	// refuse-by-default: guards HandleRelatedToolRun -- a handler built with
	// no manager has no dispatcher resolver to hand, and nil is the
	// formatter's own statement of the process resolver.
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lineResolver
}

// currentCLIFormat reads an existing user's preference without opening an
// editing session. An absent preference inherits the configured operational
// format, represented by the empty string in the shared pipe processor.
func (m *EditorManager) currentCLIFormat(username string) string {
	m.mu.RLock()
	us := m.sessions[username]
	m.mu.RUnlock()
	if us == nil {
		return ""
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	return us.cliFormat
}
