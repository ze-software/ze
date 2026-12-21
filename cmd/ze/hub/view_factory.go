//go:build ze_ssh || ze_web

// Design: docs/architecture/command-ownership.md -- shared registered live-view factories.
// Related: session_factory.go, view_web.go -- authenticated surface bindings.
// Related: session_editor.go -- sessionOutput, what a session model is given.

package hub

import (
	"context"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/component/cli"
	pingcmd "github.com/ze-software/ze/internal/component/ping/cmd"
	"github.com/ze-software/ze/internal/component/plugin"
	traceroutecmd "github.com/ze-software/ze/internal/component/traceroute/cmd"
)

// cliExecutor retains response completion ownership at the Model writer.
func cliExecutor(executor func(string) (*plugin.RenderedResponse, error)) cli.CommandExecutor {
	return func(input string) (cli.CommandOutput, error) {
		rendered, err := executor(input)
		if err == nil {
			err = flattenRecordRows(rendered)
		}
		return sessionOutput(rendered, err), err
	}
}

// flattenRecordRows gives rendered the document of an answer its executor left
// as a row generator, and answers the failure the walk ended on. The SSH
// executor leaves one because the exec channel writes the rows as it walks
// them; a session shows a whole document. The web executor has walked its rows
// already (plugin.CommandDispatcher.JSON), so an Output is kept as it is: a
// generator is walked once. The caller MUST read the warnings after this call,
// because a plugin states them at the end of its rows.
func flattenRecordRows(rendered *plugin.RenderedResponse) error {
	if rendered == nil {
		return nil
	}
	if rendered.Output != "" {
		return nil
	}
	if _, generated := plugin.RecordRows(rendered.Response); generated {
		document, failure := plugin.ResponseJSON(rendered.Response, nil)
		rendered.Output = document
		return failure
	}
	return nil
}

// injectViewFactories binds every registered view at this composition root.
// Web and SSH share this inventory; feature packages stay outside both adapters.
func injectViewFactories(m *cli.Model, executor func(string) (*plugin.RenderedResponse, error)) {
	for _, v := range cli.RegisteredViews() {
		switch v.Key {
		case cli.ViewKeyDashboard:
			m.SetViewFactory(v.Key, dashboardFactoryFromExecutor(executor))
		case cli.ViewKeyTraceroute:
			m.SetViewFactory(v.Key, cli.TracerouteFactory(traceroutecmd.NewTracerouteSession))
		case cli.ViewKeyPing:
			m.SetViewFactory(v.Key, cli.PingFactory(pingcmd.NewPingSession))
		case cli.ViewKeyAI:
			m.SetViewFactory(v.Key, aiFactoryFromRunner())
		}
	}
}

func dashboardFactoryFromExecutor(execute func(string) (*plugin.RenderedResponse, error)) cli.DashboardFactory {
	return func() (func() (string, error), error) {
		return func() (string, error) {
			rendered, err := execute("show bgp")
			if rendered != nil {
				defer rendered.TransportComplete()
				return rendered.Output, err
			}
			return "", err
		}, nil
	}
}

func aiFactoryFromRunner() cli.AIFactory {
	return func(_ context.Context, _ string) (string, error) {
		if ai.RegisteredRunner() == nil {
			return "", ai.AbsentFeatureError()
		}
		return "", ai.InteractiveRequiredError()
	}
}
