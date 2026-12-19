// Design: docs/contributing/spec-workflow.md -- what bashOwnerRecord reads as naming tmp/spec-design/
// Related: ownerrecordnameless.go -- ownerRecordNamelessBodies, the bodies that can name nothing
// Related: ownerrecord_unlisted_test.go -- unlistedBraces, the 256 alternatives these bodies share
package hookruntime

import (
	"path/filepath"
	"strings"
	"testing"
)

// unplacedBrace is a line of Python that edits Go code and holds a `{` the hook
// cannot place: it closes in no reading of the line, and a backquote stands
// before the `}` a later shell might close it with.
const unplacedBrace = "s = s.replace('func f() {', 'x := `a/b` {}')\n"

// refusedConntrackEdit is the whole line refused on 2026-12-18 at 13:08, less
// the commands after the here-document: a python3 edit of a Go test whose text
// holds JSON between backquotes.
const refusedConntrackEdit = "python3 - <<'EOF'\n" +
	"p='internal/component/firewall/conntrack_helpers_engine_test.go'\n" +
	"s=open(p).read()\n" +
	"old='''\tfor name, sections := range map[string][]sdk.ConfigSection{\n" +
	"\t\t\"idle config\":      nil,\n" +
	"\t\t\"conntrack helper\": {conntrackSection(`{\"system\":{\"conntrack\":{\"module\":[\"ftp\"]}}}`)},\n" +
	"\t} {'''\n" +
	"assert old in s\n" +
	"new='''\town := `{\"firewall\":{\"backend\":\"engine-restart\",\"table\":{\"own\":{\"family\":\"inet\",\"chain\":{\"input\":" +
	"{\"type\":\"filter\",\"hook\":\"input\",\"priority\":\"0\",\"policy\":\"accept\"}}}}}}`\n" +
	"\tfor name, sections := range map[string][]sdk.ConfigSection{\n" +
	"\t\t\"idle config\":         nil,\n" +
	"\t\t\"engine's own tables\": {{Root: ConfigRoot, Data: own}},\n" +
	"\t} {'''\n" +
	"s=s.replace(old,new)\n" +
	"open(p,'w').write(s)\n" +
	"EOF"

// pythonBody answers the line that hands body to python3 in a quoted
// here-document.
func pythonBody(body string) string {
	return "python3 - <<'EOF'\n" + body + "EOF"
}

// VALIDATES: bashOwnerRecord passes a python3 body that edits code and in which
// nothing may stand for `spec-design` (ownerRecordNamelessBodies), whatever
// refused it before: a `{` the hook cannot place, more brace groups than it
// lists beside a `(#<` or a `[`, or a bracket that never closes. Method: each
// row is a line refused on 2026-12-17 or 2026-12-18 cut down to the bytes that
// refused it; probe it as the main thread and as a subagent.
// PREVENTS: "a shell line that names it and holds `python3`" for a python3 edit
// of Go code that names no path there, which stopped a main session and more
// than ten agents on 2026-12-18.
func TestOwnerRecordPassesABodyThatNamesNothing(t *testing.T) {
	root := t.TempDir()
	for _, line := range []hereBodyCase{
		{"a Go edit refused whole on 2026-12-18", refusedConntrackEdit},
		{"an unplaced brace before a backquote", pythonBody(unplacedBrace)},
		{"an unplaced brace before an escaped quote", pythonBody("s = s.replace('if x {', 'f(\"a/b\\\\\") {}')\n")},
		{"an unplaced brace inside the journal's token", pythonBody("print('''{/`,{}''')\n")},
		{"a brace only the quote-aware reading closes", pythonBody("m = {\"open\": \"{\", \"path\": \"a/b\"}\n")},
		{"an unclosed brace beside more groups than the hook lists",
			pythonBody(unlistedBraces + "s = s.replace('if err != nil {', 'a/b')\n")},
		{"a parenthesis, a hash and no flag letter, past the bound",
			pythonBody(unlistedBraces + "doc = '''// (#<id> sum)'''\n")},
		{"two brackets in segments that do not touch, past the bound",
			pythonBody(unlistedBraces + "n = len(x[0])/2\np = 'a/b'\nq = []\n")},
		{"a comment pattern before list comprehensions",
			pythonBody("y = [re.sub(r'\\s+//.*', '', x) for x in z[1:]]\nd = [x for x in y if not x.startswith('//')]\n")},
		{"an unclosed bracket in a body read from the system's /tmp",
			"cd /tmp; " + pythonBody("print(n,[round(x) for x in s])\n")},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		if main.code != 0 {
			t.Errorf("main thread, %s: refused %q", line.name, main.message)
		}
		if subagent.code != 0 {
			t.Errorf("subagent, %s: refused %q", line.name, subagent.message)
		}
	}
}

