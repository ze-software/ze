// Design: docs/features/ai-first.md — skills command tests

package skills

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// captureOutput runs fn with os.Stdout and os.Stderr redirected to one pipe
// and answers everything written to either.
func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	fn()
	os.Stdout, os.Stderr = oldOut, oldErr
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	require.NoError(t, err)
	return string(data)
}

// runQuiet runs a handler and fails the test when it writes anything: the
// answer, and any refusal, is a value the route prints.
func runQuiet(t *testing.T, handler command.LocalDataHandler, args ...string) command.LocalAnswer {
	t.Helper()
	var result command.LocalAnswer
	written := captureOutput(t, func() { result = handler(commandtest.Args(args...)) })
	assert.Empty(t, written, "handler wrote to stdout or stderr")
	return result
}

// local answers what the plain local route prints for a successful answer:
// the handler's payload through the registered renderer.
func local(t *testing.T, handler command.LocalDataHandler, path string, args ...string) string {
	t.Helper()
	result := runQuiet(t, handler, args...)
	require.Equal(t, 0, result.Code, "diagnostic: %s", result.Diagnostic)
	require.NotNil(t, result.Payload)
	var code int
	out := captureOutput(t, func() { code = command.RenderLocalAnswer(path, result.Payload) })
	assert.Equal(t, 0, code)
	return out
}

// TestSkillsListAll checks the list prints one `name — description` line per
// bundled skill, exactly as before the answer became data.
func TestSkillsListAll(t *testing.T) {
	out := local(t, showSkills, "show skills")
	want := ""
	for _, s := range inventory {
		want += s.Name + " — " + s.Description + "\n"
	}
	assert.Equal(t, want, out)
	assert.Contains(t, out, "ze — ")
	assert.Contains(t, out, "ze-diagnostics")
	assert.Contains(t, out, "ze-config")
	assert.Contains(t, out, "ze-commands")
	assert.Contains(t, out, "ze-agent")
}

// TestSkillsListJSON: VALIDATES `show skills | json` answers every bundled
// skill as a bare JSON array of rows, and the flag `--json` gets the ordinary
// refusal of an undeclared flag: named, with the command's help as the fix
// and no pipe named in its place.
// PREVENTS: the flag answering again, being dropped as if not typed, or
// answered with a spelling that replaced it.
// Method: the local route running `| json`, then the handler with `--json`.
func TestSkillsListJSON(t *testing.T) {
	out, code, served := command.ServeLocal(cmdShowSkills+" | json", "")
	require.True(t, served)
	require.Equal(t, 0, code, "output: %s", out)
	// `| json` unwraps the payload's single-key `skills` envelope, so the
	// route prints the bare array of skill rows (command.applyJSON).
	var entries []diagnostic.SkillEntry
	require.NoError(t, json.Unmarshal([]byte(out), &entries), "output: %s", out)
	require.Len(t, entries, len(inventory))
	assert.Equal(t, "ze", entries[0].Name)

	code, answer, written := serveLocalCaptured(t, cmdShowSkills+" --json")
	assert.Equal(t, 1, code)
	assert.Empty(t, answer)
	assert.Contains(t, written, `unexpected flag "--json"`)
	assert.True(t, strings.HasSuffix(strings.TrimSuffix(written, "\n"), `fix: show command help "`+cmdShowSkills+`"`),
		"show skills --json refusal = %q, want the command's help as its last line", written)
	assert.NotContains(t, written, cmdShowSkills+" | json", "the refusal names a spelling in place of the flag")
}

// serveLocalCaptured serves line on the local data route (command.ServeLocal)
// and answers its exit code, the rendered answer, and what the route wrote on
// stdout and stderr: a refusal of a flag the command does not declare is the
// route's (command.RefuseUndeclaredFlags), written before any handler runs.
func serveLocalCaptured(t *testing.T, line string) (code int, answer, written string) {
	t.Helper()
	served := false
	written = captureOutput(t, func() { answer, code, served = command.ServeLocal(line, "") })
	require.True(t, served, "no local route served %q", line)
	return code, answer, written
}

