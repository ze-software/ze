// Design: docs/features/ai-first.md — skills command
// Overview: register.go — command registration
//
// `show skills` and `show skill` are local-data commands: each answers a value
// and writes nothing, so every route that calls it decides where the answer
// and the refusal go (docs/architecture/api/commands.md, "Local-data
// commands"). The text an operator reads is the drawing registered for each
// answer's envelope key, identical to what the commands printed before.

package skills

import (
	"bytes"
	"embed"
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// flagJSON is the CLI flag that selects structured output on the local route.
const flagJSON = "--json"

// The spellings show skill reads: `| limit name <name>` selects the skill and
// `| recursive` expands its full document where one is bundled. `full` and
// `--full` are retired spellings of `| recursive`, `full` declared to the
// dispatcher (register.go) and `--full`, a flag the dispatcher leaves out of
// the command's grammar, refused here.
const (
	cmdShowSkills   = "show skills"
	cmdShowSkill    = "show skill"
	pipeOpLimit     = "limit"
	pipeOpRecursive = "recursive"
	showSkillFix    = "show skill | limit name <name>"
	showSkillRecFix = "show skill | limit name <name> | recursive"
	flagFull        = "--full"
	leafFull        = "full"
	leafName        = "name"
)

// The envelope keys of the two answers, each with a registered drawing.
const (
	keySkills = "skills"
	keySkill  = "skill"
)

//go:embed data/*.md
var skillFS embed.FS

type skill struct {
	Name        string
	Description string
	File        string
	FullFile    string
}

var inventory = []skill{
	{Name: "ze", Description: "Ze network OS overview and agent entry points", File: "data/ze.md", FullFile: "data/ze-full.md"},
	{Name: "ze-diagnostics", Description: "Diagnose Ze config errors and debug live runtime issues, hangs, drift, and bad packets", File: "data/ze-diagnostics.md"},
	{Name: "ze-config", Description: "Ze config syntax, validation, and common errors", File: "data/ze-config.md"},
	{Name: "ze-commands", Description: "CLI command reference, dispatch keys, and MCP tools", File: "data/ze-commands.md"},
	{Name: "ze-agent", Description: "Agent workflow for config validation and repair", File: "data/ze-agent.md"},
}

// skillDocument is one bundled skill with its content.
type skillDocument struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

// listAnswer is the answer of `show skills`. asJSON records the local `--json`
// rendering flag; it is not data, so JSON never carries it.
type listAnswer struct {
	Skills []diagnostic.SkillEntry `json:"skills"`
	asJSON bool
}

// skillAnswer is the answer of `show skill | limit name <name>`. asJSON as in
// listAnswer.
type skillAnswer struct {
	Skill  skillDocument `json:"skill"`
	asJSON bool
}

// showSkills answers `show skills`: every bundled skill.
func showSkills(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if wantsHelp(args) {
		return command.LocalRefusal(0, usage())
	}
	entries := make([]diagnostic.SkillEntry, len(inventory))
	for i, s := range inventory {
		entries[i] = diagnostic.SkillEntry{Name: s.Name, Description: s.Description}
	}
	return command.LocalAnswer{Payload: listAnswer{Skills: entries, asJSON: hasFlag(args, flagJSON)}}
}

// showSkill answers `show skill | limit name <name> [| recursive]`: one bundled
// skill. The skill name arrives through `| limit name <name>`, and `| recursive`
// requests the expanded document where the skill carries one. A word typed
// after the command is judged by the dispatcher before this runs (the default
// `name` selector, the retired `full`), so the tokens that reach here are the
// client's invocation flags alone, which the tail judgment leaves out of the
// command's grammar: a help word answers the usage page, `--json` is the
// local rendering flag (read by hasFlag below), and every other flag is
// refused (refuseSkillFlag), never ignored.
func showSkill(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if wantsHelp(args) {
		return command.LocalRefusal(0, usage())
	}
	for _, tok := range args {
		if tok == flagJSON {
			// A rendering flag, read by hasFlag below: never refused.
			continue
		}
		return refuseSkillFlag(tok)
	}
	ops := validated.PipeOperations()
	full := false
	for _, op := range ops {
		switch {
		case strings.EqualFold(op.Name, pipeOpLimit):
		case strings.EqualFold(op.Name, pipeOpRecursive):
			full = true
		default:
			return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
				cmdShowSkill+": unknown pipe operation "+op.Name,
				"the command supports only | limit name <name> and | recursive",
				showSkillFix,
			)))
		}
	}
	names := command.PipeKeyValues(ops, pipeOpLimit, leafName)
	if len(names) == 0 {
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
			cmdShowSkill+": missing skill name",
			"available: "+skillNames()+"; run show skills to list bundled skills",
			showSkillFix,
		)))
	}
	name := names[0]
	for _, candidate := range names[1:] {
		if candidate != name {
			var what textbuf.Buffer
			what.Str(cmdShowSkill).Str(": conflicting skill names ").Str(name).Str(" and ").Str(candidate)
			return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
				what.String(),
				"show skill fetches one bundled skill at a time",
				cmdShowSkill+" | "+pipeOpLimit+" "+leafName+" "+candidate,
			)))
		}
	}

	var found *skill
	for i := range inventory {
		if inventory[i].Name == name {
			found = &inventory[i]
			break
		}
	}
	if found == nil {
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
			"unknown skill: "+name,
			"available: "+skillNames(),
			cmdShowSkills,
		)))
	}

	file := found.File
	if full && found.FullFile != "" {
		file = found.FullFile
	}

	content, err := skillFS.ReadFile(file)
	if err != nil {
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.Wrap(err,
			"reading skill "+found.Name+" failed",
			"the embedded skill document could not be read",
			"reinstall or rebuild the ze binary",
		)))
	}
	return command.LocalAnswer{Payload: skillAnswer{
		Skill:  skillDocument{Name: found.Name, Description: found.Description, Content: string(content)},
		asJSON: hasFlag(args, flagJSON),
	}}
}

