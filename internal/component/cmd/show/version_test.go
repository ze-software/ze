package show

import (
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	zeversion "github.com/ze-software/ze/internal/core/version"
)

// versionCases are the two answers of show version: bare, and its
// `| extensive` view.
var versionCases = []struct {
	name     string
	declared []command.PipeOperation
	extended bool
}{
	{"bare", nil, false},
	{"| extensive", []command.PipeOperation{{Name: pipeOpVersionExtensive}}, true},
}

// stampVersion stamps a release no other source holds, and puts the stamped
// one back when the test ends.
func stampVersion(t *testing.T) {
	t.Helper()
	release, built := zeversion.Release(), zeversion.BuildDate()
	t.Cleanup(func() { zeversion.Stamp(release, built) })
	zeversion.Stamp("one-producer-release", "2026-11-02T00:00:00Z")
}

// TestShowVersionOneProducer proves AC-14 for show version on the daemon
// route: handleShowVersion answers the release line zeversion.Short draws
// and, under `| extensive`, the build details zeversion.BuildIdentity holds,
// the producers the local route (showVersionLocal) answers through too.
//
// Method: stamp a release no other source holds, then compare the RPC's
// payload with the producers', bare and with the `| extensive` view. A handler
// that built its own line from another source (pluginserver.GetVersion, which
// this test does not set) answers "dev" and fails the release check; one that
// did not read the view answers no build details under `| extensive`, and one
// that always added them answers them bare.
func TestShowVersionOneProducer(t *testing.T) {
	stampVersion(t)

	for _, tc := range versionCases {
		resp, err := handleShowVersion(nil, commandtest.Args().WithPipeOperations(tc.declared))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if resp.Status != plugin.StatusDone {
			t.Fatalf("%s: status %q, want done", tc.name, resp.Status)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("%s: data %T, want plugin.Map", tc.name, resp.Data)
		}
		want := zeversion.Short()
		if data[keyVersion] != want {
			t.Errorf("%s: daemon %q, producer %q", tc.name, data[keyVersion], want)
		}
		if !strings.Contains(want, "one-producer-release") {
			t.Errorf("%s: producer %q lacks the stamped release", tc.name, want)
		}
		build, hasBuild := data[keyVersionBuild]
		if hasBuild != tc.extended {
			t.Fatalf("%s: build details present %v, want %v: %v", tc.name, hasBuild, tc.extended, data)
		}
		if !tc.extended {
			continue
		}
		if !reflect.DeepEqual(build, zeversion.BuildIdentity()) {
			t.Errorf("%s: daemon build details %+v, producer %+v", tc.name, build, zeversion.BuildIdentity())
		}
		if id, isIdentity := build.(zeversion.Identity); !isIdentity || id.Release != "one-producer-release" {
			t.Errorf("%s: build details %+v lack the stamped release", tc.name, build)
		}
	}
}

// TestShowVersionLocalAnswersTheDaemonPayload asks whether `ze show version`
// answers the payload the daemon's show version answers, bare and with the
// `| extensive` view.
//
// VALIDATES: AC-14 for show version across the two routes: one payload
// builder (showVersionPayload) behind showVersionLocal and handleShowVersion.
// PREVENTS: the local route printing its own line, or reading the build
// details from a flag the daemon refuses, so `show version | extensive`
// answered differently on the two routes.
func TestShowVersionLocalAnswersTheDaemonPayload(t *testing.T) {
	stampVersion(t)

	for _, tc := range versionCases {
		local := showVersionLocal(commandtest.Args().WithPipeOperations(tc.declared))
		if local.Code != 0 {
			t.Fatalf("%s: local exit %d: %s", tc.name, local.Code, local.Diagnostic)
		}
		resp, err := handleShowVersion(nil, commandtest.Args().WithPipeOperations(tc.declared))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		localData, ok := local.Payload.(plugin.Map)
		if !ok {
			t.Fatalf("%s: local payload %T, want plugin.Map", tc.name, local.Payload)
		}
		daemonData, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("%s: daemon data %T, want plugin.Map", tc.name, resp.Data)
		}
		if !reflect.DeepEqual(localData, daemonData) {
			t.Errorf("%s: local %v, daemon %v", tc.name, localData, daemonData)
		}
		if localData[keyVersion] != zeversion.Short() {
			t.Errorf("%s: local %q, producer %q", tc.name, localData[keyVersion], zeversion.Short())
		}
		if _, hasBuild := localData[keyVersionBuild]; hasBuild != tc.extended {
			t.Errorf("%s: local build details present %v, want %v", tc.name, hasBuild, tc.extended)
		}
	}
}

