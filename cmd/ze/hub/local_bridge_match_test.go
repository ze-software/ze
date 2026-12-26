package hub

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/doctor"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/statestore"
)

// matchUndeclaredWord is a word no command declares as a keyword, so a call
// carrying it is refused by the argument validator on both routes.
const matchUndeclaredWord = "ze-match-no-such-word"

// matchStringValue is the value a mandatory string leaf gets. The file
// commands (show config graph, validation, plugin declarations config) read
// it as a file name, so the test writes matchConfig under that name.
const matchStringValue = "x"

// TestLocalCommandDaemonMatchesLocal runs every local-data command the daemon
// serves through the local route and through the daemon dispatcher, and
// compares what an operator reads.
//
// VALIDATES: AC-4. The commands are the local-data registrations whose path
// the dispatcher pluginserver.NewServer builds serves under the same path, so
// a new served command is checked with no edit here. Each is called with the
// arguments its YANG leaves admit (every mandatory leaf gets a value its
// declaration accepts), once through command.ServeLocal with `| json` and
// once through Dispatcher.Dispatch, whose payload is rendered by the same
// `| json` chain. Either both routes answer and the JSON is identical, or
// both refuse and the refusal reads the same bytes: the local Diagnostic on
// stderr against the SSH rendering of the dispatch error. The one exception is
// the command path of a local command at an offline root: a refusal quotes the
// line as typed and names a fix that runs where it was typed, so the local
// route names the root (`thanks`) where the daemon route names its daemon
// path (`show thanks list`), and every other byte must match
// (matchRefusalOnDaemon). A second call per
// command carries a word no leaf declares, and both routes must refuse it in
// the same bytes.
// A newly generated WireGuard keypair is checked for a valid, fresh private
// scalar and its corresponding public key on each route, rather than equality
// between two independently random answers (matchGeneratedKeypairs).
//
// A command that produces a file (registry.Meta.Artifact) names it where each
// route is designed to keep it: the local route is given a directory of the
// test's own and the daemon a store of the test's own, and the two documents
// must agree on every field but those the declaration names (matchArtifact).
// PREVENTS: the daemon route answering a command other than the local route
// does, or refusing it in other words. A refusal may differ only where the
// local route refuses too and the daemon route names the local command to
// run instead (show bgp encode with no route reads standard input, which only
// the local process has): that difference is by design, and it is logged.
// The answer may differ only where both routes exit non-zero, the daemon
// route refused with no payload, and the fix line of its refusal is exactly
// `ze` and the daemon input's words once quoting is removed (show plugin
// conformance run starts the program the command line names, which the
// daemon refuses to do for a remote caller): that is the same by-design
// deferral, and it is logged too. The readiness check (doctor) answers on both
// routes, and its local exit code is the verdict its answer states, which the
// daemon route carries as data (matchDoctorVerdict).
func TestLocalCommandDaemonMatchesLocal(t *testing.T) {
	// The commands run for real, and some write state (delete debug profile
	// name opens debug.zefs in the working directory); a directory of the
	// test's own keeps that out of the checkout. It is also a directory the
	// daemon route confines file arguments to, and XDG_CONFIG_HOME points at
	// another empty one, so the operator's own configuration directory is
	// neither read nor named in a refusal.
	//
	// ze.config.dir is pinned to that working directory as well: debug.zefs
	// and every other store a command opens resolve through it
	// (paths.DefaultConfigDir), and an earlier test whose run() published a
	// file source's directory there would otherwise send both routes into a
	// directory that test already removed, where each refusal names its own
	// random temp file and the comparison fails on a name, not on behavior.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	work := t.TempDir()
	t.Chdir(work)
	previousConfigDir := env.Get("ze.config.dir")
	if err := env.Set("ze.config.dir", work); err != nil {
		t.Fatalf("pin ze.config.dir: %v", err)
	}
	t.Cleanup(func() {
		if err := env.Set("ze.config.dir", previousConfigDir); err != nil {
			t.Errorf("restore ze.config.dir: %v", err)
		}
	})
	for _, name := range []string{matchStringValue, matchUndeclaredWord} {
		if err := os.WriteFile(name, []byte(matchConfig), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("daemon dispatcher: %v", err)
	}
	t.Cleanup(server.Stop)
	d := server.Dispatcher()

	// `ze doctor` answers by asking the running daemon for its show doctor
	// answer and drawing it (internal/component/doctor/local_route.go), and
	// answers alone, with a doctor-runtime-not-checked row, only when no
	// daemon answers. The daemon here is the dispatcher in this process, which
	// no SSH listener fronts, so the local route is handed that dispatcher:
	// it is then compared as an operator with a running daemon reads it.
	t.Cleanup(doctor.SetDaemonExecForTest(func(line string) (string, error) {
		resp, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, line)
		if dispatchErr != nil {
			return "", dispatchErr
		}
		encoded, err := json.Marshal(resp.Data)
		if err != nil {
			return "", err
		}
		return string(encoded), nil
	}))

	checked := 0
	for _, entry := range command.ListLocal() {
		// A local command at an offline root is served by the daemon under
		// the path its registration declares (registry.Meta.DaemonPath), so
		// that is the path the daemon route is asked.
		daemonPath := entry.Path
		if entry.Meta.DaemonPath != "" {
			daemonPath = entry.Meta.DaemonPath
		}
		served := d.Lookup(daemonPath)
		if served == nil || served.Name != daemonPath {
			continue
		}
		handler, rest := command.LookupLocalData(strings.Fields(entry.Path))
		if handler == nil || len(rest) != 0 {
			continue
		}
		checked++
		args := matchMandatoryArgs(served.ArgDefs)
		local := matchInput(entry.Path, args)
		daemon := matchInput(daemonPath, args)
		t.Run(entry.Path, func(t *testing.T) {
			if artifact := entry.Meta.Artifact; artifact != nil {
				matchArtifact(t, d, local, artifact)
				matchArtifact(t, d, local+" "+matchUndeclaredWord, artifact)
				return
			}
			spelling := matchSpelling{local: entry.Path, daemon: daemonPath}
			matchRoutes(t, d, spelling, local, daemon)
			matchRoutes(t, d, spelling, local+" "+matchUndeclaredWord, daemon+" "+matchUndeclaredWord)
		})
	}
	if checked == 0 {
		t.Fatal("the dispatcher serves no local-data command: the bridge loaded nothing")
	}

	matchHistoryStoreStates(t, d, work)
}

