// Design: docs/architecture/fleet-config.md -- device-side completion and help injected into managed client without build tags
// Related: managed_relay.go -- wireManagedRelay, which lends these callbacks to the relay daemon

package hub

import (
	"context"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var relayForbiddenInnerPaths = []string{
	"request fleet command",
	"monitor fleet command",
}

func buildRelayCommandTree(d *plugindispatch.Dispatcher, monitorOnly bool) (*command.Node, error) {
	loader, err := yang.DefaultLoader()
	if err != nil {
		return nil, err
	}
	base := yang.BuildCommandTree(loader)
	if d != nil {
		var pluginEntries []command.CommandEntry
		for row := range d.DiscoveredCommands() {
			if row.Source == "" {
				continue
			}
			pluginEntries = append(pluginEntries, command.CommandEntry{
				Name:        row.Value,
				ShortHelp:   row.ShortHelp,
				Description: row.Description,
			})
		}
		if len(pluginEntries) > 0 {
			base = command.WithoutCommandPaths(base, nil)
			command.MergeCommandPaths(base, pluginEntries)
		}
	}
	streaming := plugindispatch.StreamingOnlyPrefixes()
	if monitorOnly {
		base = command.OnlyCommandPaths(base, streaming)
		return command.WithoutCommandPaths(base, relayForbiddenInnerPaths), nil
	}
	excluded := make([]string, 0, len(streaming)+len(relayForbiddenInnerPaths))
	excluded = append(excluded, streaming...)
	excluded = append(excluded, relayForbiddenInnerPaths...)
	return command.WithoutCommandPaths(base, excluded), nil
}

func relayCommandCompleter(server *pluginserver.Server) func(context.Context, plugin.CallerIdentity, string, bool) ([]plugindispatch.Completion, error) {
	dispatch := serverDispatcher(server, managedhub.RelaySurface)
	return func(ctx context.Context, caller plugin.CallerIdentity, line string, monitorOnly bool) ([]plugindispatch.Completion, error) {
		d := server.Dispatcher()
		if d == nil {
			return nil, errServerNotReady
		}
		tree, err := buildRelayCommandTree(d, monitorOnly)
		if err != nil {
			return nil, err
		}
		query := func(queryLine string) (string, error) {
			resp, qErr := dispatch(ctx, caller, queryLine)
			if resp != nil {
				defer resp.TransportComplete()
			}
			return plugin.ResponseJSON(resp, qErr)
		}
		overlay := server.WithArgCompletion(tree, query)
		completer := command.NewTreeCompleter(overlay)
		ans, err := completer.CompleteCheckedAnswer(line)
		if err != nil {
			return nil, err
		}
		prefixWords := prefixWordsBeforePartial(line)
		out := make([]plugindispatch.Completion, 0, len(ans.Suggestions))
		for _, s := range ans.Suggestions {
			if s.Type == command.SuggestionCommand {
				if !relaySubtreeAuthorized(d, tree, prefixWords, s.Text, caller) {
					continue
				}
			}
			out = append(out, plugindispatch.Completion{
				Value:     s.Text,
				ShortHelp: s.Description,
			})
		}
		return out, nil
	}
}

func relayCommandHelper(server *pluginserver.Server) func(context.Context, plugin.CallerIdentity, string) (*plugin.Response, error) {
	return func(_ context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
		d := server.Dispatcher()
		if d == nil {
			return nil, errServerNotReady
		}
		trimmed := strings.TrimSpace(line)
		if isForbiddenInnerCommand(d, trimmed) {
			return plugin.OperatorErrorResponse(opererr.New(
				"command help is unavailable for "+trimmed,
				"relayed help excludes relay commands and streaming-only monitors",
				"request fleet command device <name> help \"show\"")), nil
		}
		if trimmed == "" {
			tree, err := buildRelayCommandTree(d, false)
			if err != nil {
				return nil, err
			}
			var forms []string
			for _, name := range d.VisibleCommandNames() {
				if isForbiddenInnerCommand(d, name) {
					continue
				}
				if !relayPathAuthorized(d, caller, name) {
					continue
				}
				if command.FindNode(tree, strings.Fields(name)) == nil {
					continue
				}
				forms = append(forms, name)
			}
			slices.Sort(forms)
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data:   plugin.Map{"commands": forms},
			}, nil
		}
		if cmd := d.Lookup(trimmed); cmd != nil {
			if !relayPathAuthorized(d, caller, cmd.Name) {
				return nil, plugindispatch.ErrUnauthorized
			}
			help := pluginserver.CommandHelpText{
				Name:        cmd.Name,
				ShortHelp:   cmd.ShortHelp,
				Description: cmd.Description,
				Source:      "built-in",
				Usage:       d.Registry().UsageLine(cmd.Name),
			}
			if provider := d.Registry().ProviderAt(strings.ToLower(trimmed)); provider != nil {
				help.Source = provider.Process.Name()
				help.Timeout = provider.Timeout.String()
			}
			return pluginserver.BuildCommandHelp(help), nil
		}
		if cmd := d.Registry().Lookup(trimmed); cmd != nil {
			if !relayPathAuthorized(d, caller, cmd.Name) {
				return nil, plugindispatch.ErrUnauthorized
			}
			return pluginserver.BuildCommandHelp(pluginserver.CommandHelpText{
				Name:        cmd.Name,
				ShortHelp:   cmd.ShortHelp,
				Description: cmd.Description,
				Source:      cmd.Process.Name(),
				Usage:       d.Registry().UsageLine(cmd.Name),
				Timeout:     cmd.Timeout.String(),
			}), nil
		}
		prefix := strings.ToLower(trimmed)
		var forms []string
		for _, candidate := range plugindispatch.CommandsBelow(d.VisibleCommandNames(), prefix) {
			if isForbiddenInnerCommand(d, candidate) {
				continue
			}
			if !relayPathAuthorized(d, caller, candidate) {
				continue
			}
			forms = append(forms, candidate)
		}
		if len(forms) > 0 {
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data: plugin.Map{
					"command":  prefix,
					"commands": forms,
				},
			}, nil
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"unknown command: "+trimmed,
			"No built-in command and no plugin command has this name on this device.",
			"show")), nil
	}
}