// VALIDATES: the answers that pass a body of code still refuse one that can
// reach tmp/spec-design/, beside the same unplaced brace and the same number
// of groups. Method: put each spelling of the directory next to the code the
// test above passes, and probe it as the main thread and as a subagent.
// PREVENTS: a write under tmp/spec-design/ hidden behind a brace the hook
// cannot place, which named the directory for itself until 2026-12-18.
func TestOwnerRecordRefusesAPathBesideAnUnplacedBrace(t *testing.T) {
	root := t.TempDir()
	for _, line := range []hereBodyCase{
		{"a doubled slash", pythonBody(unplacedBrace + "open('tmp//spec-design/away.md', 'w')\n")},
		{"a redirection into a doubled slash",
			pythonBody(unplacedBrace + "os.system('echo x >tmp//spec-design/away.md')\n")},
		{"a brace group", pythonBody(unplacedBrace + "os.system('rm -rf tmp/spec-{design,x}')\n")},
		{"a brace group the unplaced brace's own line opens",
			pythonBody("os.system('rm -rf t{mp/spec-design,`x} {}')\n")},
		{"a brace group over both names",
			pythonBody(unplacedBrace + "os.system('rm -rf {x,tmp}/{y,spec-desig?}/away.md')\n")},
		{"a parent of a segment with a space",
			pythonBody(unplacedBrace + "shutil.rmtree('./tmp/x y/../spec-design/')\n")},
		{"a parent chosen by a group",
			pythonBody(unplacedBrace + "os.system('rm -rf tmp/{a,b}/../{x/../,}spec-desig?')\n")},
		{"a character range that writes the slash",
			pythonBody(unplacedBrace + "os.system('rm -rf tmp{...0}spec-desig?')\n")},
		{"a character range inside the name",
			pythonBody(unplacedBrace + "os.system('rm -rf ./tmp/spec-desig{m..o}/x')\n")},
		{"a group with no comma inside the name",
			pythonBody(unplacedBrace + "os.system('rm -rf ./tmp/spec-desig{n}')\n")},
		{"one-character brackets",
			pythonBody(unplacedBrace + "glob.glob('./[t][m][p]/[s][p][e][c][-][d][e][s][i][g][n]/x')\n")},
		{"a character class", pythonBody(unplacedBrace + "os.system('rm -rf ./tmp/spec-desig[[:alpha:]]/x')\n")},
		{"two bare stars", pythonBody(unplacedBrace + "glob.glob('./*/*/judged')\n")},
		{"a quoted part of each name",
			pythonBody(unplacedBrace + "os.system('rm -rf \"tmp\"/spec-\"des\"ign')\n")},
		{"a globbing flag", pythonBody(unplacedBrace + "os.system('rm -rf (#a1)tmx/spec-design')\n")},
		{"an expansion the outer shell makes",
			"python3 - <<EOF\ns = s.replace('f() {', '$X a/b \\` {}')\nEOF"},
		{"a globbing flag split by quotes, past the bound",
			pythonBody(unlistedBraces + "os.system('rm -rf (#\"\"a1)tmx/spec-design')\n")},
		{"a dot step between the names, past the bound",
			pythonBody(unlistedBraces + "os.system('rm -rf ./t?p/./spec-desig?/x')\n")},
		{"two steps down and up between the names, past the bound",
			pythonBody(unlistedBraces + "os.system('rm -rf ./t?p/a/b/../../spec-desig?/x')\n")},
		{"more steps down and up than the levels held, past the bound",
			pythonBody(unlistedBraces + "os.system('rm -rf ./t?p/" + strings.Repeat("a/", 12) +
				strings.Repeat("../", 12) + "spec-desig?/x')\n")},
		{"an unreadable last name that begins as the directory does",
			pythonBody("os.system('rm -rf ./t?p/spec-desig[n; ls')\n")},
		{"a quoted unreadable last name that begins as the directory does",
			pythonBody("os.system('rm -rf ./t?p/\"spec-desig[n\"')\n")},
		{"an unreadable last name whose first byte zsh may repeat no times",
			pythonBody("os.system('rm -rf ./t?p/x#spec-desig[n')\n")},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		requireOwnerRecordRefusal(t, "main thread, "+line.name, main)
		requireOwnerRecordRefusal(t, "subagent, "+line.name, subagent)
	}

	for _, line := range []struct{ name, cwd, command string }{
		{"a name with no parent, read from tmp/", "tmp",
			pythonBody(unplacedBrace + "os.system('rm -rf spec-desig[n]')\n")},
		{"a climb from below tmp/", "tmp/session/a",
			pythonBody(unplacedBrace + "os.system('rm -rf ../../spec-{design,x}')\n")},
		{"a second command inside an unreadable word, read from tmp/", "tmp",
			"bash -c \"rm x[$X; rm -rf spec-desig?\""},
		{"a name that spells nothing, read from inside the directory", "tmp/spec-design",
			pythonBody(unplacedBrace + "open('away.md', 'w')\n")},
	} {
		ctx, ok := newContext(Payload{
			SessionID: "sess-a", ToolName: toolBash, Cwd: root + "/" + line.cwd,
			ToolInput: map[string]any{"command": line.command},
		}, root)
		if !ok {
			t.Fatal("newContext refused the fixture root")
		}
		requireOwnerRecordRefusal(t, line.name, bashOwnerRecord(ctx))
	}
}