// matchHistoryStoreStates runs `show config history` on both routes against
// the store states the loop above never meets, because its working directory
// holds no store: a canonical blob where the store should be, a store folder
// that cannot be opened, and a store that answers.
//
// VALIDATES: AC-4 for the store the history opens. The daemon route opens the
// store beside the path it resolved, so every refusal of that open, and the
// rows of a store that answers, must read as the local route's do.
// PREVENTS: a refusal on the daemon route naming the resolved absolute path
// the caller never typed. It runs after the loop because each state changes
// what every store-reading command would answer there.
func matchHistoryStoreStates(t *testing.T, d *plugindispatch.Dispatcher, work string) {
	t.Helper()
	// Both routes are typed the same line, so no word of a refusal is spelled
	// differently between them.
	matchHistorySpelling := matchSpelling{local: "show config history", daemon: "show config history"}
	history := matchHistorySpelling.local + " " + matchStringValue

	t.Run("show config history with a blob artifact", func(t *testing.T) {
		blob := filepath.Join(work, storage.BlobName)
		if err := os.WriteFile(blob, []byte("not a store"), 0o600); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Remove(blob); err != nil {
				t.Errorf("remove %s: %v", blob, err)
			}
		}()
		matchRoutes(t, d, matchHistorySpelling, history, history)
	})

	// A superuser ignores the mode, and then both routes open the folder:
	// the comparison still holds, over an answer instead of a refusal.
	t.Run("show config history with an unreadable store folder", func(t *testing.T) {
		folder := filepath.Join(work, "unreadable")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, matchStringValue), []byte(matchConfig), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(folder, storage.TreeName), 0o700); err != nil {
			t.Fatal(err)
		}
		// Search access lets both routes find the file and the tree, and
		// without read access the store folder itself cannot be opened.
		if err := os.Chmod(folder, 0o300); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Chmod(folder, 0o700); err != nil {
				t.Errorf("restore mode of %s: %v", folder, err)
			}
		}()
		inside := "show config history unreadable/" + matchStringValue
		matchRoutes(t, d, matchHistorySpelling, inside, inside)
	})

	t.Run("show config history with a store", func(t *testing.T) {
		store, err := storage.Create(work)
		if err != nil {
			t.Fatalf("create store: %v", err)
		}
		file := filepath.Join(work, matchStringValue)
		if err := store.WriteVersion(file, []byte(matchConfig), time.Now()); err != nil {
			t.Fatalf("write version: %v", err)
		}
		if err := store.Close(); err != nil {
			t.Fatalf("close store: %v", err)
		}
		matchRoutes(t, d, matchHistorySpelling, history, history)
	})
}

