package help_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aihelp"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/plugins/help"
)

// TestSelectSections verifies the section words of `ze help ai` select their
// sections in page order, `all` selects every one, and no section word
// selects none.
//
// VALIDATES: ze help ai <section> grammar: the positional words cli, api,
// dispatch, mcp and all.
// PREVENTS: a section word selecting another section, a bare `json` or the
// retired flag spelling `--api` selecting a section.
func TestSelectSections(t *testing.T) {
	for _, name := range []string{"cli", "api", "mcp", "dispatch"} {
		assert.Equal(t, []string{name}, help.SelectSections([]string{name}), "section %q", name)
	}
	every := []string{"cli", "api", "dispatch", "mcp"}
	assert.Equal(t, every, help.SelectSections([]string{"all"}))
	assert.Equal(t, every, help.SelectSections([]string{"mcp", "all"}), "all selects every section once, in page order")
	assert.Equal(t, []string{"cli", "api"}, help.SelectSections([]string{"api", "cli"}), "page order, not typed order")
	assert.Nil(t, help.SelectSections(nil), "no word selects no section")
	assert.Nil(t, help.SelectSections([]string{"json"}), "json names no section")
	assert.Nil(t, help.SelectSections([]string{"--api"}), "the retired flag spelling selects nothing")
}

// referenceOf answers the reference `help ai <args>` answers.
func referenceOf(t *testing.T, args []string) help.ReferenceAnswer {
	t.Helper()
	answer := help.AIHelpAnswer(args)
	require.Equal(t, 0, answer.Code, "help ai %v: %s", args, answer.Diagnostic)
	reference, isReference := answer.Payload.(help.ReferenceAnswer)
	require.True(t, isReference, "help ai %v answered %T", args, answer.Payload)
	return reference
}

// VALIDATES: `help ai` answers the reference as DATA, the same reference the
// MCP ze_reference tool returns (aihelp.Build), and no section word narrows
// nothing.
// PREVENTS: the CLI and MCP publishing two different references, or the
// Markdown page standing in for the data.
func TestHelpAIAnswersTheReference(t *testing.T) {
	want, err := aihelp.Build()
	require.NoError(t, err)
	for _, args := range [][]string{nil, {"json"}} {
		answer := referenceOf(t, args)
		assert.Empty(t, answer.Reference.Sections, "help ai %v", args)
		assert.Equal(t, want, answer.Reference.Reference, "help ai %v is not the MCP reference", args)
	}
}

// VALIDATES: a section word narrows the reference to the fields its part of
// the page draws.
// PREVENTS: `help ai cli | json` carrying the whole reference, or `help ai
// api | json` missing a field its page shows.
func TestHelpAINarrowsTheReferenceToItsSections(t *testing.T) {
	cliOnly := referenceOf(t, []string{"cli"}).Reference
	assert.Equal(t, []string{"cli"}, cliOnly.Sections)
	assert.NotEmpty(t, cliOnly.Commands)
	assert.NotEmpty(t, cliOnly.Services)
	assert.Empty(t, cliOnly.RPCs, "cli carries no rpc")
	assert.Empty(t, cliOnly.Plugins, "cli carries no plugin")

	api := referenceOf(t, []string{"api"}).Reference
	assert.Empty(t, api.Commands, "api carries no CLI command")
	assert.NotEmpty(t, api.RPCs)
	assert.NotEmpty(t, api.DispatchKeys)
	assert.NotEmpty(t, api.Plugins)
	assert.NotEmpty(t, api.Families)
	assert.NotEmpty(t, api.Services)

	dispatch := referenceOf(t, []string{"dispatch"}).Reference
	assert.NotEmpty(t, dispatch.RPCs)
	assert.NotEmpty(t, dispatch.DispatchKeys)
	assert.Empty(t, dispatch.Services, "dispatch carries no service")

	mcp := referenceOf(t, []string{"mcp"}).Reference
	assert.NotEmpty(t, mcp.Services)
	assert.Empty(t, mcp.RPCs, "mcp carries no rpc")

	all := referenceOf(t, []string{"all"}).Reference
	whole := referenceOf(t, nil).Reference
	assert.Equal(t, whole.Reference, all.Reference, "all carries the whole reference")
}