// runQuietSkillOps runs showSkill with the given pipe operations and optional
// tokens, failing the test if the handler writes directly to stdout or stderr.
func runQuietSkillOps(t *testing.T, ops []command.PipeOperation, args ...string) command.LocalAnswer {
	t.Helper()
	validated := commandtest.Args(args...)
	if len(ops) > 0 {
		validated = validated.WithPipeOperations(ops)
	}
	var result command.LocalAnswer
	written := captureOutput(t, func() { result = showSkill(validated) })
	assert.Empty(t, written, "handler wrote to stdout or stderr")
	return result
}

// runQuietSkill runs showSkill with `| limit name <name>` and optional tokens,
// failing the test if the handler writes directly to stdout or stderr.
func runQuietSkill(t *testing.T, name string, args ...string) command.LocalAnswer {
	t.Helper()
	var ops []command.PipeOperation
	if name != "" {
		ops = []command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, name}}}
	}
	return runQuietSkillOps(t, ops, args...)
}

// localSkillOps answers what the plain local route prints for showSkill with
// the given pipe operations and optional tokens.
func localSkillOps(t *testing.T, ops []command.PipeOperation, args ...string) string {
	t.Helper()
	result := runQuietSkillOps(t, ops, args...)
	require.Equal(t, 0, result.Code, "diagnostic: %s", result.Diagnostic)
	require.NotNil(t, result.Payload)
	var code int
	out := captureOutput(t, func() { code = command.RenderLocalAnswer(cmdShowSkill, result.Payload) })
	assert.Equal(t, 0, code)
	return out
}

// localSkill answers what the plain local route prints for showSkill with
// `| limit name <name>` and optional tokens.
func localSkill(t *testing.T, name string, args ...string) string {
	t.Helper()
	var ops []command.PipeOperation
	if name != "" {
		ops = []command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, name}}}
	}
	return localSkillOps(t, ops, args...)
}

// TestSkillsGetCompact checks one skill prints as its bundled Markdown, byte
// for byte.
func TestSkillsGetCompact(t *testing.T) {
	out := localSkill(t, "ze")
	content, err := skillFS.ReadFile("data/ze.md")
	require.NoError(t, err)
	assert.Equal(t, string(content), out)
	assert.Contains(t, out, "name: ze")
	assert.Contains(t, out, "Agent Entry Points")

	servedOut, code, served := command.ServeLocal(cmdShowSkill+" | limit name ze", "")
	require.True(t, served)
	assert.Equal(t, 0, code)
	assert.Equal(t, string(content), servedOut)
}

func TestSkillsGetFull(t *testing.T) {
	compact := localSkill(t, "ze")
	full := localSkillOps(t, []command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "ze"}},
		{Name: pipeOpRecursive},
	})
	assert.Contains(t, full, "Diagnostic Loop")
	assert.True(t, len(full) > len(compact), "full should be longer than compact")
}

// TestTheZeGuideNamesTheSetupCommand proves the `ze` guide tells its reader how
// to set an agent up.
//
// Goal: an agent or an operator who reads `show skill | limit name ze`
// (compact or expanded with `| recursive`) learns that `ze create agent skill`
// sets an agent up, so the guide and the setup commands do not live apart.
// Method: each spelling goes through command.ValidateModelArgs, as a route
// does, then through the real showSkill handler, and the guide content it
// answers must name the command.
func TestTheZeGuideNamesTheSetupCommand(t *testing.T) {
	for _, recursive := range []bool{false, true} {
		validated, err := command.ValidateModelArgs(cmdShowSkill, nil, nil)
		require.NoError(t, err, "the model refused show skill (recursive=%v)", recursive)
		ops := []command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, "ze"}}}
		if recursive {
			ops = append(ops, command.PipeOperation{Name: pipeOpRecursive})
		}
		validated = validated.WithPipeOperations(ops)
		var result command.LocalAnswer
		written := captureOutput(t, func() { result = showSkill(validated) })
		assert.Empty(t, written, "handler wrote to stdout or stderr (recursive=%v)", recursive)
		require.Equal(t, 0, result.Code, "show skill (recursive=%v): %s", recursive, result.Diagnostic)
		answer, ok := result.Payload.(skillAnswer)
		require.True(t, ok, "show skill (recursive=%v) answered %T", recursive, result.Payload)
		assert.Contains(t, answer.Skill.Content, "ze create agent skill", "show skill (recursive=%v)", recursive)
	}
}

