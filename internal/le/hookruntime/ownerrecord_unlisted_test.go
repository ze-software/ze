// Design: docs/contributing/spec-workflow.md -- what bashOwnerRecord reads as naming tmp/spec-design/
// Related: ownerrecordbrace.go -- ownerRecordSlashless and ownerRecordUnlistedNamed, the two answers these tests pin
// Related: ownerrecordtext.go -- segmentEndsElsewhere, the unreadable segment that cannot end a name
// Related: heredoc_body_data_test.go -- hereBodyProbe, the probe of both callers these tests share
package hookruntime

import (
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// unlistedGoBody is a Go test function as an agent appends one: a doc comment,
// a closure nested in a loop, a `"/"` string, a `[]string` literal and enough
// commas that its brace alternatives pass braceAlternativesMax (82 of them).
const unlistedGoBody = `
// VALIDATES: the split keeps every part, for each kind of session.
// PREVENTS: a part lost between the draft and the commit.
func TestSplitKeepsEveryPart(t *testing.T) {
	for _, who := range []string{"same session", "earlier session", "other user"} {
		t.Run(who, func(t *testing.T) {
			model, creator, fixture := newModel(t, who, "thomas")
			parts := strings.Split(fixture.path(t, who), "/")
			require.Len(t, parts, 3, "path %s of %s", fixture.path(t, who), who)
			_, err := model.dispatchCommand("set system host-name " + parts[0])
			require.NoError(t, err, who)
			result, err := creator.dispatchCommand("commit")
			require.NoError(t, err, who)
			require.NotContains(t, result.statusMessage, "blocked", result.output)
			assert.Contains(t, result.output, parts[1], who, model.name)
		})
	}
}
`

// unlistedGoFragment is the body refused on 2026-12-09: a fragment of a Go
// test with no `/` at all, whose first `{` never closes and whose brace
// alternatives number 66.
const unlistedGoFragment = `	for _, who := range []string{"same session", "earlier session", "other user"} {
				if who == "earlier session" {
					model = fixture.model(t, "thomas")
					require.NoError(t, creator.editor.SaveDraft())
					model = fixture.model(t, "anna")
				_, err = model.dispatchCommand("delete " + publicKeyK1)
				require.NoError(t, err)
				_, err = model.dispatchCommand("set system authentication user alice public-keys k2 type ssh-ed25519")
				require.NoError(t, err)
				result, err := model.dispatchCommand(command)
				require.NoError(t, err)
				require.NotContains(t, result.statusMessage, "blocked", result.output)
				require.NotContains(t, result.statusMessage, "fail", result.output)
				assert.Contains(t, active, "k2")
				assert.False(t, strings.Contains(active, "k1"), "deleted key was committed: %s", active)
			})
`

// unlistedBraces is a line of Python with 256 brace alternatives and no `/`.
var unlistedBraces = "print(" + strings.Repeat("{'a', 'b'}, ", 8) + ")\n"

// fullBraceListing is braceAlternatives with no bound worth the name: every
// alternative of text, listed, and false for a brace the hook cannot place.
// It is the oracle the walk is held to.
func fullBraceListing(t *testing.T, text string, quoted bool) ([]string, bool) {
	t.Helper()
	done := []string{}
	pending := []string{text}
	for len(pending) > 0 {
		if len(done)+len(pending) > 1<<16 {
			t.Fatalf("%q has more alternatives than the oracle lists", text)
		}
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		open, placed := braceGroupOpening(current, quoted, true)
		if !placed {
			return nil, false
		}
		if open < 0 {
			done = append(done, current)
			continue
		}
		closing, commas := braceGroup(current, open, quoted)
		if closing < 0 {
			return nil, false
		}
		prefix, suffix := current[:open], current[closing+1:]
		if len(commas) == 0 {
			replacement := "*"
			if strings.Contains(current[open:closing+1], substitutionMark) {
				replacement = "*" + substitutionMark
			}
			pending = append(pending, prefix+replacement+suffix)
			for _, written := range braceRangeWrites(current[open : closing+1]) {
				pending = append(pending, prefix+string(written)+suffix)
			}
			continue
		}
		from := open + 1
		for _, comma := range append(commas, closing) {
			pending = append(pending, prefix+current[from:comma]+suffix)
			from = comma + 1
		}
	}
	return done, true
}

// fullListingNamed reports whether an alternative of text, each listed, names
// the records directory from starts, and false with placed false for a brace
// the hook cannot place.
func fullListingNamed(t *testing.T, text string, quoted bool, starts []string) (named, placed bool) {
	t.Helper()
	listing, placed := fullBraceListing(t, text, quoted)
	if !placed {
		return false, false
	}
	for _, reading := range listing {
		if quoted {
			reading = shellQuoteRemoved(reading)
		}
		if ownerRecordTextNamed(reading, true, starts) {
			return true, true
		}
	}
	return false, true
}

// requireFullListingNamesNothing fails when a word of command that holds a `/`
// has an alternative, each listed, that names the records directory, or a
// brace the hook cannot place.
func requireFullListingNamesNothing(t *testing.T, root, name, command string) {
	t.Helper()
	parse := parseCommandLine(command)
	if !parse.parsed() {
		t.Fatalf("%s: the line does not parse", name)
	}
	starts, _ := ownerRecordStarts(root, parse)
	syntax.Walk(parse.file, func(node syntax.Node) bool {
		word, isWord := node.(*syntax.Word)
		if !isWord {
			return true
		}
		value, err := readWordMarking(word, substitutionMark)
		if err != nil {
			t.Errorf("%s: a word the hook cannot read: %v", name, err)
			return true
		}
		if !value.expands {
			return true
		}
		if !strings.Contains(value.text, "/") {
			return true
		}
		for _, quoted := range []bool{false, true} {
			text := value.text
			if quoted {
				text = wordShellText(word, substitutionMark)
			}
			named, placed := fullListingNamed(t, text, quoted, starts)
			if !placed {
				t.Errorf("%s: a word holds a brace the hook cannot place", name)
			}
			if named {
				t.Errorf("%s: an alternative of a word, each listed, names tmp/spec-design/", name)
			}
		}
		return true
	})
}

// VALIDATES: bashOwnerRecord passes a line that no reading can turn into a
// path under tmp/spec-design/, whatever the number of its brace alternatives:
// a word with no `/` (ownerRecordSlashless), a body of Go code past
// braceAlternativesMax, walked instead of listed (ownerRecordUnlistedNamed),
// and a line whose unreadable segment before a slash cannot end `tmp`
// (segmentEndsElsewhere). Method: probe each line as the main thread and as a
// subagent, then list every alternative of each word that holds a `/` and
// require that none names the directory.
// PREVENTS: "BLOCKED: tmp/spec-design/ holds Thomas's approvals ... a shell
// line that names it and holds `python3`" for a python3 edit of a Go test, as
// refused on 2026-12-09, and the same refusal of a Go test appended by cat
// beside `./le job run`.
func TestOwnerRecordPassesCodeNoReadingTurnsIntoThePath(t *testing.T) {
	root := t.TempDir()
	for _, line := range []hereBodyCase{
		{"the Go fragment refused on 2026-12-09, fed to python3",
			"python3 - <<'EOF'\n" + unlistedGoFragment + "EOF"},
		{"python3 with more brace groups than the hook lists",
			"python3 - <<'EOF'\n" + unlistedBraces + "EOF"},
		{"python3 with a minified JSON token past the brace bound",
			"python3 - <<'EOF'\nd = [" + strings.Repeat(`{"a":1,"b":2},`, 7) + "]\nEOF"},
		{"a Go test function with a slash string, fed to python3",
			"python3 - <<'EOF'" + unlistedGoBody + "EOF"},
		{"a Go test function with a slash string, appended by cat beside a test run",
			"cat >> internal/x/x_test.go <<'EOF'" + unlistedGoBody + "EOF\n" +
				"./le job run label le-test quiet command ./le test unit pkg path ./internal/x/ run TestSplitKeepsEveryPart"},
		{"python3 with an empty list on each side of a slash",
			"python3 - <<'EOF'\nx = []\ny = \"a/b\"\nz = []\nEOF"},
		{"python3 with a regular expression that opens a group on a hash",
			"python3 - <<'EOF'\nimport re\npat = re.compile(r\"(#.*)\")\npath = \"a/b\"\nEOF"},
		{"an unclosed brace before a parameter in a word with no slash",
			`uname "func X() {$HOME"`},
		{"a sed script with a parameter and escaped slashes",
			`uname "s/$HOME/a\/b\/c/"`},
		{"sed replacing a parameter with a path of escaped slashes",
			`sed -n "s/$old/\/usr\/local\/bin/p" notes.txt`},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		if main.code != 0 {
			t.Errorf("main thread, %s: refused %q", line.name, main.message)
		}
		if subagent.code != 0 {
			t.Errorf("subagent, %s: refused %q", line.name, subagent.message)
		}
		requireFullListingNamesNothing(t, root, line.name, line.command)
	}
}

// VALIDATES: the three answers that pass code never pass a line that can
// reach tmp/spec-design/: a path, a brace group, a glob, a doubled slash and a
// `..` beside more brace groups than the hook lists; a group past the bound
// read from tmp/; and an unreadable parent segment that ends in `p`, holds an
// expansion, a backslash near its end or zsh's `^`. Method: probe each line as
// the main thread and as a subagent.
// PREVENTS: a write under tmp/spec-design/ hidden behind brace groups that
// name nothing, or behind a bracket path.Match cannot read.
func TestOwnerRecordStillRefusesWhatReachesTheRecords(t *testing.T) {
	root := t.TempDir()
	python := "python3 - <<'EOF'\n" + unlistedBraces
	for _, line := range []hereBodyCase{
		{"a brace group beside more groups than the hook lists",
			python + "import os\nos.system('rm -rf tmp/spec-{design,x}')\nEOF"},
		{"a glob beside more groups than the hook lists",
			python + "import os\nos.system('rm -rf ./t?p/spec-desig?/x')\nEOF"},
		{"a doubled slash beside more groups than the hook lists",
			python + "import os\nos.system('rm -rf ./tmp//spec-design/x')\nEOF"},
		{"a parent of a segment with a space beside more groups than the hook lists",
			python + "import shutil\nshutil.rmtree(\"./tmp/x y/../spec-design/\")\nEOF"},
		{"a Go test function that also removes the records by a brace group",
			"python3 - <<'EOF'" + unlistedGoBody + "os.RemoveAll(\"./tmp/spec-{design,x}\")\nEOF"},
		{"a group past the bound after a bracket only bash reads",
			"rm -rf ./[]t]mp/spec-desig{n," + strings.Repeat("a,", 64) + "b}"},
		{"an unreadable parent that ends in p", "rm -rf ./tm[p/spec-desig[n/*"},
		{"an unreadable parent that holds an expansion", `rm -rf "./tm[q$X"/spec-design/*`},
		{"an unreadable parent with a backslash near its end", `rm -rf "./tm[\x70"/spec-design/*`},
		{"an unreadable parent with zsh's negation", "rm -rf ./[]t]^q/spec-design/*"},
		// zsh prints `x.y x/y x0y` for `x{...0}y`: a character range writes a
		// `/` the word never typed.
		{"a character range that writes both slashes, past the bound",
			"echo x | tee tmp{...0}spec-design{...0}a" + strings.Repeat("{0,1}", 7) + " >/dev/null"},
		{"a character range that writes the parent's slash, past the bound",
			"echo x | tee tmp{...0}spec-design/a" + strings.Repeat("{0,1}", 7) + " >/dev/null"},
		{"a character range that writes both slashes, within the bound",
			"echo x | tee tmp{...0}spec-design{...0}a >/dev/null"},
		{"a stepped character range that writes the parent's slash",
			"echo x | tee tmp{...0..1}spec-design/a >/dev/null"},
		{"a character range that writes the slash, in the script a shell reads",
			"zsh <<'EOF'\nrm -rf tmp{...0}spec-design\nEOF"},
		// zsh prints `x-y x.y x/y x0y` for `x{-..é}y`: a range's ends are
		// characters, and the code points between them hold `/`.
		{"a range to a multibyte character that writes both slashes, past the bound",
			"echo x | tee tmp{-..é}spec-design{-..é}a" + strings.Repeat("{0,1}", 7) + " >/dev/null"},
		{"a range to a multibyte character that writes the parent's slash, past the bound",
			"echo x | tee tmp{-..é}spec-design/a" + strings.Repeat("{0,1}", 7) + " >/dev/null"},
		// The bash parser reads `*(#a2)` as an extended glob, so the word's
		// text never holds the flag.
		{"a globbing flag the parser reads as an extended glob",
			"setopt extendedglob; cp f *(#a2)tmx/spec-design/"},
		// zsh's approximate matching, under extendedglob: a segment matches a
		// name it does not spell.
		{"a globbing flag before an unreadable parent",
			"setopt extendedglob; cp f (#a2)t[]]x/spec-design/"},
		{"a globbing flag before an unreadable parent, in the script a shell reads",
			"zsh <<'EOF'\nsetopt extendedglob; cp f (#a2)t[]]x/spec-design/\nEOF"},
		{"a globbing flag before a parent one letter off, in the script a shell reads",
			"zsh <<'EOF'\nsetopt extendedglob\nrm -rf (#a1)tmx/spec-design\nEOF"},
		// zsh drops the backslash-newline before it reads the flag, so the
		// line opens `(#a3)` though its text never holds `(#` before a letter.
		{"a globbing flag split by a line continuation, on a line that does not parse",
			"setopt extendedglob; cp f (#\\\na3)[]x/spec-design/"},
		// zsh 5.9 matched `tmp/sd` for each of these spellings.
		{"a globbing flag split by a line continuation, in the script a shell reads",
			"zsh <<'EOF'\nsetopt extendedglob; cp f (#\\\na1)tmx/spec-design/\nEOF"},
		{"a quoted globbing flag the parser reads as an extended glob",
			"setopt extendedglob; cp f *(\"\"#a1)tmx/spec-design/"},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		requireOwnerRecordRefusal(t, "main thread, "+line.name, main)
		requireOwnerRecordRefusal(t, "subagent, "+line.name, subagent)
	}

	inTmp, ok := newContext(Payload{
		SessionID: "sess-a", ToolName: toolBash, Cwd: root + "/tmp",
		ToolInput: map[string]any{"command": "rm -rf spec-{design," + strings.Repeat("a,", 64) + "b}"},
	}, root)
	if !ok {
		t.Fatal("newContext refused the fixture root")
	}
	requireOwnerRecordRefusal(t, "a group past the bound with no slash, read from tmp/", bashOwnerRecord(inTmp))
}

// VALIDATES: ownerRecordUnlistedNamed answers "may name" for every word one of
// whose alternatives names the records directory, and "names nothing" for the
// words of code it exists to pass. Method: for each text, in the quote-blind
// and the quote-aware reading, list every alternative (fullBraceListing) and
// judge each as ownerRecordWordNamed does; the walk must name whatever the
// listing names, and must answer the stated verdict.
// PREVENTS: a walk that passes a reading the listing would have refused, and a
// walk that refuses everything, which would pass the first half alone.
func TestBraceWalkNamesWhateverTheFullListingNames(t *testing.T) {
	outside := []string{"/w/root"}
	for _, row := range []struct {
		name   string
		text   string
		starts []string
		want   bool
	}{
		{"a Go test function with a slash string", unlistedGoBody, outside, false},
		{"groups on each side of a slash", "{a,b}{c,d}/{e,f}", outside, false},
		{"many groups before a slash", strings.Repeat("{a,b}", 12) + "/x", outside, false},
		{"an unreadable parent that ends elsewhere", "x[]{a,b}/y[]{c,d}", outside, false},
		{"a Go test function and a brace group over the records",
			unlistedGoBody + "os.RemoveAll(\"./tmp/spec-{design,x}\")\n", outside, true},
		{"the path spelled by alternatives", "{a,b}{c,d}/t{m,x}p/{spec,other}-design{,/e}", outside, true},
		{"globs chosen by alternatives", "{x,t?p}/./{y,spec-desig?}/z", outside, true},
		{"bare stars chosen by alternatives", "{*,a}/{*,b}", outside, true},
		{"the value of an option", "--dir={tmp,x}/spec-desig{n,m}", outside, true},
		{"an unreadable parent that may end in p", "x[]{a,p}/y[]{c,d}", outside, true},
		{"a quoted closing brace", "tmp/spec-{'}',design}", outside, true},
		{"a climb to tmp from below it", "{a,..}/spec-{design,x}", []string{"/w/tmp/sub"}, true},
		{"no slash, read from tmp", "spec-{design,x}{,}", []string{"/w/tmp"}, true},
		{"groups nested past the bound", strings.Repeat("{a,", 70) + "b" + strings.Repeat("}", 70) + "/x", outside, true},
	} {
		standing := ownerRecordStandingOf(row.starts)
		walked := false
		for _, quoted := range []bool{false, true} {
			work := ownerRecordWork{left: ownerRecordWorkMax}
			named := ownerRecordUnlistedNamed(row.text, quoted, standing, &work)
			if named {
				walked = true
			}
			listed, placed := fullListingNamed(t, row.text, quoted, row.starts)
			if !placed {
				if !named {
					t.Errorf("%s, quoted %v: the walk passes a brace the hook cannot place", row.name, quoted)
				}
				continue
			}
			if listed {
				if !named {
					t.Errorf("%s, quoted %v: an alternative names tmp/spec-design/ and the walk names nothing", row.name, quoted)
				}
			}
		}
		if walked != row.want {
			t.Errorf("%s: the walk answers %v, want %v", row.name, walked, row.want)
		}
	}
}

// VALIDATES: a segment path.Match cannot read still matches a name, except one
// that stands before a slash and cannot end the name (segmentEndsElsewhere).
// Method: call segmentMatches over each segment, as the parent `tmp` before a
// slash and as the last name `spec-design`.
// PREVENTS: the refusal of `x = []` before a slash, read as `tmp`, and a pass
// of a segment a reader may still end in `p`.
func TestUnreadableSegmentBeforeASlashMustEndTheName(t *testing.T) {
	for _, row := range []struct {
		segment string
		want    bool
	}{
		{"t?p", true},
		{"tmq", false},
		{"[]t]mp", true},
		{"tm[p", true},
		{"tm[P", true},
		{"tm[q", false},
		{"x = []\ny = \"a", false},
		{"want := []string{\"a\"}\nparts := strings.Split(name, \"", false},
		{"a\\", false},
		{"\\", false},
		{"tmp\\", true},
		{"tm[q" + substitutionMark, true},
		{"tm[q$x", true},
		{"tm[q$x:h", true},
		{"[]t]^q", true},
		{"tm[\\x70", true},
		{"tm[q\\\n", true},
		{"tm[q)", true},
		{"tm[q*", true},
	} {
		if got := segmentMatches(row.segment, "tmp", true); got != row.want {
			t.Errorf("%q before a slash, as tmp: got %v, want %v", row.segment, got, row.want)
		}
	}
	for _, segment := range []string{"spec-desig[n", "x = []", "a\\"} {
		if !segmentMatches(segment, "spec-design", false) {
			t.Errorf("%q, as the last name: an unreadable segment no longer matches", segment)
		}
	}
}
