// Design: docs/architecture/api/commands.md -- a plugin command whose plugin does not run
// Related: command.go -- ForwardToPlugin and dispatchPlugin, the two routes that answer these refusals
// Related: server.go -- wrapHandler, the plugin-to-engine route that answers them under command-not-available
// Related: ../stage1/stage1_commands.go -- RefuseNodelessCommands, why every plugin command has a node
// Related: register_plugin_restart.go -- request plugin restart, the fix the refusals name

package dispatch

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pluginCommandNotRunningWhy says why a command every surface offers is not
// answered: its node is in the command tree whether or not its plugin runs.
const pluginCommandNotRunningWhy = "a plugin command is a node of the command tree, so every surface offers it " +
	"whether or not its plugin runs, and only the running plugin answers it"

// ShowSubsystemListFix is the fix of a refusal that cannot name the one plugin
// to restart: the list names each plugin ze started, internal or external, its
// stage and whether it runs.
const ShowSubsystemListFix = "ze show system subsystem list"

// ErrConfiguredPluginNotRunning is the cause of the refusal of a command whose
// plugin the configuration runs, when that plugin holds no registration of it:
// it stopped and ze released its commands, it failed, or it is still starting.
// It wraps ErrUnknownCommand, so a caller that asks only whether a plugin
// serves the command needs no second branch. A caller that does less without
// the plugin reads it to tell a plugin that is down from a daemon that runs no
// such plugin, whose refusal wraps ErrUnknownCommand alone.
var ErrConfiguredPluginNotRunning = fmt.Errorf("a configured plugin is not running: %w", ErrUnknownCommand)

// forwardRefusal answers the refusal a builtin that forwards to the plugin
// command name meets when no running plugin has registered name
// (ForwardToPlugin and its two siblings). Every compiled-in plugin command
// has such a builtin under its node, so the command is offered on every
// surface whether or not its plugin runs, and this is what the operator
// reads when it does not. It names the compiled-in plugin that serves name
// (registry.UniqueSelectableCommandProvider) and the step that runs it: the
// restart of the endpoint the configuration runs it under, or the endpoint to
// configure when none does. It wraps ErrUnknownCommand, which callers branch
// on, through ErrConfiguredPluginNotRunning when an endpoint of the
// configuration runs the plugin. Safe for concurrent use.
func forwardRefusal(ctx *CommandContext, name string) error {
	implementation, found := registry.UniqueSelectableCommandProvider(name)
	if !found {
		var problem textbuf.Buffer
		problem.Str("the command ").Quoted(name).Str(" is not available: no running plugin serves it")
		return opererr.Wrap(ErrUnknownCommand, problem.String(), pluginCommandNotRunningWhy, ShowSubsystemListFix)
	}
	pm := processManagerOf(ctx)
	if pm == nil {
		// No process manager holds the configured plugins, so ze cannot tell
		// which endpoint runs this one. The restart names the plugin itself,
		// and refuses with its own fix when no endpoint of that name exists.
		return notRunningRefusal(ErrUnknownCommand, name, implementation)
	}
	configured := pm.ConfiguredConfigs()
	for i := range configured {
		if configured[i].CompiledIdentity() != implementation {
			continue
		}
		return pluginNotRunningRefusal(name, configured[i].Name)
	}
	var problem textbuf.Buffer
	problem.Str("the command ").Quoted(name).Str(" is not available: plugin ").Quoted(implementation).
		Str(" serves it, and no bus endpoint of the configuration runs that plugin")
	var fix textbuf.Buffer
	fix.Str("set bus endpoint ").Str(implementation).Str(" internal ").Str(implementation)
	return opererr.Wrap(ErrUnknownCommand, problem.String(), pluginCommandNotRunningWhy, fix.String())
}

