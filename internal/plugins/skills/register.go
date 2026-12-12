// Design: docs/features/ai-first.md — skills command registration
// Related: agent.go — the four commands that set an operator's agent up

package skills

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// modeOffline is the help tag of a command a shell answers with no daemon.
const modeOffline = "offline"

// The four command paths. Each is a plain local command, answered by
// `ze <command>` at a shell, where the caller's own home is in reach, and a
// builtin RPC on the same YANG node, which answers `ze cli` and every daemon
// surface without reading or writing a file, as `show ping` is built
// (docs/architecture/api/commands.md, "Local commands already served by the
// daemon under the same path"). They are declared here, beside their
// registrations, because the command-contract gate reads a registered path
// from the registration file alone: a literal, or a constant that file
// declares (internal/le/doc/yangcontract, registeredPath).
const (
	pathCreateAgentSkill = "create agent skill"
	pathShowAgentSkill   = "show agent skill"
	pathDeleteAgentSkill = "delete agent skill"
	pathShowAgentContext = "show agent context"
)

func init() {
	// Both commands answer DATA, so their answers reach the pipe layer; the
	// drawings give the text route what the commands always printed.
	command.MustRegisterTextRenderer(keySkills, drawSkills)
	command.MustRegisterTextRenderer(keySkill, drawSkill)
	command.MustRegisterTextRenderer(keyAgentContext, drawAgentContext)
	command.MustRegisterTextRenderer(keyAgentSkill, drawAgentSkill)
	command.MustRegisterLocalData("show skills", showSkills, registry.Meta{
		ShortHelp: "List the agent skills this binary carries.",
		Description: "Each skill is a Markdown document bundled with the binary, so it always matches " +
			"the running version. show skill fetches one of them by name.",
		Mode: modeOffline,
	}, command.RenderLocalAnswer)
	command.MustRegisterLocalData("show skill", showSkill, registry.Meta{
		ShortHelp: "Fetch one bundled agent skill narrowed with | limit name <name>.",
		Description: "The skill is printed in its short form, or expanded with examples and patterns under " +
			"| recursive. Select the skill with | limit name <name>; show skills lists the names.",
		Mode: modeOffline,
	}, command.RenderLocalAnswer)
	command.RegisterShape([]string{cmdShowSkills}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowSkills}, command.ColumnOrder{"name", "description"})
	command.RegisterAddressFields([]string{cmdShowSkills})
	command.RegisterShape([]string{cmdShowSkill}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowSkill}, command.ColumnOrder{"name", "description", "content"})
	command.RegisterAddressFields([]string{cmdShowSkill})
	command.RegisterPipeFilters([]string{cmdShowSkill},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Select one bundled agent skill by name",
			Argument:    command.ArgText,
			Keys:        []string{leafName},
			KeyKinds:    map[string]string{leafName: command.ValueKindName},
		},
		command.PipeFilter{
			Name:        pipeOpRecursive,
			Description: "Return expanded skill content with examples and patterns",
			Argument:    command.ArgNone,
		},
	)
	// One word typed after the command is the skill's name: `show skill ze`
	// runs as `show skill | limit name ze`. The handler refuses a name no
	// bundled skill has, listing the skills.
	command.RegisterDefaultSelector([]string{cmdShowSkill}, command.SelectByKey(leafName))
	// The retired word `full` asked for the expanded document, which
	// `| recursive` answers. It is matched before the default selector, so it
	// is never read as a skill's name. The flags `--full` and `--json` are no
	// words of the command's grammar: every local route refuses a flag the
	// command does not declare before its handler runs
	// (command.RefuseUndeclaredFlags), the retired `--full`, declared here as
	// a retired spelling of one word, with the `| recursive` fix, and `--json`,
	// a retired rendering flag, with the `| json` fix.
	const fullWhy = "expanded skill content is requested through the recursive pipe operator, not a word"
	const fullFlagWhy = "expanded skill content is requested through the recursive pipe operator, not a flag"
	command.RegisterRetiredSpellings([]string{cmdShowSkill},
		command.RetiredSpelling{Pattern: flagFull, Why: fullFlagWhy, Replacement: showSkillRecFix},
		command.RetiredSpelling{Pattern: leafFull, Why: fullWhy, Replacement: showSkillRecFix},
		command.RetiredSpelling{Pattern: "<name> " + leafFull, Why: fullWhy, Replacement: showSkillRecFix},
		command.RetiredSpelling{Pattern: leafFull + " <name>", Why: fullWhy, Replacement: showSkillRecFix},
	)

	// The agent setup commands are plain local commands, not local-data ones:
	// a person sets their agent up at a shell, where the handler reaches their
	// home, while `ze cli` is the router's CLI and asks the daemon, whose own
	// command below answers the stub to place and writes nothing. A local-data
	// registration would make `ze cli -c` install on the operator's machine and
	// the bridge serve the handler against the daemon's home.
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: wireCreateAgentSkill, Handler: handleCreateAgentSkill},
		pluginserver.RPCRegistration{WireMethod: wireShowAgentSkill, Handler: handleShowAgentSkill},
		pluginserver.RPCRegistration{WireMethod: wireDeleteAgentSkill, Handler: handleDeleteAgentSkill},
		pluginserver.RPCRegistration{WireMethod: wireShowAgentContext, Handler: handleShowAgentContext},
	)
	command.RegisterShape([]string{pathShowAgentSkill}, command.ShapeDoc)
	command.RegisterColumns([]string{pathShowAgentSkill},
		command.ColumnOrder{"note", "rows"},
		command.ColumnOrder{"agent", "item", "harness", "state", "path", "note", "content"},
	)
	command.RegisterAddressFields([]string{pathShowAgentSkill})
	command.RegisterShape([]string{pathShowAgentContext}, command.ShapeDoc)
	command.RegisterColumns([]string{pathShowAgentContext}, command.ColumnOrder{
		"version", "daemon", "config-directory", "skill", "guide-command",
	})
	command.RegisterAddressFields([]string{pathShowAgentContext})
	command.MustRegisterLocalMeta(pathCreateAgentSkill, createAgentSkillLocal, registry.Meta{
		ShortHelp: "Install the ze skill for the operator's agent harnesses.",
		Description: "Writes a stub skill named ze, which sends the agent to the guide this binary " +
			"carries, for every harness found or for the one agent names. For Claude Code and " +
			"Codex it also adds one session-start hook, which runs ze show agent context, to the " +
			"harness's settings file.",
		Mode: modeOffline,
	})
	command.MustRegisterLocalMeta(pathShowAgentSkill, showAgentSkillLocal, registry.Meta{
		ShortHelp: "Show whether the ze skill is set up for each agent harness.",
		Mode:      modeOffline,
	})
	command.MustRegisterLocalMeta(pathDeleteAgentSkill, deleteAgentSkillLocal, registry.Meta{
		ShortHelp: "Remove the ze skill from the operator's agent harnesses.",
		Description: "Acts on every harness found, or on the one agent <name> names; agent all " +
			"also spells every harness found. " +
			"Removes the stub and the session-start hook Ze installed, and nothing else.",
		Mode: modeOffline,
	})
	command.MustRegisterLocalMeta(pathShowAgentContext, showAgentContextLocal, registry.Meta{
		ShortHelp: "Show what an agent session is told about this Ze.",
		Mode:      modeOffline,
	})
}