func TestSkillsGetInnerSkill(t *testing.T) {
	out := localSkill(t, "ze-diagnostics")
	assert.Contains(t, out, "ze-diagnostics")
	assert.Contains(t, out, "Diagnostic Shape")
}

// TestSkillsGetJSON: VALIDATES `| json` answers the skill as JSON whose
// document is the bundled skill, name, description and content, under the
// one `skill` envelope key. Every flag the command does not declare, `--json`
// and `--full` included, is refused by name with the command's help, and no
// pipe is named in place of `--json` (ai/rules/cli.md: no rendering flag
// exists). PREVENTS: a
// flag dropped as if it were not typed, or a
// rendering flag answering again. Method: the local route with each flag (the
// route refuses a flag the command does not declare before the handler runs,
// command.RefuseUndeclaredFlags), then the local route running `| json`.
func TestSkillsGetJSON(t *testing.T) {
	encoded, err := json.Marshal(runQuietSkill(t, "ze").Payload)
	require.NoError(t, err)
	var envelope map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &envelope))
	assert.Len(t, envelope, 1)
	assert.Contains(t, envelope, keySkill)

	for flag, fix := range map[string]string{
		"--json":  `show command help "` + cmdShowSkill + `"`,
		"--full":  `show command help "` + cmdShowSkill + `"`,
		"--bogus": `show command help "` + cmdShowSkill + `"`,
	} {
		code, answer, written := serveLocalCaptured(t, cmdShowSkill+" ze "+flag)
		assert.Equal(t, 1, code, "show skill ze %s", flag)
		assert.Empty(t, answer, "show skill ze %s", flag)
		assert.Contains(t, written, `unexpected flag "`+flag+`"`, "show skill ze %s", flag)
		assert.True(t, strings.HasSuffix(strings.TrimSuffix(written, "\n"), fix),
			"show skill ze %s refusal = %q, want %q as its last line", flag, written, fix)
		assert.NotContains(t, written, cmdShowSkill+" | json", "show skill ze %s", flag)
	}

	out, code, served := command.ServeLocal(cmdShowSkill+" | limit name ze | json", "")
	require.True(t, served)
	require.Equal(t, 0, code, "output: %s", out)
	var decoded any
	require.NoError(t, json.Unmarshal([]byte(out), &decoded), "output: %s", out)
	content, err := skillFS.ReadFile("data/ze.md")
	require.NoError(t, err)
	document := findSkillDocument(decoded)
	require.NotNil(t, document, "no skill document in %s", out)
	assert.Equal(t, "ze", document["name"])
	assert.Equal(t, inventory[0].Description, document["description"])
	assert.Equal(t, string(content), document["content"])
}

// findSkillDocument answers the first object in v holding a `content` key,
// walking objects and lists, or nil. The walk is bounded by the JSON the
// handler answered.
func findSkillDocument(v any) map[string]any {
	switch node := v.(type) {
	case map[string]any:
		if _, held := node["content"]; held {
			return node
		}
		for _, child := range node {
			if found := findSkillDocument(child); found != nil {
				return found
			}
		}
	case []any:
		for _, child := range node {
			if found := findSkillDocument(child); found != nil {
				return found
			}
		}
	}
	return nil
}

// TestShowSkillWordJudgedByDispatcher: VALIDATES AC-9 and AC-10 on `show
// skill`: one word after the command is the value of the default `| limit
// name` key, `full` included (a former spelling has no meaning of its own:
// the 2026-12-13 row of docs/architecture/api/commands.md); `full` beside a
// name is two words, refused with the `| limit name` fix; two names are
// refused the same way. PREVENTS: a positional word reaching the handler.
// Method: command.CanonicalLine.
func TestShowSkillWordJudgedByDispatcher(t *testing.T) {
	got, err := command.CanonicalLine("show skill ze")
	require.NoError(t, err)
	assert.Equal(t, "show skill | limit name ze", got)

	got, err = command.CanonicalLine("show skill full")
	require.NoError(t, err)
	assert.Equal(t, "show skill | limit name full", got)

	for _, typed := range []string{"show skill ze full", "show skill full ze"} {
		_, err := command.CanonicalLine(typed)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: CanonicalLine = %v, want an operator refusal", typed, err)
		assert.Contains(t, refusal.Fix(), "| limit name", typed)
	}

	_, err = command.CanonicalLine("show skill ze ze-config")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "two names: CanonicalLine = %v, want an operator refusal", err)
	assert.Contains(t, refusal.Fix(), "| limit name")
}