// TestShowVersionUndeclaredFlagRefusedBeforeTheHandler asks whether `ze show
// version --extended`, a flag show version does not declare, is refused by
// name on the local route before the handler runs.
//
// VALIDATES: the flag answers nothing on stdout, exit 1, and the ordinary
// undeclared-flag refusal on stderr naming the flag, the why that show version
// declares no such flag and the fix `show command help "show version"`,
// through the handler LookupLocal serves and InvokeLocal, the `ze <verb>`
// route (command.RefuseUndeclaredFlags). A former flag gets this refusal like
// any other (the 2026-12-13 row of docs/architecture/api/commands.md).
// PREVENTS: the flag being read again (a second spelling of the
// `| extensive` view), or reaching the handler and printing the version.
func TestShowVersionUndeclaredFlagRefusedBeforeTheHandler(t *testing.T) {
	replaced := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(replaced) })

	words := []string{"show", "version", "--extended"}
	handler, rest, err := command.LookupLocal(words, func(string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	if handler == nil {
		t.Fatal("no local handler serves show version")
	}
	outReader, outWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errReader, errWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	savedOut, savedErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outWriter, errWriter
	code := command.InvokeLocal(cmdShowVersion, handler, rest)
	os.Stdout, os.Stderr = savedOut, savedErr
	if err := outWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := errWriter.Close(); err != nil {
		t.Fatal(err)
	}
	stdout, err := io.ReadAll(outReader)
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := io.ReadAll(errReader)
	if err != nil {
		t.Fatal(err)
	}

	if code != 1 {
		t.Fatalf("exit %d, want 1: %s", code, stderr)
	}
	if len(stdout) != 0 {
		t.Errorf("stdout %q, want nothing", stdout)
	}
	if !strings.Contains(string(stderr), `unexpected flag "--extended"`) {
		t.Errorf("stderr %q does not name the flag", stderr)
	}
	if !strings.Contains(string(stderr), "show version declares no flag --extended, so no handler would read it") {
		t.Errorf("stderr %q does not say show version declares no such flag", stderr)
	}
	if !strings.Contains(string(stderr), `fix: show command help "show version"`) {
		t.Errorf("stderr %q does not name the command's help as the fix", stderr)
	}
}

// TestShowVersionLocalRendersTheBuildDetailsAsLines asks whether `ze show
// version` and `ze show version '|' extensive` print, through the registered
// local route and the default rendering, exactly the text they printed when
// the answer was the release line, or the build details as one multi-line
// string, under "version".
//
// VALIDATES: the `| extensive` answer, now fields, is drawn by its registered
// text drawing (drawShowVersionExtensive) into the same bytes the default
// rendering gave the former one-string answer `{"version": zeversion.Extended()}`,
// and the bare answer is unchanged: the handler LookupLocal serves, judged by
// InvokeLocal, rendered by the route, against the default rendering of the
// former payload.
// PREVENTS: the structured build details reaching the operator as the generic
// key-value table of the fields, as one escaped string (a literal `\n`), or
// the view answering the short line.
func TestShowVersionLocalRendersTheBuildDetailsAsLines(t *testing.T) {
	stampVersion(t)
	replaced := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(replaced) })

	bare := invokeShowVersion(t)
	if !strings.Contains(bare, zeversion.Short()) {
		t.Errorf("bare output %q lacks the release line %q", bare, zeversion.Short())
	}
	if want := formerVersionText(t, zeversion.Short()); bare != want {
		t.Errorf("bare output %q, want %q", bare, want)
	}

	extensive := invokeShowVersion(t, "|", pipeOpVersionExtensive)
	if want := formerVersionText(t, zeversion.Extended()); extensive != want {
		t.Errorf("| extensive output %q, want the former rendering %q", extensive, want)
	}
	if strings.Contains(extensive, `\n`) {
		t.Errorf("| extensive output carries an escaped newline: %q", extensive)
	}
	for line := range strings.SplitSeq(zeversion.Extended(), "\n") {
		if !strings.Contains(extensive, strings.TrimSpace(line)) {
			t.Errorf("| extensive output %q lacks the build detail line %q", extensive, line)
		}
	}
	if got, want := strings.Count(extensive, "\n"), strings.Count(zeversion.Extended(), "\n")+1; got < want {
		t.Errorf("| extensive output has %d lines, want at least %d: %q", got, want, extensive)
	}
}

