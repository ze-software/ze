// Design: docs/architecture/api/commands.md -- per-command answer shape
// Related: register.go -- registers the builtin proxies that serve the container commands
// Related: container.go -- commandDecls, the declaration Stage 1 sends

package container

import "github.com/ze-software/ze/internal/component/command"

// The daemon serves the container commands through its builtin proxies whether
// or not this plugin has run, so their answer shapes are declared in-core too,
// from the same commandDecls() Stage 1 sends: the Stage 1 restatement is equal
// and changes nothing, and the plugin stopping leaves it in place.
func init() {
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: container: answer shapes: " + err.Error())
	}
	command.RegisterPipeFilters([]string{cmdShowList},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Show one configured container by name",
			Argument:    command.ArgText,
			Keys:        []string{leafName},
			KeyKinds:    map[string]string{leafName: command.ValueKindName},
		},
		command.PipeFilter{
			Name:        pipeOpExtensive,
			Description: "Include process id, previous digest, limits, storage, capabilities, environment names, attachments, ports, and volumes",
			Argument:    command.ArgNone,
		},
	)
	command.RegisterDefaultSelector([]string{cmdShowList}, command.SelectByKey(leafName))

	command.RegisterPipeFilters([]string{cmdShowLog},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Show log rows for one configured container",
			Argument:    command.ArgText,
			Keys:        []string{leafName},
			KeyKinds:    map[string]string{leafName: command.ValueKindName},
		},
	)
	command.RegisterDefaultSelector([]string{cmdShowLog}, command.SelectByKey(leafName))
}