// TestShowSkillRecursiveIsTheFullDocument: VALIDATES `| recursive` answers the
// expanded document of the skill byte for byte. Method: the local
// route against the bundled data/ze-full.md.
func TestShowSkillRecursiveIsTheFullDocument(t *testing.T) {
	full, err := skillFS.ReadFile("data/ze-full.md")
	require.NoError(t, err)
	out, code, served := command.ServeLocal(cmdShowSkill+" | limit name ze | recursive", "")
	require.True(t, served)
	assert.Equal(t, 0, code)
	assert.Equal(t, string(full), out)
}

// TestSkillsGetUnknown checks an unknown name is refused as a value naming
// the skills that exist.
func TestSkillsGetUnknown(t *testing.T) {
	result := runQuietSkill(t, "nonexistent")
	assert.Equal(t, 1, result.Code)
	assert.Nil(t, result.Payload)
	assert.Contains(t, result.Diagnostic, "unknown skill: nonexistent")
	assert.Contains(t, result.Diagnostic, "available: "+skillNames())
}

// TestSkillsNoArgs proves the skills package refuses an invocation that names
// nothing to fetch, refuses old positional forms, and refuses conflicting names
// and unknown pipe operations.
func TestSkillsNoArgs(t *testing.T) {
	result := runQuiet(t, showSkill)
	assert.Equal(t, 1, result.Code)
	assert.Nil(t, result.Payload)
	assert.Contains(t, result.Diagnostic, "missing skill name")
	assert.Contains(t, result.Diagnostic, "available: "+skillNames())
	assert.Contains(t, result.Diagnostic, showSkillFix)

	// The old positional form is the default selector's value now: the
	// dispatcher rewrites it before the handler runs (TestShowSkillWordJudgedByDispatcher),
	// and a word that still reaches the handler is refused as the word nobody
	// judged it is (refuseSkillTokens), never ignored and never called an option.
	oldForm := runQuiet(t, showSkill, "ze")
	assert.Equal(t, 1, oldForm.Code)
	assert.Nil(t, oldForm.Payload)
	assert.Contains(t, oldForm.Diagnostic, `show skill: unexpected word "ze"`)
	assert.Contains(t, oldForm.Diagnostic, showSkillFix)
	rewritten, err := command.CanonicalLine("show skill ze")
	require.NoError(t, err)
	assert.Equal(t, "show skill | limit name ze", rewritten)

	conflict := showSkill(commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "ze"}},
		{Name: pipeOpLimit, Args: []string{leafName, "ze-config"}},
	}))
	assert.Equal(t, 1, conflict.Code)
	assert.Contains(t, conflict.Diagnostic, "conflicting skill names")

	badOp := showSkill(commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: "other", Args: []string{"x"}},
	}))
	assert.Equal(t, 1, badOp.Code)
	assert.Contains(t, badOp.Diagnostic, "unknown pipe operation other")
}

// TestSkillsHelpIsReturned checks --help answers the usage page as a value
// with exit code 0.
func TestSkillsHelpIsReturned(t *testing.T) {
	for _, handler := range []command.LocalDataHandler{showSkills, showSkill} {
		result := runQuiet(t, handler, "--help")
		assert.Equal(t, 0, result.Code)
		assert.Nil(t, result.Payload)
		assert.Contains(t, result.Diagnostic, "ze cli -c 'show skill | limit name <name> [| recursive]'")
	}
}