// formerVersionText is what the local route printed for the answer
// `{"version": answer}`: the default rendering of that payload, ending with
// the one newline command.WriteAnswer adds.
func formerVersionText(t *testing.T, answer string) string {
	t.Helper()
	_, format, errMsg := command.ProcessPipesDefaultFormatLocalWithOptions(cmdShowVersion, "", command.RenderOptions{})
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	former, err := json.Marshal(plugin.Map{keyVersion: answer})
	if err != nil {
		t.Fatal(err)
	}
	text := format(string(former))
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}

// TestShowVersionExtensiveAnswersTheBuildDetailsAsFields asks whether `ze show
// version '|' extensive '|' json` answers the build details as fields, each
// detail a key, rather than one pre-formatted string.
//
// VALIDATES: ai/rules/cli.md (structured data): `| json` of the view carries
// the release line under "version" and the fields of zeversion.BuildIdentity
// under "build", the stamped release included.
// PREVENTS: the build details reaching a program as the multi-line text the
// text drawing prints.
func TestShowVersionExtensiveAnswersTheBuildDetailsAsFields(t *testing.T) {
	stampVersion(t)
	replaced := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(replaced) })

	out := invokeShowVersion(t, "|", pipeOpVersionExtensive, "|", "json")
	var answer versionExtensiveAnswer
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("| extensive | json is not a JSON object: %v: %q", err, out)
	}
	if answer.Version != zeversion.Short() {
		t.Errorf("version %q, want the release line %q", answer.Version, zeversion.Short())
	}
	if answer.Build == nil {
		t.Fatalf("| extensive | json carries no build details: %q", out)
	}
	if !reflect.DeepEqual(*answer.Build, zeversion.BuildIdentity()) {
		t.Errorf("build %+v, want %+v", *answer.Build, zeversion.BuildIdentity())
	}
	if answer.Build.Release != "one-producer-release" {
		t.Errorf("build release %q, want the stamped one-producer-release", answer.Build.Release)
	}
	for _, field := range []string{`"release"`, `"build-date"`, `"go"`, `"os"`, `"arch"`} {
		if !strings.Contains(out, field) {
			t.Errorf("| extensive | json lacks the field %s: %q", field, out)
		}
	}
}