// matchInput is a command path followed by its mandatory arguments, if any.
func matchInput(path, args string) string {
	if args == "" {
		return path
	}
	return path + " " + args
}

// matchRoutes runs input on the local route and daemonInput on the daemon
// route, and fails when an operator would read a different answer or a
// different refusal. The two inputs differ only for a local command at an
// offline root, whose daemon path its registration declares: spelling names
// the command path each input starts with, and a refusal may differ only in
// that path, each route naming the one its operator types
// (matchRefusalOnDaemon).
func matchRoutes(t *testing.T, d *plugindispatch.Dispatcher, spelling matchSpelling, input, daemonInput string) {
	t.Helper()
	piped := input + " | json"

	stdout, stderr := redirectProcessOutput(t)
	localAnswer, localCode, localServed := command.ServeLocal(piped, "")
	localWritten := restoreProcessOutput(t, stdout, stderr)
	if !localServed {
		t.Fatalf("%q: the local route does not serve it", input)
	}

	resp, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, daemonInput)
	remoteAnswer, remoteRefusal := matchRemoteRendering(t, daemonInput+" | json", resp, dispatchErr)
	if input == "request wireguard keypair" {
		if localCode != 0 {
			t.Fatalf("local keypair route must succeed: exit %d", localCode)
		}
		if dispatchErr != nil {
			t.Fatal("daemon keypair route must succeed")
		}
		if localWritten != "" {
			t.Fatal("local keypair route wrote outside its answer")
		}
		if remoteRefusal != "" {
			t.Fatal("daemon keypair route wrote outside its answer")
		}
		matchGeneratedKeypairs(t, localAnswer, remoteAnswer)
		return
	}
	if input == matchDoctorInput {
		matchDoctorVerdict(t, localAnswer, localCode, localWritten, remoteAnswer, remoteRefusal, dispatchErr)
		return
	}

	if (localCode == 0) != (dispatchErr == nil) {
		t.Errorf("%q: local exit %d (stderr %q), daemon error %v: one route answered and the other refused", input, localCode, localWritten, dispatchErr)
		return
	}
	if dispatchErr != nil && remoteAnswer == "" && matchDefersToLocal(remoteRefusal, daemonInput) {
		t.Logf("%q: the daemon route defers to the local command, by design\nlocal:  %q\ndaemon: %q", input, localWritten, remoteRefusal)
		return
	}
	if strings.TrimRight(localAnswer, "\n") != strings.TrimRight(remoteAnswer, "\n") {
		t.Errorf("%q: answers differ under | json, first at byte %d\nlocal:  %s\ndaemon: %s", input, matchFirstDifference(localAnswer, remoteAnswer), matchAround(localAnswer, remoteAnswer), matchAround(remoteAnswer, localAnswer))
	}
	if dispatchErr != nil && remoteRefusal != matchRefusalOnDaemon(localWritten, spelling) {
		if strings.Contains(remoteRefusal, "'ze "+input) {
			t.Logf("%q: the daemon route defers to the local command, by design\nlocal:  %q\ndaemon: %q", input, localWritten, remoteRefusal)
			return
		}
		t.Errorf("%q: refusals differ\nlocal:  %q\ndaemon: %q", input, localWritten, remoteRefusal)
	}
}