// TestSkillsIncludeLiveDiagnosticsPlaybook proves the bundled
// ze-diagnostics, ze, and ze full skills teach live runtime diagnostics via
// show system diagnostics while keeping existing config-validation and setup text.
//
// VALIDATES: AC-6 -- show skill ze-diagnostics, show skill ze, and show skill
// ze full contain show system diagnostics and live runtime diagnostics guidance while
// preserving show config validation, Diagnostic Shape, and ze create agent skill.
// PREVENTS: bundled agent skills omitting live runtime diagnostics entry points or
// dropping existing config validation and agent setup instructions.
func TestSkillsIncludeLiveDiagnosticsPlaybook(t *testing.T) {
	const (
		cmdShowSystemDiagnostics = "show system diagnostics"
		cmdShowConfigValidation  = "show config validation"
		cmdCreateAgentSkill      = "ze create agent skill"
	)

	cases := []struct {
		name      string
		skill     string
		recursive bool
		required  []string
	}{
		{
			name:  "ze-diagnostics",
			skill: "ze-diagnostics",
			required: []string{
				cmdShowSystemDiagnostics,
				"## Live Runtime Diagnostics",
				"doctor-internal-defect",
				"show crashes | limit name",
				"show errors",
				"show warnings",
				"show log recent",
				"show event recent",
				"show event delivery",
				"show system goroutines",
				"show system profile",
				"show doctor",
				"show system reload | status",
				"show system reload | history",
				"show system watchdog",
				"| limit operation",
				"show plugin list",
				"Bug Report Essentials",
				cmdShowConfigValidation,
				"show diagnostic",
				"ze config fix",
				"Diagnostic Shape",
			},
		},
		{
			name:  "ze",
			skill: "ze",
			required: []string{
				"## Agent Entry Points",
				cmdShowSystemDiagnostics,
				"ze cli -c 'show skill | limit name ze-diagnostics'",
				cmdShowConfigValidation,
				"show diagnostic",
				"ze config fix",
				cmdCreateAgentSkill,
			},
		},
		{
			name:      "ze full",
			skill:     "ze",
			recursive: true,
			required: []string{
				"## Diagnostic Loop",
				"## Live Runtime Diagnostics Loop",
				cmdShowSystemDiagnostics,
				"show crashes | limit name",
				"show log recent",
				"show event recent",
				"show system goroutines",
				cmdShowConfigValidation,
				cmdCreateAgentSkill,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			validated, err := command.ValidateModelArgs(cmdShowSkill, nil, nil)
			require.NoError(t, err, "model refused show skill (%s)", tc.name)
			ops := []command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, tc.skill}}}
			if tc.recursive {
				ops = append(ops, command.PipeOperation{Name: pipeOpRecursive})
			}
			validated = validated.WithPipeOperations(ops)

			var result command.LocalAnswer
			written := captureOutput(t, func() { result = showSkill(validated) })
			assert.Empty(t, written, "handler wrote to stdout or stderr")
			require.Equal(t, 0, result.Code, "show skill (%s): %s", tc.name, result.Diagnostic)

			answer, ok := result.Payload.(skillAnswer)
			require.True(t, ok, "show skill (%s) answered %T", tc.name, result.Payload)
			for _, want := range tc.required {
				assert.Contains(t, answer.Skill.Content, want)
			}
			lower := strings.ToLower(answer.Skill.Content)
			assert.Contains(t, answer.Skill.Content, "`ze_show_system` with `{\"action\":\"diagnostics\"}`")
			assert.Contains(t, lower, "runtime")
		})
	}
}

// TestSkillsDiagnosticsIncludesPart2Commands verifies the bundled
// ze-diagnostics skill teaches profile summary pipes, mutex and block
// contention profiling, flight-recorder trace capture commands, the dedicated
// fault log ring, and enriched event history fields.
//
// VALIDATES: AC-7 -- show skill | limit name ze-diagnostics documents | summary,
// mutex, block, show system trace, and request system trace snapshot.
// PREVENTS: bundled runtime diagnostics skill omitting Part 2 diagnostic commands.
func TestSkillsDiagnosticsIncludesPart2Commands(t *testing.T) {
	validated, err := command.ValidateModelArgs(cmdShowSkill, nil, nil)
	require.NoError(t, err)
	validated = validated.WithPipeOperations([]command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, "ze-diagnostics"}}})

	var result command.LocalAnswer
	written := captureOutput(t, func() { result = showSkill(validated) })
	assert.Empty(t, written, "handler wrote to stdout or stderr")
	require.Equal(t, 0, result.Code, "diagnostic: %s", result.Diagnostic)

	answer, ok := result.Payload.(skillAnswer)
	require.True(t, ok, "show skill answered %T", result.Payload)
	for _, want := range []string{
		"| summary",
		"show system profile type heap | summary",
		"type cpu duration 10s | summary",
		"type mutex | summary",
		"type block | summary",
		`pipe: [{"name": "summary"}]`,
		"pprof-base64",
		"show system trace",
		"show system trace | limit id <id>",
		"request system trace snapshot",
		"fault ring",
		"`source`",
		"`subject`",
		"`direction`",
	} {
		assert.Contains(t, answer.Skill.Content, want)
	}
}