// refuseSkillFlag refuses an invocation flag typed on `show skill` other than
// the help words and the `--json` rendering flag. The retired `--full` names
// the pipe form that answers what it asked for; any other flag names the
// command's one spelling. A flag is refused rather than ignored, so the
// answer is never one the operator did not ask for.
func refuseSkillFlag(flag string) command.LocalAnswer {
	var what textbuf.Buffer
	if flag == flagFull {
		what.Str(cmdShowSkill).Str(": retired option ").Quoted(flag)
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
			what.String(),
			"expanded skill content is requested through the recursive pipe operator, not a flag",
			showSkillRecFix,
		)))
	}
	what.Str(cmdShowSkill).Str(": unknown option ").Quoted(flag)
	return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
		what.String(),
		"show skill takes only the --json rendering flag: the skill is selected with the limit pipe operation",
		showSkillFix,
	)))
}

// render prints an answer on the local route. `--json` prints the indented
// JSON the commands always printed; every other answer goes through the
// configured default format, whose text form is the registered drawing.
func render(path string, payload any) int {
	switch answer := payload.(type) {
	case listAnswer:
		if answer.asJSON {
			return printIndented(answer.Skills)
		}
	case skillAnswer:
		if answer.asJSON {
			return printIndented(answer.Skill)
		}
	}
	return command.RenderLocalAnswer(path, payload)
}

// printIndented prints v as two-space indented JSON on stdout.
func printIndented(v any) int {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		var tb textbuf.Buffer
		os.Stderr.WriteString(tb.Str("error: ").Err(err).Byte('\n').String()) //nolint:errcheck // CLI diagnostic
		return 1
	}
	os.Stdout.Write(out.Bytes()) //nolint:errcheck // CLI output
	return 0
}

// drawSkills draws the skill list one `name — description` line per skill.
func drawSkills(raw json.RawMessage) (string, error) {
	var entries []diagnostic.SkillEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return "", err
	}
	var b textbuf.Buffer
	for _, s := range entries {
		b.Str(s.Name).Str(" — ").Str(s.Description).Byte('\n')
	}
	return b.String(), nil
}

// drawSkill draws one skill as its Markdown content, unchanged.
func drawSkill(raw json.RawMessage) (string, error) {
	var document skillDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return "", err
	}
	return document.Content, nil
}

// wantsHelp reports whether the operator asked for the usage page.
func wantsHelp(args []string) bool {
	return hasFlag(args, "-h") || hasFlag(args, "--help")
}

// hasFlag reports whether flag is one of args.
func hasFlag(args []string, flag string) bool {
	return slices.Contains(args, flag)
}

func skillNames() string {
	names := make([]string, len(inventory))
	for i, s := range inventory {
		names[i] = s.Name
	}
	return textbuf.Join(names, ", ")
}

// usage answers the help page, colored when stderr, where the local route
// prints it, is a terminal.
func usage() string {
	p := helpfmt.Page{
		Command:   "ze show skills",
		ShortHelp: "List and retrieve version-matched Ze skills for agents, and set an agent up to use them",
		Usage: []string{
			"ze show skills [--json]",
			"ze cli -c 'show skill | limit name <name> [| recursive]'",
			"ze create agent skill [agent <name>]",
			"ze show agent skill [agent <name>]",
			"ze delete agent skill [agent <name|all>]",
			"ze show agent context",
		},
		Sections: []helpfmt.HelpSection{
			{Title: "Commands", Entries: []helpfmt.HelpEntry{
				{Name: "show skills", Desc: "List all bundled skills"},
				{Name: "show skill | limit name <name> [| recursive]", Desc: "Retrieve skill content by name (add | recursive for expanded content)"},
				{Name: "create agent skill", Desc: "Install the ze skill in each agent harness found, and a session-start hook where the harness has one"},
				{Name: "show agent skill", Desc: "Report what is installed in each agent harness, changing nothing"},
				{Name: "delete agent skill", Desc: "Remove what Ze installed from each agent harness found, or from the one named"},
				{Name: "show agent context", Desc: "Print the Ze version, the daemon, and the config directory for a session"},
			}},
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: flagJSON, Desc: "Output as structured JSON"},
			}},
		},
		Examples: []string{
			"ze show skills",
			"ze cli -c 'show skill | limit name ze'",
			"ze cli -c 'show skill | limit name ze | recursive'",
			"ze show skills --json",
			"ze create agent skill",
			"ze delete agent skill",
		},
	}
	var help bytes.Buffer
	p.WriteTo(&help, slogutil.UseColor(os.Stderr))
	return help.String()
}