// externalCommandRefusal answers the refusal of lowerInput, a line no
// registered command reaches, when it reaches a ze:command node that an
// external plugin's module wrote: that plugin has not registered the command,
// because it is stopped, failed or still starting. The external plugins and
// their modules are fixed while the daemon runs (RefuseChangedDeclarations),
// so the plugin that wrote the node is a configured one, and the fix restarts
// it. reached is false when the line reaches no such node, and the caller
// answers ErrUnknownCommand: the line names no command.
func externalCommandRefusal(lowerInput string) (refusal error, reached bool) {
	published, fixed := yang.PublishedExternalModules()
	if !fixed {
		return nil, false // no external module was published, so no external node exists
	}
	if len(published) == 0 {
		return nil, false
	}
	schema, err := yang.DefaultLoader()
	if err != nil {
		var problem textbuf.Buffer
		problem.Str("the command ").Quoted(lowerInput).Str(" is not available")
		return opererr.Wrap(errors.Join(ErrUnknownCommand, err), problem.String(),
			"ze could not read the YANG modules it published, so it cannot tell which plugin serves the command",
			restartDaemonFix), true
	}
	modules := make([]string, 0, len(published))
	owners := make(map[string]string, len(published))
	for _, module := range published {
		modules = append(modules, module.Module)
		owners[module.Module] = module.Plugin
	}
	nodes := yang.ModuleCommands(schema, modules)
	i := stage1.LongestReach(lowerInput, len(nodes), func(i int) string { return strings.ToLower(nodes[i].Path) })
	if i < 0 {
		return nil, false
	}
	owner := owners[nodes[i].Module]
	return pluginNotRunningRefusal(nodes[i].Path, owner), true
}

// absentCommandRefusal answers the refusal of the command name whose handler,
// run from the plugin-to-engine route (wrapHandler), answered err, an error
// that wraps ErrUnknownCommand: the refusal the CLI route gives the same
// command. An operator error is that refusal already (forwardRefusal), and
// is answered unchanged, its problem, why and fix as its producer wrote them.
// A bare ErrUnknownCommand is answered as the CLI route answers the command
// when its plugin does not run: the refusal of the external plugin whose
// module wrote its node (externalCommandRefusal), or else the forward's
// refusal, which names the compiled-in plugin serving it (forwardRefusal).
func AbsentCommandRefusal(ctx *CommandContext, name string, err error) error {
	if _, operator := errors.AsType[*opererr.Error](err); operator {
		return err
	}
	if refusal, reached := externalCommandRefusal(strings.ToLower(name)); reached {
		return refusal
	}
	return forwardRefusal(ctx, name)
}

// pluginNotRunningRefusal is the refusal of the command name, which the
// configured plugin endpoint serves and has not registered.
func pluginNotRunningRefusal(name, endpoint string) error {
	return notRunningRefusal(ErrConfiguredPluginNotRunning, name, endpoint)
}

// notRunningRefusal is the refusal of the command name, which plugin serves,
// with the restart of plugin as its fix. cause is ErrConfiguredPluginNotRunning,
// or ErrUnknownCommand when ze cannot tell whether plugin is configured.
func notRunningRefusal(cause error, name, plugin string) error {
	var problem textbuf.Buffer
	problem.Str("the command ").Quoted(name).Str(" is not available: plugin ").Quoted(plugin).
		Str(" serves it and is not running (stopped, failed, or still starting)")
	return opererr.Wrap(cause, problem.String(), pluginCommandNotRunningWhy, restartPluginFix(plugin))
}

// restartPluginFix is the command that starts the configured plugin endpoint
// again (register_plugin_restart.go).
func restartPluginFix(endpoint string) string {
	var fix textbuf.Buffer
	fix.Str("ze request plugin restart ").Str(endpoint)
	return fix.String()
}

// processManagerOf answers the process manager of the server ctx carries, or
// nil when ctx carries no server or the server has no manager yet.
func processManagerOf(ctx *CommandContext) *process.ProcessManager {
	if ctx == nil {
		return nil
	}
	if ctx.Server == nil {
		return nil
	}
	return ctx.Server.ProcessManager()
}