// shellBody answers the line that hands body to shell in a quoted
// here-document, below a comment that holds beside, a line of code that names
// nothing and that the hook refuses a body for.
func shellBody(shell, beside, body string) string {
	return shell + " <<'EOF'\n# " + beside + body + "\nEOF"
}

// VALIDATES: the nine lines an independent review of 2026-12-18 wrote against
// an earlier form of the body correction are refused: two plain lines whose
// bare stars reach tmp/spec-design/, and seven bodies that reach it beside an
// unplaced brace or more groups than the hook lists. Method: probe each line
// as the reviewer wrote it, as the main thread and as a subagent.
// PREVENTS: a reading that follows the path to the directory and loses it at a
// quoted parent, a zsh alternation, `$'...'`, an option letter or a cd, and a
// look at the disk taken before the line changes it.
func TestOwnerRecordRefusesTheReviewedLines(t *testing.T) {
	root := t.TempDir()
	for _, line := range []hereBodyCase{
		{"1, a recursive star above the checkout", "ls " + filepath.Dir(root) + "/**/*/away.md | xargs rm -rf"},
		{"2, bare stars behind a link the line makes", "ln -s ../tmp plan/l; ls plan/*/*/away.md | xargs rm -rf"},
		{"3, a climb from a directory named by a quote",
			"mkdir -p \"tmp/'\"; " + pythonBody(unplacedBrace+"open(\"tmp/'/../spec-design/away.md\", \"w\")\n")},
		{"4, a zsh alternation", shellBody("zsh", unplacedBrace, "rm -rf tmp/(spec-design|x)")},
		{"5, ANSI-C quoting", shellBody("bash", unplacedBrace, "rm -rf tmp/$'spec-design'")},
		{"6, a name glued to an option letter", shellBody("bash", unplacedBrace, "tar -xf a.tar -Ctmp//spec-design")},
		{"7, a cd inside the body", shellBody("bash", unplacedBrace, "cd tmp && rm -rf spec-design")},
		{"8, a quoted parent, past the bound",
			"mkdir -p \"tmp/a b\"; " + shellBody("bash", unlistedBraces, "rm -rf ./t?p/\"a b\"/\"..\"/spec-desig?/x")},
		{"9, a globbing flag a brace range writes, past the bound",
			shellBody("zsh", unlistedBraces, "setopt extendedglob; rm -rf (#{a..a}1)tmx/spec-design")},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		requireOwnerRecordRefusal(t, "main thread, "+line.name, main)
		requireOwnerRecordRefusal(t, "subagent, "+line.name, subagent)
	}
}