// TestSkillsDiagnosticsIncludesParts3To5AndRouting verifies that show skills,
// ze, ze full, and ze-diagnostics surface all Part 3-5 runtime debugging
// capabilities, the symptom-to-command routing table, and MCP pipe rules.
//
// VALIDATES: show skills advertises live runtime debugging on ze-diagnostics,
// ze and ze full steer to ze://diagnostics and Part 5 drill-down commands, and
// ze-diagnostics teaches routing, MCP structured pipe syntax, and honesty flags.
// PREVENTS: an AI configured via ze create agent skill missing runtime diagnostics
// features or misusing CLI pipe strings inside MCP tool parameters.
func TestSkillsDiagnosticsIncludesParts3To5AndRouting(t *testing.T) {
	listOut := local(t, showSkills, "show skills")
	assert.Contains(t, listOut, "ze-diagnostics — ")
	assert.Contains(t, strings.ToLower(listOut), "live runtime")

	for _, recursive := range []bool{false, true} {
		validated, err := command.ValidateModelArgs(cmdShowSkill, nil, nil)
		require.NoError(t, err)
		ops := []command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, "ze"}}}
		if recursive {
			ops = append(ops, command.PipeOperation{Name: pipeOpRecursive})
		}
		result := runQuietSkillOps(t, ops)
		require.Equal(t, 0, result.Code, "diagnostic: %s", result.Diagnostic)
		answer, ok := result.Payload.(skillAnswer)
		require.True(t, ok)
		assert.Contains(t, answer.Skill.Content, "ze://diagnostics")
		assert.Contains(t, answer.Skill.Content, "ze-diagnostics")
		_ = validated
	}

	fullRes := runQuietSkillOps(t, []command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "ze"}},
		{Name: pipeOpRecursive},
	})
	require.Equal(t, 0, fullRes.Code)
	fullAnswer, ok := fullRes.Payload.(skillAnswer)
	require.True(t, ok, "| limit name ze | recursive answers a skillAnswer, got %T", fullRes.Payload)
	fullDoc := fullAnswer.Skill.Content
	for _, want := range []string{
		"show system drift",
		"show system bad-packets",
		"show firewall trace",
		"show rib bgp | best | reason",
		"| limit plugin <name>",
		"| limit operation <id>",
	} {
		assert.Contains(t, fullDoc, want)
	}

	diagRes := runQuietSkill(t, "ze-diagnostics")
	require.Equal(t, 0, diagRes.Code)
	diagAnswer, ok := diagRes.Payload.(skillAnswer)
	require.True(t, ok, "ze-diagnostics answers a skillAnswer, got %T", diagRes.Payload)
	diagDoc := diagAnswer.Skill.Content
	for _, want := range []string{
		"### Symptom-to-Command Routing",
		"### Agent Rules (CLI and MCP)",
		"ze://diagnostics",
		"| limit plugin <name>",
		"fallback-reason",
		"stderr-tail",
		"doctor-command-handler-hung",
		"doctor-daemon-stall-detected",
		"show system drift",
		"| limit subsystem <name>",
		"doctor-dataplane-drift",
		"show firewall trace",
		"unevaluated: true",
		"incomplete: true",
		"show rib bgp | best | reason",
		"show policy test",
		"show system bad-packets",
		"| limit protocol bgp",
		"bad-packet-count",
		"request support archive module log-ring,report,health,watchdog,bad-packets,drift,goroutines,event-ring,plugins,reload-history",
		`pipe: [{"name": "limit", "args": ["plugin", "<name>"]}]`,
		`pipe: [{"name": "limit", "args": ["subsystem", "firewall"]}]`,
		`pipe: [{"name": "limit", "args": ["protocol", "bgp"]}]`,
		"available: false",
	} {
		assert.Contains(t, diagDoc, want)
	}
}