// TestShowVersionExtensiveDrawingDrawsThePayload asks whether the text drawing
// of `show version | extensive` draws the payload it is handed, every detail
// on its line, and refuses a payload it cannot draw.
//
// VALIDATES: drawShowVersionExtensive over a hand-built answer whose every
// value differs from the running binary (another release, commit, platform
// and image), with every optional detail present.
// PREVENTS: the drawing printing the running binary's details
// (zeversion.Extended) in place of the answer a daemon sent, dropping a
// detail, or answering an empty drawing for an answer it did not understand.
func TestShowVersionExtensiveDrawingDrawsThePayload(t *testing.T) {
	const indent = "         " // under the "version" label and the two spaces after it
	raw := `{"version":"ze 1.2.3 abcdef012345 (built 2020-01-02T03:04:05Z)",` +
		`"build":{"release":"1.2.3","build-date":"2020-01-02T03:04:05Z","commit":"abcdef012345",` +
		`"modified":true,"vcs-time":"2020-01-01T00:00:00Z","go":"go1.99","os":"plan9","arch":"mips",` +
		`"cgo":"enabled","image":{"appliance":"edge","timestamp":"2020-01-03","ze-version":"1.2.3",` +
		`"arch":"mips","image":"ze.img","image-sha256":"deadbeef"}}}`
	want := "version  ze 1.2.3 abcdef012345 (built 2020-01-02T03:04:05Z)\n" +
		indent + "  commit:   abcdef012345 (modified)\n" +
		indent + "  vcs-time: 2020-01-01T00:00:00Z\n" +
		indent + "  go:       go1.99\n" +
		indent + "  os/arch:  plan9/mips\n" +
		indent + "  cgo:      enabled\n" +
		indent + "  image:    ze.img (built 2020-01-03)\n" +
		indent + "  appliance: edge\n" +
		indent + "  img-sha:  deadbeef\n"
	got, err := drawShowVersionExtensive(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("drawing\n%q\nwant\n%q", got, want)
	}

	for name, refused := range map[string]string{
		"no release line":   `{"build":{"release":"1.2.3","go":"go1.99","os":"plan9","arch":"mips"}}`,
		"no build details":  `{"version":"ze 1.2.3 (built 2020-01-02T03:04:05Z)"}`,
		"not a JSON object": `"ze 1.2.3"`,
	} {
		drawn, err := drawShowVersionExtensive(json.RawMessage(refused))
		if err == nil {
			t.Errorf("%s: drawn %q, want a refusal", name, drawn)
		}
	}
}

// invokeShowVersion runs `ze show version <args>` through the handler
// LookupLocal serves and InvokeLocal, and answers its stdout.
func invokeShowVersion(t *testing.T, args ...string) string {
	t.Helper()
	words := append([]string{"show", "version"}, args...)
	handler, rest, err := command.LookupLocal(words, func(string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	if handler == nil {
		t.Fatal("no local handler serves show version")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = writer
	code := command.InvokeLocal(cmdShowVersion, handler, rest)
	os.Stdout = saved
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("ze show version %q exit %d: %s", args, code, out)
	}
	return string(out)
}

// TestShowVersionExtensiveReachesTheLocalHandler asks whether the judgment of
// `ze show version '|' extensive`, and of the one-word view `ze show version
// extensive`, hands the local handler the declared view and no token.
//
// VALIDATES: `| extensive` is a declared view of show version on the local
// route (RegisterPipeFilters), so the judgment hands it to the handler rather
// than refusing the chain.
// PREVENTS: the view existing on the daemon route alone, or the local route
// refusing every chain because its handler prints its own answer.
func TestShowVersionExtensiveReachesTheLocalHandler(t *testing.T) {
	replaced := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(replaced) })

	for _, args := range [][]string{{"|", pipeOpVersionExtensive}, {pipeOpVersionExtensive}} {
		var judged command.ValidatedArgs
		ran := false
		code := command.InvokeLocal(cmdShowVersion, func(validated command.ValidatedArgs) int {
			judged = validated
			ran = true
			return 0
		}, args)
		if code != 0 {
			t.Fatalf("%q: the judgment refused show version (exit %d)", args, code)
		}
		if !ran {
			t.Fatalf("%q: the judgment did not run the handler", args)
		}
		ops := judged.PipeOperations()
		if len(ops) != 1 || ops[0].Name != pipeOpVersionExtensive {
			t.Errorf("%q: declared operations %v, want [extensive]", args, ops)
		}
		if len(judged.Tokens()) != 0 {
			t.Errorf("%q: tokens %v left for the handler, want none", args, judged.Tokens())
		}
	}
}