// matchSpelling is the command path the local route is typed (local) and the
// one the daemon route is typed (daemon). They differ only for a local command
// at an offline root, whose registration names its daemon path
// (registry.Meta.DaemonPath): `thanks` locally, `show thanks list` on the
// daemon, where no `thanks` command is served (docs/architecture/api/
// commands.md, the offline-root table).
type matchSpelling struct {
	local  string
	daemon string
}

// matchRefusalOnDaemon answers the local route's refusal as the daemon route
// must write it. A refusal quotes the line as its operator typed it and names
// a fix that runs where it was typed (the leftover-word refusal,
// internal/component/command tail_judgment.go leftoverRefusal), so the local
// route names the offline root and the daemon route its daemon path.
//
// The path is rewritten only at the four places that refusal names the
// command: the start of the quoted typed line (`error: "<path> ...`), the
// path in `, which <path> does not take`, the line that opens
// `<path> declares no argument or view that takes them`, and the start of
// the fix (`fix: <path>`). Every other byte must match as printed, so a
// refusal of another form (the usage text `doctor` prints for an unexpected
// argument) is compared unchanged, and a daemon refusal that names the
// offline root at one of those places, a fix that does not run there, fails.
func matchRefusalOnDaemon(refusal string, spelling matchSpelling) string {
	if spelling.local == spelling.daemon {
		return refusal
	}
	local, daemon := spelling.local, spelling.daemon
	lines := strings.Split(refusal, "\n")
	for i, line := range lines {
		line = matchRewriteLead(line, `error: "`, local, daemon)
		line = strings.Replace(line, ", which "+local+" does not take", ", which "+daemon+" does not take", 1)
		line = matchRewriteLead(line, "", local+" declares no argument or view that takes them", daemon+" declares no argument or view that takes them")
		lines[i] = matchRewriteLead(line, "fix: ", local, daemon)
	}
	return strings.Join(lines, "\n")
}

// matchRewriteLead answers line with lead+local at its start written as
// lead+daemon, when local there ends at the end of the line, a space or a
// closing quote, so it is the whole command and not the start of a longer
// word. Any other line is answered unchanged.
func matchRewriteLead(line, lead, local, daemon string) string {
	rest, found := strings.CutPrefix(line, lead+local)
	if !found {
		return line
	}
	if rest == "" {
		return lead + daemon
	}
	if rest[0] == ' ' {
		return lead + daemon + rest
	}
	if rest[0] == '"' {
		return lead + daemon + rest
	}
	return line
}

// matchDoctorInput is the readiness check, whose local exit code carries its
// verdict: `ze doctor` exits 1 when the box is not ready, printed or piped
// (doctor's exitNotReady), while the daemon route answers the same verdict as
// data, because a remote caller reads `ready` and has no exit code to read.
const matchDoctorInput = "doctor"

// matchDoctorVerdict compares the two routes of the readiness check: both
// answer, neither refuses, the answers are identical under `| json`, and the
// local exit code is the verdict the answer states (0 when `ready` is true, 1
// when it is false).
func matchDoctorVerdict(t *testing.T, localAnswer string, localCode int, localWritten, remoteAnswer, remoteRefusal string, dispatchErr error) {
	t.Helper()
	if dispatchErr != nil {
		t.Fatalf("%q: the daemon route refused (%v, %q): it answers the verdict as data", matchDoctorInput, dispatchErr, remoteRefusal)
	}
	if localWritten != "" {
		t.Fatalf("%q: the local route wrote %q outside its answer", matchDoctorInput, localWritten)
	}
	if strings.TrimRight(localAnswer, "\n") != strings.TrimRight(remoteAnswer, "\n") {
		t.Fatalf("%q: answers differ under | json, first at byte %d\nlocal:  %s\ndaemon: %s", matchDoctorInput, matchFirstDifference(localAnswer, remoteAnswer), matchAround(localAnswer, remoteAnswer), matchAround(remoteAnswer, localAnswer))
	}
	var verdict struct {
		Ready *bool `json:"ready"`
	}
	if err := json.Unmarshal([]byte(localAnswer), &verdict); err != nil {
		t.Fatalf("%q: the answer is not the readiness document: %v\n%s", matchDoctorInput, err, localAnswer)
	}
	if verdict.Ready == nil {
		t.Fatalf("%q: the answer carries no ready verdict:\n%s", matchDoctorInput, localAnswer)
	}
	want := 0
	if !*verdict.Ready {
		want = 1
	}
	if localCode != want {
		t.Errorf("%q: local exit %d for ready=%t, want %d", matchDoctorInput, localCode, *verdict.Ready, want)
	}
}