// VALIDATES: other spellings of the same classes as the reviewed lines are
// refused, one row per way recordsNameMayStand reads the name: a plain line's
// bare stars, then a body beside an unplaced brace that spells `spec-design`
// through a group, a pattern, quoting, a substitution or a letter's other case.
// Method: probe each line as the main thread and as a subagent.
// PREVENTS: a write under tmp/spec-design/ by a spelling next to a refused one.
func TestOwnerRecordRefusesSiblingsOfTheReviewedLines(t *testing.T) {
	root := t.TempDir()
	plain := []hereBodyCase{
		{"a recursive star", "ls **/*/away.md | xargs rm -rf"},
		{"a recursive star below a typed directory", "ls .claude/**/*/away.md | xargs rm -rf"},
		{"bare stars below a typed directory", "ls plan/*/*/judged | xargs rm -rf"},
		{"bare stars after a directory moved there", "mv tmp plan/l; ls plan/*/*/away.md | xargs rm -rf"},
		{"bare stars handed to rm", "rm -rf plan/*/*/judged"},
	}
	for _, line := range plain {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		requireOwnerRecordRefusal(t, "main thread, "+line.name, main)
		requireOwnerRecordRefusal(t, "subagent, "+line.name, subagent)
	}

	for _, line := range []struct{ name, shell, body string }{
		{"an alternation of the parent", "zsh", "rm -rf (tmp|x)/spec-design"},
		{"an alternation inside the name", "zsh", "rm -rf tmp/sp(ec|x)-design"},
		{"an alternation that holds the name's start second", "zsh", "rm -rf tmp/(x|spec)-design"},
		{"an extended glob of alternatives", "bash", "shopt -s extglob\nrm -rf tmp/@(spec-design|x)"},
		{"an extended glob that negates", "bash", "shopt -s extglob\nrm -rf tmp/!(x)"},
		{"an extended glob inside the name", "bash", "shopt -s extglob\nrm -rf tmp/sp+([a-z])-design"},
		{"a brace group inside the name", "bash", "rm -rf tmp/s{x,p}ec-design"},
		{"a nested brace group inside the name", "bash", "rm -rf tmp/{{x,sp},y}ec-design"},
		{"zsh's character class in braces", "zsh -o braceccl", "rm -rf tmp/spec-desig{mno}"},
		{"a bracket whose first member is a bracket", "bash", "rm -rf tmp/spec-desig[]a[n]"},
		{"a bracket whose quoted member is a bracket", "bash", "rm -rf tmp/spec-desi[a\"]\"[g]n"},
		{"zsh's negation", "zsh", "setopt extendedglob; rm -rf tmp/^x"},
		{"zsh's repetition of a bracket", "zsh", "setopt extendedglob; rm -rf tmp/s[a-z-]#n"},
		{"zsh's repetition of a letter", "zsh", "setopt extendedglob; rm -rf tmp/spx#ec-design"},
		{"an approximate match of another name", "zsh", "setopt extendedglob; rm -rf tmp/(#a1)spec-desigx"},
		{"an approximate match a brace group writes", "zsh", "setopt extendedglob; rm -rf tmp/(#{a,b}1)spec-desigx"},
		{"locale quoting", "bash", "rm -rf tmp/$\"spec-design\""},
		{"a parameter inside the name", "bash", "rm -rf tmp/sp${X}ec-design"},
		{"a parameter that ends at the name's star", "bash", "D=tmp/; rm -rf $D*"},
		{"an empty substitution inside the name", "bash", "rm -rf tmp/sp`:`ec-design"},
		{"an empty substitution after a group inside the name", "bash", "rm -rf tmp/{sp,x}`:`ec-design"},
		{"empty quotes inside the name", "bash", "rm -rf tmp/sp''ec-design"},
		{"a line continuation inside the name", "bash", "rm -rf tmp/sp\\\nec-design"},
		{"a line continuation before a star", "bash", "rm -rf tmp/\\\n*"},
		{"an octal escape", "bash", "printf 'rm -rf tmp/\\163pec-design' | sh"},
		{"a hexadecimal escape", "python3", "shutil.rmtree('tmp/\\x73pec-design')"},
		{"a name glued to an option letter after a cd", "bash", "cd tmp && tar -xf a.tar -Cspec-design"},
		{"a name an escape ends", "python3", "print('tmp//spec-design\\n')"},
		{"a star after a cd", "bash", "cd tmp && rm -rf *"},
		{"a letter and a star after a cd", "bash", "cd tmp && rm -rf s*"},
		{"a question mark after a cd", "bash", "cd tmp && rm -rf spec?design"},
		{"a bracket after a pushd", "bash", "pushd tmp; rm -rf [s]pec-design"},
		{"a raw string that is a star", "python3", "os.chdir('tmp'); glob.glob(r'*')"},
		{"the name in capitals", "bash", "rm -rf TMP/SPEC-DESIGN"},
		// U+017F, the long s, folds to `s`, and so may a file system that
		// ignores case.
		{"a letter that folds to one of the name's", "bash", "rm -rf tmp/\u017fpec-design"},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", shellBody(line.shell, unplacedBrace, line.body))
		requireOwnerRecordRefusal(t, "main thread, "+line.name, main)
		requireOwnerRecordRefusal(t, "subagent, "+line.name, subagent)
	}
}