func isForbiddenInnerCommand(d *plugindispatch.Dispatcher, line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	if lower == "" {
		return false
	}
	for _, path := range relayForbiddenInnerPaths {
		if lower == path {
			return true
		}
		if strings.HasPrefix(lower, path+" ") {
			return true
		}
	}
	if d != nil {
		for _, prefix := range plugindispatch.StreamingOnlyPrefixes() {
			if lower == prefix {
				return true
			}
			if strings.HasPrefix(lower, prefix+" ") {
				return true
			}
		}
	}
	return false
}

func prefixWordsBeforePartial(line string) []string {
	words, pipeAt, quoteOpen, err := command.ScanInvocation(line)
	// refuse-by-default: guards relayCommandCompleter -- an unparseable or piped line yields no static tree prefix for subtree authorization
	if err != nil {
		return nil
	}
	if pipeAt >= 0 {
		return nil
	}
	trimmed := strings.TrimLeft(line, " ")
	lastPartial := !strings.HasSuffix(trimmed, " ")
	if quoteOpen {
		lastPartial = true
	}
	if lastPartial {
		if len(words) > 0 {
			words = words[:len(words)-1]
		}
	}
	return words
}

func relaySubtreeAuthorized(d *plugindispatch.Dispatcher, tree *command.Node, prefixWords []string, word string, caller plugin.CallerIdentity) bool {
	if caller.Authorizer == nil {
		return true
	}
	path := make([]string, len(prefixWords)+1)
	copy(path, prefixWords)
	path[len(prefixWords)] = word
	node := command.FindNode(tree, path)
	if node == nil {
		// When prefixWords holds a typed path value (such as `edge-01`), the static
		// child node sits behind a value placeholder; let the inner command pass.
		return true
	}
	return relayNodeAuthorized(d, caller, path, node)
}

func relayNodeAuthorized(d *plugindispatch.Dispatcher, caller plugin.CallerIdentity, path []string, node *command.Node) bool {
	if node == nil {
		return false
	}
	if node.Hidden {
		return false
	}
	if node.WireMethod != "" {
		if relayPathAuthorized(d, caller, textbuf.Join(path, " ")) {
			return true
		}
	}
	if len(node.Children) == 0 {
		if relayPathAuthorized(d, caller, textbuf.Join(path, " ")) {
			return true
		}
	}
	for name, child := range node.Children {
		childPath := make([]string, len(path)+1)
		copy(childPath, path)
		childPath[len(path)] = name
		if relayNodeAuthorized(d, caller, childPath, child) {
			return true
		}
	}
	return false
}

func relayPathAuthorized(d *plugindispatch.Dispatcher, caller plugin.CallerIdentity, cmdPath string) bool {
	if caller.Authorizer == nil {
		return true
	}
	isReadOnly := plugindispatch.IsReadOnlyPath(cmdPath)
	if d != nil {
		if b := d.Lookup(cmdPath); b != nil {
			isReadOnly = b.ReadOnly
		}
	}
	return caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, cmdPath, isReadOnly)
}