// matchDefersToLocal answers whether refusal is an operator error whose fix,
// its last line after the "fix: " label, is exactly the local command for
// daemonInput: `ze` and the input's words, once the quoting the fix puts
// around a value is removed. A fix that adds anything (an environment prefix,
// a sentence around the command, a trailing word) is not the deferral.
func matchDefersToLocal(refusal, daemonInput string) bool {
	rendered, err := opererr.FromRendered(strings.TrimRight(refusal, "\n"))
	if err != nil {
		return false
	}
	fix := rendered.Fix()
	if strings.Contains(fix, "\n") {
		return false
	}
	words, closed := matchUnquotedWords(fix)
	if !closed {
		return false
	}
	return slices.Equal(words, append([]string{"ze"}, strings.Fields(daemonInput)...))
}

// matchUnquotedWords splits a fix line into the words it names, removing the
// Go quoting, or the single quotes plugin.ShellQuoted writes, around a quoted
// word. It answers false for a quote that does not close, so a malformed fix is
// never read as the local command.
func matchUnquotedWords(line string) ([]string, bool) {
	var words []string
	rest := strings.TrimLeft(line, " ")
	for rest != "" {
		if rest[0] == '\'' {
			value, after, closed := strings.Cut(rest[1:], "'")
			if !closed {
				return nil, false
			}
			// No argument of this test holds a quote, so text that touches the
			// closing one is not a word it can compare.
			if after != "" && after[0] != ' ' {
				return nil, false
			}
			words = append(words, strings.Fields(value)...)
			rest = strings.TrimLeft(after, " ")
			continue
		}
		if rest[0] != '"' {
			word, after, _ := strings.Cut(rest, " ")
			words = append(words, word)
			rest = strings.TrimLeft(after, " ")
			continue
		}
		quoted, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return nil, false
		}
		value, err := strconv.Unquote(quoted)
		if err != nil {
			return nil, false
		}
		words = append(words, strings.Fields(value)...)
		rest = strings.TrimLeft(rest[len(quoted):], " ")
	}
	return words, true
}