// everyGrouping answers each text brace expansion can make of text however its
// braces group: at a `{` the byte kept, dropped, dropped with what follows up
// to any later `,`, or replaced with what follows up to any `}` no `,` stands
// before by a `?`, the one character a range or zsh's `{abc}` writes; at a `,`
// the byte kept, or dropped with what follows up to any later `}`; at a `}`
// the byte kept or dropped. It is the oracle of nameReading's groups, written
// from that statement and not from the reading.
func everyGrouping(text string) []string {
	if text == "" {
		return []string{""}
	}
	type step struct{ written, rest string }
	rests := []step{{text[:1], text[1:]}}
	through := func(within string, closing byte, written string) {
		for index := 1; index < len(within); index++ {
			if within[index] == closing {
				rests = append(rests, step{written, text[index+1:]})
			}
		}
	}
	switch text[0] {
	case '{':
		rests = append(rests, step{"", text[1:]})
		through(text, ',', "")
		commaless, _, _ := strings.Cut(text, ",")
		through(commaless, '}', "?")
	case ',':
		through(text, '}', "")
	case '}':
		rests = append(rests, step{"", text[1:]})
	}
	readings := []string{}
	for _, each := range rests {
		for _, reading := range everyGrouping(each.rest) {
			readings = append(readings, each.written+reading)
		}
	}
	return readings
}

// VALIDATES: recordsNameMayStand answers true for every text one of whose
// brace groupings names the records directory, and false for texts in which
// nothing may stand for its last name. Method: list every grouping
// (everyGrouping), judge each as a word's reading is judged
// (ownerRecordTextNamed), and hold the answer to the list and to the stated
// verdict.
// PREVENTS: an answer that clears a grouping some shell makes, and one that
// clears nothing, which would pass the first half alone.
func TestRecordsNameMayStandWhereverAGroupingNamesTheDirectory(t *testing.T) {
	outside := []string{"/w/root"}
	for _, row := range []struct {
		name   string
		text   string
		starts []string
		// grouped says a grouping names the directory, and stands what
		// recordsNameMayStand answers.
		grouped bool
		stands  bool
	}{
		{"groups on each side of a slash", "{a,b}/{c,d}{", outside, false, false},
		{"brackets around a group", "x[{a,b}]/y[{c", outside, false, false},
		{"letters of the name in groups that do not touch", "{s,p}/{ec,-}/{design,x}{", outside, false, false},
		{"the two names with a segment between them", "{tmp,x}/y/{spec-design{", outside, false, true},
		{"the last name alone", "{a,b}/{spec-design,x}{", outside, false, true},
		{"the path with an alternative for its end", "tmp/spec-{design,x}{", outside, true, true},
		{"the path across a group's comma", "t{mp/{x,spec-design},{", outside, true, true},
		{"the name across two groups", "tmp/{sp,x}{y,ec}-design{", outside, true, true},
		{"globs chosen by alternatives", "{x,t?p}/{y,spec-desig?}{", outside, true, true},
		{"an unclosed group before the path", "x{/../tmp/spec-{design,o}", outside, true, true},
		{"a segment taken back by a parent", "tmp/{a,b}/../spec-design{", outside, true, true},
		{"a group read as one character", "tm{x}/spec-desig{y}{", outside, true, true},
		{"the value of an option", "-d={x,tmp}/spec-desig[n]{", outside, true, true},
		{"a climb to tmp from below it", "{a,..}/spec-{design,x}{", []string{"/w/tmp/sub"}, true, true},
		{"no slash, read from tmp", "spec-{design,x}{", []string{"/w/tmp"}, true, true},
	} {
		grouped := false
		for _, reading := range everyGrouping(row.text) {
			if ownerRecordTextNamed(reading, true, row.starts) {
				grouped = true
			}
		}
		if grouped != row.grouped {
			t.Errorf("%s: a grouping names the directory: %v, want %v", row.name, grouped, row.grouped)
		}
		stands := recordsNameMayStand(row.text)
		if stands != row.stands {
			t.Errorf("%s: the name may stand in the text: %v, want %v", row.name, stands, row.stands)
		}
		if grouped {
			if !stands {
				t.Errorf("%s: a grouping names the directory and the text is cleared", row.name)
			}
		}
	}
}
