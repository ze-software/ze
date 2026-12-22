// Design: docs/architecture/api/commands.md — a declared leaf typed by name or by position

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// fileLeafConfig is a configuration validation accepts, so the answers
// compared are verdicts of a valid file rather than two refusals.
const fileLeafConfig = "bgp {\n    router-id 203.0.113.1;\n    session { asn { local 65000; } }\n}\n"

// TestFileLeafKeyedFormReadsOneFile proves a command whose model declares a
// `file` leaf reads the same one file whether the leaf is typed by name or by
// position.
//
// Goal: `show config validation file f`, `show config graph file f`, `show
// config dump file f` and `show config fmt file f`, the spelling a generated
// MCP tool sends, answer exactly what the positional `... f` answers, on the
// local and the daemon route, and that answer is a success, so two equal
// refusals cannot pass. The keyword was counted as a second file: validation
// refused "takes one config file, got 2", and graph and dump read a file
// named "file".
// Method: each spelling through command.ValidateModelArgs and the registered
// handler (answerOn), comparing code, payload and diagnostic.
func TestFileLeafKeyedFormReadsOneFile(t *testing.T) {
	file := confinedConfigDir(t, fileLeafConfig)

	for _, path := range []string{"show config validation", "show config graph", "show config dump", "show config fmt"} {
		for _, remote := range []bool{false, true} {
			positional := answerOn(t, path, []string{file}, remote)
			if positional.Code != 0 {
				t.Fatalf("%s %s (remote %v) refused a valid config, so this test proves nothing: %s",
					path, file, remote, encodedAnswer(t, positional))
			}
			keyed := answerOn(t, path, []string{"file", file}, remote)
			if encodedAnswer(t, keyed) != encodedAnswer(t, positional) {
				t.Errorf("%s file %s (remote %v) answered\n%s\nthe positional form\n%s",
					path, file, remote, encodedAnswer(t, keyed), encodedAnswer(t, positional))
			}
		}
	}
}

// TestFileLeafIsRequired proves a command that reads one config file is refused
// by the model when no file is typed, whichever flag leaf is typed beside it.
//
// VALIDATES: the `file` leaf of show config dump and show config fmt is
// mandatory, as it is on validation and graph, and the refusal of a dump still
// names show config running, the command that answers with no file.
// PREVENTS: help, completion and the published catalog showing `[file <file>]`,
// a line that refuses when typed without the file.
func TestFileLeafIsRequired(t *testing.T) {
	for _, tc := range []struct {
		path  string
		words []string
		names string
	}{
		{"show config validation", nil, "file <file>"},
		{"show config graph", nil, "file <file>"},
		{"show config dump", nil, "use show config running"},
		{"show config dump", []string{"strip-private"}, "use show config running"},
		{"show config fmt", nil, "file <file>"},
		{"show config fmt", []string{"check"}, "file <file>"},
	} {
		_, err := command.ValidateModelArgs(tc.path, tc.words, nil)
		if err == nil {
			t.Errorf("%s %q: a line with no file was accepted", tc.path, tc.words)
			continue
		}
		for _, want := range []string{"required argument missing: file", tc.names} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s %q: refusal %q does not hold %q", tc.path, tc.words, err, want)
			}
		}
	}
}

// TestValidationKeyedFileWithSecondFileRefused proves the keyed form does not
// hide a second file: `show config validation file a b` names two files and
// is refused, as `show config validation a b` is.
//
// The model declares one `file` leaf, so the second file is a word left over
// after the command's grammar, which every route refuses before the handler
// runs (spec-cli-command-rationalization-families AC-10): the refusal quotes
// the line as typed and its fix keeps only the file the leaf took.
func TestValidationKeyedFileWithSecondFileRefused(t *testing.T) {
	file := confinedConfigDir(t, fileLeafConfig)

	const path = "show config validation"
	for _, tokens := range [][]string{{"file", file, file}, {file, file}} {
		_, err := command.ValidateModelArgs(path, tokens, nil)
		if err == nil {
			t.Fatalf("%s %q: validation of two files was accepted", path, tokens)
		}
		// The one word left over is the second file. A refusal cuts a long
		// word it echoes after 64 characters, so its first 64 are matched.
		if named := `" holds the word ` + file[:min(len(file), 64)]; !strings.Contains(err.Error(), named) {
			t.Errorf("%s %q: refusal %q does not name the second file as the one word left over (%q)", path, tokens, err, named)
		}
		if !strings.Contains(err.Error(), ", which "+path+" does not take") {
			t.Errorf("%s %q: refusal %q does not name the command that refused the word", path, tokens, err)
		}
		lines := strings.Split(err.Error(), "\n")
		if fix, want := lines[len(lines)-1], "fix: "+path+" "+strings.Join(tokens[:len(tokens)-1], " "); fix != want {
			t.Errorf("%s %q: refusal ends %q, want %q: the fix keeps the one file the leaf took", path, tokens, fix, want)
		}
	}
}

// TestDiffLeavesKeyedFormComparesTheSameFiles proves `show config diff` reads
// its two sides from the leaves the model declares, however each is typed.
//
// Goal: `show config diff from a to b`, the spelling a generated MCP tool
// sends, and the mixed `show config diff a to b` answer exactly what the
// positional `show config diff a b` answers, on the local and the daemon
// route, and that answer is a success, so two equal refusals cannot pass.
// Reading the raw tokens counted each keyword as a file, so the keyed form
// was refused for holding four words.
// Method: each spelling through command.ValidateModelArgs and the registered
// handler (answerOn), comparing code, payload and diagnostic.
func TestDiffLeavesKeyedFormComparesTheSameFiles(t *testing.T) {
	file := confinedConfigDir(t, fileLeafConfig)
	// The newer side changes one value, so the answer says which side is
	// which: a keyed form read in the wrong order answers the change reversed.
	newer := filepath.Join(filepath.Dir(file), "newer.conf")
	if err := os.WriteFile(newer, []byte(strings.Replace(fileLeafConfig, "203.0.113.1", "203.0.113.2", 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	const path = "show config diff"
	for _, remote := range []bool{false, true} {
		positional := answerOn(t, path, []string{file, newer}, remote)
		if positional.Code != 0 || !strings.Contains(encodedAnswer(t, positional), "203.0.113.2") {
			t.Fatalf("%s %s %s (remote %v) answered no change, so this test proves nothing: %s",
				path, file, newer, remote, encodedAnswer(t, positional))
		}
		for _, tokens := range [][]string{{"from", file, "to", newer}, {"to", newer, "from", file}, {file, "to", newer}} {
			keyed := answerOn(t, path, tokens, remote)
			if encodedAnswer(t, keyed) != encodedAnswer(t, positional) {
				t.Errorf("%s %q (remote %v) answered\n%s\nthe positional form\n%s",
					path, tokens, remote, encodedAnswer(t, keyed), encodedAnswer(t, positional))
			}
		}
	}
}