// matchArtifact runs a command that produces a file on both routes, the way
// its registry.Artifact declares, and fails when either location is not the
// kind its route is designed to answer (a file under the directory the local
// route was given, a key `show data cat` reads on the daemon) or when the two
// documents differ in any field the declaration does not name. A refusal
// must read the same bytes on both routes.
func matchArtifact(t *testing.T, d *plugindispatch.Dispatcher, input string, artifact *registry.Artifact) {
	t.Helper()
	// The daemon keeps the file in the store `show data cat` reads, the one
	// under ze.config.dir; a directory of this call's own holds it, so no
	// other command's answer sees the store or the file.
	configDir := t.TempDir()
	previousConfigDir := env.Get("ze.config.dir")
	if err := env.Set("ze.config.dir", configDir); err != nil {
		t.Fatalf("%q: pin ze.config.dir: %v", input, err)
	}
	t.Cleanup(func() {
		if err := env.Set("ze.config.dir", previousConfigDir); err != nil {
			t.Errorf("%q: restore ze.config.dir: %v", input, err)
		}
	})
	store, err := storage.Create(configDir)
	if err != nil {
		t.Fatalf("%q: daemon store: %v", input, err)
	}
	previous := statestore.Store()
	statestore.SetStore(store)
	t.Cleanup(func() {
		statestore.SetStore(previous)
		if err := store.Close(); err != nil {
			t.Errorf("%q: close daemon store: %v", input, err)
		}
	})
	// A file the input names is read relative to the working directory on
	// both routes, and the daemon route reads it only inside the configuration
	// directories, which no longer hold the caller's directory once
	// ze.config.dir moved to this call's own (command.CallerPath). Working in
	// configDir, with the same files the caller's directory holds, gives the
	// daemon route the file the local route reads, as the caller's directory
	// does for matchRoutes.
	t.Chdir(configDir)
	for _, name := range []string{matchStringValue, matchUndeclaredWord} {
		if err := os.WriteFile(name, []byte(matchConfig), 0o600); err != nil {
			t.Fatalf("%q: write %s: %v", input, name, err)
		}
	}
	destination := t.TempDir()

	stdout, stderr := redirectProcessOutput(t)
	localAnswer, localCode, localServed := command.ServeLocal(input+" "+artifact.LocalArgs+" "+destination+" | json", "")
	localWritten := restoreProcessOutput(t, stdout, stderr)
	if !localServed {
		t.Fatalf("%q: the local route does not serve it", input)
	}
	resp, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, input)
	remoteAnswer, remoteRefusal := matchRemoteRendering(t, input+" | json", resp, dispatchErr)
	if (localCode == 0) != (dispatchErr == nil) {
		t.Errorf("%q: local exit %d (stderr %q), daemon error %v: one route answered and the other refused", input, localCode, localWritten, dispatchErr)
		return
	}
	if dispatchErr != nil {
		if remoteRefusal != localWritten {
			t.Errorf("%q: refusals differ\nlocal:  %q\ndaemon: %q", input, localWritten, remoteRefusal)
		}
		return
	}

	local := matchArtifactDocument(t, input, "local", localAnswer)
	remote := matchArtifactDocument(t, input, "daemon", remoteAnswer)
	matchArtifactFile(t, input, destination, local[artifact.LocalField])
	matchArtifactKey(t, d, input, remote[artifact.DaemonField])
	delete(local, artifact.LocalField)
	delete(remote, artifact.DaemonField)
	matchDropFields(local, artifact.Volatile)
	matchDropFields(remote, artifact.Volatile)
	localJSON, err := json.Marshal(local)
	if err != nil {
		t.Fatalf("%q: local document: %v", input, err)
	}
	remoteJSON, err := json.Marshal(remote)
	if err != nil {
		t.Fatalf("%q: daemon document: %v", input, err)
	}
	if !bytes.Equal(localJSON, remoteJSON) {
		t.Errorf("%q: documents differ outside the declared fields\nlocal:  %s\ndaemon: %s", input, localJSON, remoteJSON)
	}
}

// matchArtifactDocument decodes one route's `| json` answer as an object.
// Both routes answer the command's typed document, so the answer is that
// document; a blob, or any answer that is not one object, fails.
func matchArtifactDocument(t *testing.T, input, route, answer string) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal([]byte(answer), &document); err != nil {
		t.Fatalf("%q: the %s answer is no JSON object: %v\n%s", input, route, err, answer)
	}
	if _, isBlob := document["blob"]; isBlob {
		t.Fatalf("%q: the %s answer is a blob, not the command's typed document: %s", input, route, answer)
	}
	return document
}

// matchArtifactFile fails unless location is the path of a regular file in
// destination, the directory the local route was given.
func matchArtifactFile(t *testing.T, input, destination string, location any) {
	t.Helper()
	path, isString := location.(string)
	if !isString {
		t.Errorf("%q: the local answer names no file: %#v", input, location)
		return
	}
	if filepath.Dir(path) != destination {
		t.Errorf("%q: the local route wrote %s, outside the directory it was given (%s)", input, path, destination)
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Errorf("%q: the local answer names %s, which cannot be read: %v", input, path, err)
		return
	}
	if !info.Mode().IsRegular() {
		t.Errorf("%q: the local answer names %s, which is no regular file", input, path)
	}
}