// serveHelpAICaptured serves line on the local data route (command.ServeLocal)
// and answers its exit code, the rendered answer and what the route wrote on
// stderr.
func serveHelpAICaptured(t *testing.T, line string) (code int, answer, stderr string) {
	t.Helper()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	saved := os.Stderr
	os.Stderr = writer
	answer, code, served := command.ServeLocal(line, "")
	os.Stderr = saved
	require.NoError(t, writer.Close())
	written, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.True(t, served, "no local route served %q", line)
	return code, answer, string(written)
}

// VALIDATES: on the local route, `--json`, `--ai`, `--api` and `--all` are
// each refused by name with the ordinary refusal of a flag `help ai` does not
// declare (command.RefuseUndeclaredFlags), before the handler runs: the
// command's help as the fix, and no pipe named in place of `--json`.
// PREVENTS: a rendering flag beside the pipe layer, a former spelling kept
// as an alias, or one answered with the spelling that replaced it.
func TestHelpAIRefusesFlags(t *testing.T) {
	code, answer, stderr := serveHelpAICaptured(t, "help ai --json")
	assert.Equal(t, 1, code)
	assert.Empty(t, answer)
	assert.Contains(t, stderr, `unexpected flag "--json"`, "the refusal names the flag")
	assert.Contains(t, stderr, `fix: show command help "help ai"`, "the refusal names the command's help")
	assert.NotContains(t, stderr, "help ai | json", "the refusal names a spelling in place of the flag")

	for _, word := range []string{"--ai", "--api", "--all"} {
		code, answer, stderr := serveHelpAICaptured(t, "help ai "+word)
		assert.Equal(t, 1, code, "help ai %s", word)
		assert.Empty(t, answer, "help ai %s", word)
		assert.Contains(t, stderr, `unexpected flag "`+word+`"`, "help ai %s: the refusal names the flag", word)
	}
}

// VALIDATES: the daemon's text route draws the Markdown page the local route
// prints, from the answer's JSON envelope alone, for the summary and every
// section.
// PREVENTS: `ze cli -c "show command reference"` printing a generic table of
// nested fields, and a fact the local page shows that the data does not carry
// (the page drawn locally from a field JSON loses).
func TestReferenceDrawsTheLocalPageOnTheTextRoute(t *testing.T) {
	for _, args := range [][]string{nil, {"cli"}, {"api"}, {"dispatch"}, {"mcp"}, {"all"}} {
		answer := help.AIHelpAnswer(args)
		require.Equal(t, 0, answer.Code, "help ai %v", args)
		encoded, err := json.Marshal(answer.Payload)
		require.NoError(t, err)
		var envelope map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(encoded, &envelope))
		require.Len(t, envelope, 1, "the answer is one envelope key: %s", encoded)

		drawn, err := help.DrawReference(envelope[help.KeyReference])
		require.NoError(t, err, "help ai %v", args)
		var local bytes.Buffer
		require.Equal(t, 0, help.RenderAIHelp(&local, args), "help ai %v", args)
		assert.Equal(t, local.String(), drawn, "help ai %v", args)
	}
}

// VALIDATES: the drawing refuses a reference that holds nothing to draw.
// PREVENTS: an empty answer drawn as a binary with zero plugins and zero rpcs.
func TestReferenceDrawingRefusesAnEmptyReference(t *testing.T) {
	_, err := help.DrawReference(json.RawMessage(`{}`))
	require.Error(t, err)
}

// VALIDATES: `ze help ai '|' json` prints the reference under its envelope
// key, with the fields the MCP ze_reference tool returns.
// PREVENTS: the pipe printing the Markdown page as a JSON string.
func TestHelpAIPipeJSONPrintsTheReference(t *testing.T) {
	var out bytes.Buffer
	require.Equal(t, 0, help.RenderAIHelpJSON(&out, nil))
	var printed map[string]map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(out.Bytes(), &printed), "help ai | json printed %s", out.String())
	reference, found := printed[help.KeyReference]
	require.True(t, found, "help ai | json holds no %s key: %s", help.KeyReference, out.String())
	for _, key := range []string{"commands", "rpcs", "dispatch-keys", "plugins", "families", "services"} {
		assert.Contains(t, reference, key, "help ai | json holds no %s", key)
	}
	assert.NotContains(t, reference, "sections", "the whole reference names no section")
}