// matchArtifactKey fails unless location is a key the daemon's store holds,
// read back the way a remote caller is told to: `show data cat | limit key <key>`.
func matchArtifactKey(t *testing.T, d *plugindispatch.Dispatcher, input string, location any) {
	t.Helper()
	key, isString := location.(string)
	if !isString {
		t.Errorf("%q: the daemon answer names no store key: %#v", input, location)
		return
	}
	resp, err := d.Dispatch(&plugindispatch.CommandContext{}, "show data cat | limit key "+key)
	if err != nil {
		t.Errorf("%q: the daemon answer names %s, which show data cat refuses: %v", input, key, err)
		return
	}
	if resp == nil {
		t.Errorf("%q: show data cat %s answered nothing", input, key)
		return
	}
	if resp.Data == nil {
		t.Errorf("%q: show data cat %s answered no bytes", input, key)
	}
}

// matchDropFields removes every field named in names from value, at any
// depth. The recursion is bounded by the nesting of one command's answer,
// which the test itself just decoded.
func matchDropFields(value any, names []string) {
	switch node := value.(type) {
	case map[string]any:
		for _, name := range names {
			delete(node, name)
		}
		for _, child := range node {
			matchDropFields(child, names)
		}
	case []any:
		for _, child := range node {
			matchDropFields(child, names)
		}
	}
}

// matchRemoteRendering renders a dispatch result the way the SSH exec
// channel does: the payload through the input's pipe chain, and an error as
// the operator line (the refusal as written, or "error: " and the text).
func matchRemoteRendering(t *testing.T, piped string, resp *plugin.Response, dispatchErr error) (answer, refusal string) {
	t.Helper()
	if dispatchErr != nil {
		if line, refused := plugin.RefusalLine(dispatchErr); refused {
			refusal = line + "\n"
		} else {
			refusal = "error: " + dispatchErr.Error() + "\n"
		}
	}
	if resp == nil || resp.Data == nil {
		return "", refusal
	}
	_, format, pipeErr := command.ProcessPipesDefaultFormatChecked(piped, "")
	if pipeErr != "" {
		t.Fatalf("%q: pipe chain refused: %s", piped, pipeErr)
	}
	encoded, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("%q: daemon payload: %v", piped, err)
	}
	return format(string(encoded)), refusal
}

// matchMandatoryArgs answers a value for every mandatory leaf, in declared
// order, that its declaration accepts: the first enum value, the low end of
// the first range, or a word inside the declared length. A leaf a value must
// name state for (a file, a key) gets that word, and the routes are then
// compared on how they refuse it.
func matchMandatoryArgs(defs []command.ArgDef) string {
	var words []string
	for i := range defs {
		if !defs[i].Mandatory() {
			continue
		}
		words = append(words, matchValue(&defs[i]))
	}
	return strings.Join(words, " ")
}

// matchValue answers one value the leaf's declaration accepts.
func matchValue(def *command.ArgDef) string {
	switch def.Kind() {
	case command.ArgEnum, command.ArgUnion:
		values := slices.Collect(def.EnumValues())
		if len(values) > 0 {
			return values[0]
		}
		return "x"
	case command.ArgUint:
		for r := range def.Ranges() {
			return strconv.FormatUint(r.Min, 10)
		}
		return "0"
	case command.ArgString:
		return matchStringValue
	case command.ArgFlag:
		// A flag is the keyword alone (command.ArgFlag), so naming the leaf
		// is the whole argument.
		return def.Name()
	}
	panic("BUG: matchValue: argument kind " + strconv.Itoa(int(def.Kind())) + " has no matching value")
}

// matchFirstDifference answers the offset of the first byte a and b differ at.
func matchFirstDifference(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// matchAround answers the part of a around its first difference from b, so a
// failure names what differs rather than printing two whole answers.
func matchAround(a, b string) string {
	at := matchFirstDifference(a, b)
	return a[max(0, at-120):min(len(a), at+120)]
}
