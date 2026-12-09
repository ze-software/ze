// Design: docs/contributing/spec-workflow.md -- what bashOwnerRecord reads as naming tmp/spec-design/
// Related: ownerrecord.go -- ownerRecordReading and ownerRecordBodyNamed, the walk that reads a here-document body as data
// Related: bash.go -- bashGovernedWrite, the shell-write guard of plan/ and ai/rules/
package hookruntime

import (
	"path"
	"strings"
	"testing"
	"time"

	"mvdan.cc/sh/v3/syntax"
)

// hereBodyCase is one Bash line of the here-document table.
type hereBodyCase struct {
	name    string
	command string
}

// hereBodyProbe runs one named Bash check over a line, as the main thread and
// as a subagent after its identity line, and answers both verdicts.
func hereBodyProbe(t *testing.T, root, check, command string) (main, subagent *verdict) {
	t.Helper()
	code, message, found := Probe(check, Payload{
		SessionID: "sess-a", ToolName: toolBash, ToolInput: map[string]any{"command": command},
	}, root)
	if !found {
		t.Fatalf("check %s is not registered", check)
	}
	main = &verdict{code, message}
	code, message, found = Probe(check, Payload{
		SessionID: "parent-17", AgentID: "agent-1", ToolName: toolBash,
		ToolInput: map[string]any{"command": identityLineOfAgent + command},
	}, root)
	if !found {
		t.Fatalf("check %s is not registered", check)
	}
	subagent = &verdict{code, message}
	return main, subagent
}

// TestHereDocumentBodyIsData is the false-refusal row of the two Bash guards
// that read a line's words for a path they protect.
// VALIDATES: HEAD's reading is the base and every other reading only adds to
// it. Every row, passing or refused, is also judged by a copy of HEAD's
// reading (headOwnerRecordNamed), and a row HEAD names that the current
// reading admits fails unless HEAD's reading also admits it once a `{` that
// closes in neither the quote-blind nor the quote-aware reading of a word,
// with no expansion of the word after it, is read as the literal bash keeps
// (the one correction, U1), or it is a passing row the one exemption covers:
// the body of `cat` with its output redirected to a file, or of `tee` with a
// file argument, on a line whose every command is a reader or a bare cat, tee
// or mkdir, with no assignment in front and no expansion in its command word
// (ownerRecordExemptBodies, ownerRecordDataLine, E1). A line holding zsh's
// forced overwrite (`>!`, `>>!`, `>&!`, `&>!`) that names a guarded path is
// refused by both guards (zshForcedOverwrite, G1), a target typed with no
// blank after the `!` read with the `!` dropped (F5). Such a body is read token by token as data: as
// written, with its backslashes and quotes removed and from each quoting it
// may start in, as a literal path, brace-expanded with quoted braces both
// literal and expanded (P1, round-5 R1), and as a glob only where a matched
// segment holds anything but `*` (F1, round-5 R3), its bracket expressions
// read as bash and as path.Match read them (P2); a brace group split by a
// quoted blank or newline is read joined (D1 to D3, F2), and each whole text
// is read as one path and glob (F3, round-5 R2). So a note with an
// unbalanced brace, more brace groups than the hook expands, a block of code
// or `./internal/*/*/rs` passes beside mkdir. An interpreter's body is code
// and keeps HEAD's reading, so the python3 row HEAD refused for a glob beside
// an unbalanced brace is refused again (flipped); two refused for their brace
// count in a body with no `/` pass since 2026-12-09, and the fourth, refused for an unclosed brace
// alone, passes under U1, as does a python3 body that reads a transcript with
// `'NR>2{print'` in a string, refused on 2026-12-05, and a sed call whose
// double-quoted script holds an unclosed brace after its only parameter,
// refused on 2026-12-05. A path, a brace group or an unclosed group past
// such a brace still names the directory, and so does an unclosed brace an
// expansion follows, in an unquoted body or in any word, which U1 does not
// cover: the expansion may supply the `}` a later shell closes it with. A line the parser refuses is read token by token as a
// script a shell runs (P3), and a line built to be slow is refused within a
// time bound by the per-line work budget (round-5 R4).
// Every way a line still writes into
// tmp/spec-design/, plan/ or ai/rules/ stays refused: a path in the words
// outside the body, in a substitution or parameter of an unquoted body, in a
// body a shell runs (fed to it directly, by a pipe, a group, a subshell,
// eval, source, xargs or an le carrier, its command name built at run time
// included), in a body read into a variable a writer expands, and spelled in
// the body of an interpreter.
// PREVENTS: "BLOCKED: tmp/spec-design/ holds Thomas's approvals ... a shell
// line that names it and holds python3" for a python3 edit of a Go file under
// internal/component/bgp/plugins/rs/, and the same for a mkdir in tmp/ci-logs.
func TestHereDocumentBodyIsData(t *testing.T) {
	root := t.TempDir()

	// An interpreter's body is code and keeps HEAD's reading of a body as one
	// word, so each of these is refused again; Write or Edit, or a script
	// written by cat in one call and run in another, is the route.
	// The two rows HEAD refused for their brace count alone, with no `/` in
	// the body, pass since 2026-12-09 and are pinned as passing in
	// TestOwnerRecordPassesCodeNoReadingTurnsIntoThePath.
	flipped := []hereBodyCase{
		{"python3 globbing two bare wildcards beside an unbalanced brace",
			"python3 - <<'EOF'\nimport glob\nfor p in glob.glob('./internal/*/*/rs'):\n    print(p)\nd = {'a': [1,\nEOF"},
	}

	// Each passing row that HEAD's reading names is one the exemption admits,
	// a body cat writes to a file on a data line, or one U1 admits, an
	// unclosed brace no expansion of its word follows.
	passing := []hereBodyCase{
		{"mkdir beside a note whose glob reads as two path segments",
			"mkdir -p tmp/ci-logs && cat > tmp/ci-logs/summary.txt <<'EOF'\nrerun go test ./internal/*/*/rs\nEOF"},
		{"mkdir beside an unquoted body with a parameter and an unbalanced brace",
			"mkdir -p tmp/ci-logs && cat > tmp/ci-logs/n.md <<EOF\nhome is $HOME, set {{a, b}\nEOF"},
		{"a tab-stripped body read as data",
			"mkdir -p tmp/ci-logs && cat > tmp/ci-logs/t.md <<-'EOF'\n\tx = {{1, 2}\n\tEOF"},
		{"cat writing minified JSON past the brace bound",
			"mkdir -p tmp/ci-logs && cat > tmp/ci-logs/d.json <<'EOF'\n[" + strings.Repeat(`{"a":1,"b":2},`, 7) + "]\nEOF"},
		// A brace that closes lines later, across blanks the shell does not
		// quote, joins no token. HEAD's reading of this python3 body as one
		// word finds no path in it either.
		{"python3 with a dict over several lines and an apostrophe in a value",
			"python3 - <<'EOF'\nimport json\nd = {\n    'a': \"it's\",\n    'b': [1, 2],\n}\nprint(json.dumps(d))\nEOF"},
		// A `{` that never closes in a quoted body is a literal, as bash keeps
		// it (braceGroupOpening), so it no longer names the directory; the
		// groups after it are still expanded (the stray-brace rows of
		// ownerRefused). The first row is the line refused on 2026-12-05, its
		// home directory replaced; HEAD refused the second for its brace alone.
		{"python3 reading a transcript, with an unclosed brace in a string",
			"cd " + root + " && python3 -I - <<'EOF'\nimport json\n" +
				"p='/home/agent/.claude/projects/-home-agent-ze-main/e1d366df-5b4f-44a1-a028-bb7e3e76440f.jsonl'\n" +
				"lines=open(p).read().splitlines()\nfor i,l in enumerate(lines):\n    if 'NR>2{print' in l:\n" +
				"        try: d=json.loads(l)\n        except: continue\n        c=d.get('message',{}).get('content')\n" +
				"        if isinstance(c,list):\n            for b in c:\n" +
				"                if b.get('type')=='tool_use': print('CMD:',b['input'].get('command','')[:600])\n" +
				"        # next tool result\n        for l2 in lines[i+1:i+4]:\n            if 'tool_result' in l2:\n" +
				"                d2=json.loads(l2)\n                for b in d2['message']['content']:\n" +
				"                    if b.get('type')=='tool_result':\n" +
				"                        cc=b.get('content'); print('RES:',(cc if isinstance(cc,str) else json.dumps(cc))[:900])\n" +
				"                break\n        break\nEOF"},
		{"python3 editing Go through a quoted body with an unbalanced brace",
			"python3 - <<'EOF'\nimport pathlib\np = pathlib.Path('internal/component/bgp/plugins/rs/peer.go')\n" +
				"p.write_text(p.read_text().replace('func f() {', 'func f() {\\n\\tm := map[string]int{\"a\": 1, \"b\": 2}'))\nEOF"},
		// A `{` that never closes in a word with an expansion is a literal
		// when no expansion follows it: `${ln}` stands before both braces of
		// the sed script. The first row is the line refused on 2026-12-05, its
		// home directory replaced; HEAD refused both for the brace alone.
		{"sed inserting a Go block after a line found by grep",
			"cd /home/agent/ze/main && s=tmp/session/2026-12-04-220043/scratch; f=internal/exabgp/migration/migrate.go; " +
				"cp $f $s/migrate.go.bak; ln=$(grep -n 'for _, name := range over.ContainerNames() {' $f | cut -d: -f1); " +
				`sed -i '' "${ln}s/^\(\t*\)for _, name := range over.ContainerNames() {\$/&\n\1\tif name == \"flow\" || name == \"l2vpn\" {\n\1\t\tcontinue\n\1\t}/" $f; ` +
				"git diff --stat $f; ./le job run label bgp-parse quiet command ./le --name session test bgp parse --draft " +
				"--pattern cli-exabgp-migrate-repeated-blocks 2>&1 | tail -1; cp $s/migrate.go.bak $f; cmp $f $s/migrate.go.bak && echo restored"},
		{"sed inserting a block after a parameter, beside cp",
			`cp a b; sed -i '' "${n}s/x {\$/&\n\tif y {\n\t}/" f`},
		{"mkdir beside a Go function body cat writes",
			"mkdir -p tmp/ci-logs && cat > tmp/ci-logs/f.go <<'EOF'\npackage x\n\nfunc f(a, b int) int {\n" +
				"\tif a > b {\n\t\treturn a\n\t}\n\tswitch r := rune(a); r {\n\tcase '{':\n\t\treturn 1\n\t}\n\treturn b\n}\nEOF"},
	}
	for _, line := range passing {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		if main.code != 0 {
			t.Errorf("bashOwnerRecord, main thread, %s: refused %q", line.name, main.message)
		}
		if subagent.code != 0 {
			t.Errorf("bashOwnerRecord, subagent, %s: refused %q", line.name, subagent.message)
		}
		requireHeadNamingKept(t, root, line.name, line.command, true)
	}

	ownerRefused := []hereBodyCase{
		{"a path in a substitution of an unquoted body",
			"cat <<EOF\n$(rm -rf tmp/spec-desig[n])\nEOF"},
		{"a path in a parameter default of an unquoted body",
			"mkdir x <<EOF\n${x:-tmp//spec-design}\nEOF"},
		{"a path in the words outside a quoted body",
			"cat > tmp/spec-desig[n]/away.md <<'EOF'\n{\nEOF"},
		{"a path in the command words beside a body",
			"mkdir -p tmp//spec-design/x && cat > tmp/ci-logs/n.md <<'EOF'\n{{a, b}\nEOF"},
		{"a path spelled in the body of an interpreter",
			"python3 - <<'EOF'\nopen('tmp/spec-design/away.md', 'w').write('x')\nEOF"},
		// A `{` that never closes is a literal in a quoted body, and every
		// group after it is still expanded, so a path past it still names the
		// directory; in a body with a substitution it still names it alone.
		{"a path spelled past a stray brace in the body of an interpreter",
			"python3 - <<'EOF'\nprint('NR>2{print')\nopen('tmp/spec-design/away.md', 'w').write('x')\nEOF"},
		{"a brace group past a stray brace in the body of an interpreter",
			"python3 - <<'EOF'\nprint('{')\nimport shutil\nshutil.rmtree('tmp/spec-{design,x}')\nEOF"},
		{"an unclosed group before the path past a stray brace in the body of an interpreter",
			"python3 - <<'EOF'\nprint('{')\nimport os\nos.system('rm -rf x{/../tmp/spec-{design,o}')\nEOF"},
		// The expansion may supply the `}` and the rest of a path; with no `/`
		// anywhere in the word no reading is a path (ownerRecordSlashless), so
		// the body holds one, as a body that can form a path does.
		{"a stray brace in an interpreter's unquoted body with a substitution",
			"python3 - <<EOF\nprint('{')\nx = '$(echo)/y'\nEOF"},
		// A plain command has no token reading on a parsed line, so only the
		// word route sees the group after the unclosed brace (zsh 5.9 prints
		// `p{qr p{qs` for `echo p{q{r,s}`, as bash does).
		{"an unclosed group before the path in a plain command", "rm -rf x{/../tmp/spec-{design,o}"},
		// A `{` the quote-blind reading leaves open is no literal when a
		// quoted inner `{` lets bash close it: `bash -c` runs
		// `rm -rf tmp/spec-design tmp/spec-{`.
		{"U1 a quoted inner brace a later shell reads", "bash -c 'rm -rf tmp/spec-{design,\"{\"}'{,}"},
		{"U1 python3 shelling out with a quoted inner brace",
			"python3 - <<'EOF'\nimport os\nos.system(\"rm -rf tmp/spec-{design,'{'}\")\nEOF"},
		{"U1 a quoted inner brace in a plain command", "rm -rf tmp/spec-{design,'{'}"},
		{"U1 an escaped inner brace in a plain command", "rm -rf tmp/spec-{design,\\{}"},
		// A `{` that closes in neither reading is no literal when an expansion
		// follows it in the word: `bash -c` with X set to `}` runs
		// `rm -rf tmp/spec-design tmp/spec-x`.
		{"U1 an unclosed brace a parameter after it may close", "bash -c \"rm -rf tmp/spec-{design,x$X\""},
		{"U1 an unclosed brace a substitution after it may close", "bash -c \"rm -rf tmp/spec-{design,x$(printf '}')\""},
		// A parameter before the `{` may open a quote for the later shell:
		// with Q set to `'`, `bash -c` reads `''rm -rf tmp/spec-{design,'{'}`
		// and runs `rm -rf tmp/spec-design tmp/spec-{`.
		{"U1 an unclosed brace a quote a parameter before it opens may close",
			"Q=\"'\"; bash -c \"$Q'rm -rf tmp/spec-{design,'{'}\""},
		// A comma-less group holding an expansion must preserve substitutionMark
		// rather than erasing it when replaced by `*`.
		{"U1 a comma-less group holding a quote parameter before an unclosed brace",
			"Q=\"'\"; bash -c \"{a$Q} ' ; rm -rf tmp/spec-{design,'{'}\""},
		// Prefix and in-span shell constructs that desynchronize basic quoting
		// with zero outer expansions (leading `#` comment, ANSI-C `$'\''`,
		// command/process substitutions, nested shell escapes, zsh subscripts).
		{"U1 a leading comment with an unmatched quote before a brace group",
			"bash -c '# \"\nrm -rf tmp/spec-{design,\"{\"}'{,}"},
		{"U1 an ANSI-C single quote inside a brace group",
			"bash -c \"rm -rf tmp/spec-{design,\\$'\\\\\\\\''\\\"{\\\"}\"{,}"},
		{"U1 an ANSI-C escaped single quote inside a brace group",
			"bash -c \"rm -rf tmp/spec-{design,\\$'\\\\''\\\"{\\\"}\"{,}"},
		{"U1 a comment inside a command substitution inside a brace group",
			"bash -c 'rm -rf tmp/spec-{design,$(# \"\n)\"{\"}'{,}"},
		{"U1 a comment inside a process substitution inside a brace group",
			"bash -c 'rm -rf tmp/spec-{design,<(# \"\n)\"{\"}'{,}"},
		{"U1 a nested bash -c with escaped quotes inside a brace group",
			"bash -c 'bash -c \"rm -rf tmp/spec-{design,\\\"{\\\"}\"'{,}"},
		{"U1 a zsh arithmetic character constant inside a brace group",
			"zsh -c 'rm -rf tmp/spec-{design,$[#\"]\"{\"}'{,}"},
		{"U1 a zsh subscript character constant inside a brace group",
			"zsh -c 'rm -rf tmp/spec-{design,$a[#\"]\"{\"}'{,}"},
		{"U1 a line-continuation split ANSI-C quote inside a brace group",
			"bash -c \"rm -rf tmp/spec-{design,\\$\\\\\n'\\\\''\\\"{\\\"}\"{,}"},
		{"a brace expansion in the script a shell reads from a quoted body",
			"bash <<'EOF'\nrm -rf tmp/spec-{design,old}\nEOF"},
		{"a doubled slash in the script a shell reads from a quoted body",
			"bash <<'EOF'\nrm -rf tmp//spec-design\nEOF"},
		{"a path token beside a parameter in the script a shell reads from an unquoted body",
			"sh -s <<EOF\nrm -rf $HOME/x tmp/./spec-design\nEOF"},
		{"a script read by a shell whose name the line builds at run time",
			"\"$SHELL\" <<'EOF'\nrm -rf tmp/spec-{design,old}\nEOF"},
		{"a script inside a script",
			"bash <<'OUTER'\nbash <<'INNER'\nrm -rf tmp/spec-{design,old}\nINNER\nOUTER"},
		// The body reaches a shell through another command than its own.
		{"a body piped into a shell", "cat <<'EOF' | bash\nrm -rf tmp/spec-{design,old}\nEOF"},
		{"a body fed to a shell in a group", "{ bash; } <<'EOF'\nrm -rf tmp/spec-{design,old}\nEOF"},
		{"a body fed to a shell in a subshell", "(sh) <<'EOF'\nrm -rf tmp/spec-{design,old}\nEOF"},
		{"a body handed to eval", "eval \"$(cat)\" <<'EOF'\nrm -rf tmp/spec-{design,old}\nEOF"},
		{"a body sourced from stdin", "source /dev/stdin <<'EOF'\nrm -rf tmp/spec-{design,old}\nEOF"},
		{"a body xargs hands a shell", "xargs -I% sh -c 'rm -rf %' <<'EOF'\ntmp/spec-{design,old}\nEOF"},
		{"a body an le carrier hands a shell",
			"./le job run label x command bash <<'EOF'\nrm -f tmp/spec-{design,old}/away.md\nEOF"},
		{"a body read into a variable a writer expands",
			"read -r d <<'EOF'\ntmp//spec-design\nEOF\nrm -rf \"$d\""},
		// A body a shell runs keeps the reading every body had before.
		{"B1 an escaped dash", "bash <<'EOF'\nrm -rf tmp/spec\\-design\nEOF"},
		{"B1 an escaped letter", "bash <<'EOF'\nrm -rf t\\mp/spec-design\nEOF"},
		{"B1 an escaped slash", "bash <<'EOF'\nrm -rf tmp\\/spec-design\nEOF"},
		{"B2 a brace group past the bound",
			"bash <<'EOF'\nrm -rf tmp/spec-{design," + strings.Repeat("a,", 64) + "b}\nEOF"},
		{"B3 a quoted space inside a brace group", "bash <<'EOF'\nrm -rf tmp/spec-{design,\"a b\"}\nEOF"},
		{"B3 an escaped space inside a brace group", "bash <<'EOF'\nrm -rf tmp/spec-{design,a\\ b}\nEOF"},
		{"B4 a parameter inside the name", "bash <<EOF\nrm -rf tmp/spec-des${e}ign\nEOF"},
		{"B5 a question mark", "bash <<'EOF'\nrm -rf ./tmp/spec-desig?/judged\nEOF"},
		{"B5 a star for the parent", "bash <<'EOF'\nrm -rf ./*/spec-design/x\nEOF"},
		{"B5 a bracket expression", "bash <<'EOF'\nrm -rf ./tmp/spec-desig[n]/x\nEOF"},
		{"B5 a glob behind an absolute path", "bash <<'EOF'\nrm -rf /abs/checkout/tmp/spec-*/x\nEOF"},
		{"I1 an unclosed group before the path", "bash <<'EOF'\nrm -rf x{/../tmp/spec-{design,o}\nEOF"},
		{"a sequence", "bash <<'EOF'\nrm -rf ./tmp/spec-desig{m..o}/away.md\nEOF"},
		{"a glob in a script a later shell runs",
			"cat > tmp/session/s.sh <<'EOF'\nrm -rf ./tmp/spec-desig?/x\nEOF\nbash tmp/session/s.sh"},
		{"a glob in a body fed to a function named cat",
			"cat() { bash; }; cat <<'EOF'\nrm -rf ./tmp/spec-desig?/x\nEOF"},
		{"a glob in a body piped into a shell", "cat <<'EOF' | bash\nrm -rf ./tmp/spec-desig?/x\nEOF"},
		// R1: an interpreter's body is read token by token, its escapes
		// removed and its globs read where a protected segment is typed.
		{"R1 python3 shelling out with a glob",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run('rm -rf ./tmp/spec-desig?/x', shell=True)\nEOF"},
		{"R1 perl system with an escaped dash", "perl <<'EOF'\nsystem(\"rm -rf tmp/spec\\-design\");\nEOF"},
		{"R1 ruby backquote with an escaped dash", "ruby <<'EOF'\n%x(rm -rf tmp/spec\\-design)\nEOF"},
		{"R1 python3 running its stdin as a shell line",
			"python3 -c 'import os,sys; os.system(sys.stdin.read())' <<'EOF'\nrm -rf ./tmp/spec-desig?/x\nEOF"},
		{"R1 node running its stdin as a shell line",
			"node -e 'require(\"child_process\").execSync(require(\"fs\").readFileSync(0,\"utf8\"))' <<'EOF'\nrm -rf tmp/spec\\-design\nEOF"},
		// R2: a text consumer's body on a line that runs anything else is
		// read as a shell reads it.
		{"R2 find -exec sh runs what cat wrote",
			"cat > tmp/session/s.sh <<'EOF'\nrm -rf x{/../tmp/spec-{design,o}\nEOF\nfind . -maxdepth 0 -exec sh tmp/session/s.sh \\;"},
		{"R2 awk system runs what cat wrote",
			"cat > tmp/session/s.sh <<'EOF'\nrm -rf x{/../tmp/spec-{design,o}\nEOF\nawk 'BEGIN { system(\"sh tmp/session/s.sh\") }'"},
		{"R2 a program found on PATH runs what cat wrote",
			"cat > tmp/session/s.sh <<'EOF'\nrm -rf x{/../tmp/spec-{design,o}\nEOF\nmytool tmp/session/s.sh"},
		{"an interpreter's output piped into a shell",
			"python3 <<EOF | sh\nprint('rm -rf x{/../tmp/spec-{design,o}')\nEOF"},
		// D1 to D3: an interpreter's token whose braces the hook cannot expand.
		{"D1 python3 shelling out with a brace group past the bound",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run([\"bash\",\"-c\",\"rm -rf tmp/spec-{design," +
				strings.Repeat("a,", 64) + "b}\"])\nEOF"},
		{"D1 python3 shelling out with the path inside an alternative past the bound",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run([\"bash\",\"-c\",\"rm -rf t{mp/spec-design," +
				strings.Repeat("a,", 64) + "b}\"])\nEOF"},
		{"D2 python3 shelling out with a quoted space inside a brace group",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run([\"bash\",\"-c\",'rm -rf tmp/spec-{design,\"a b\"}'])\nEOF"},
		{"D2 python3 shelling out with an escaped space inside a brace group",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run([\"bash\",\"-c\",'rm -rf tmp/spec-{design,a\\ b}'])\nEOF"},
		{"D3 python3 shelling out with an unclosed group before the path",
			"mkdir -p 'x{' && python3 - <<'EOF'\nimport subprocess\nsubprocess.run([\"bash\",\"-c\",\"rm -rf x{/../tmp/spec-{design,o}\"])\nEOF"},
		// F1: a glob whose two matched segments both carry a wildcard still
		// types a letter of each.
		{"F1 python3 shelling out with a star parent and a question mark",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run('rm -rf ./*/spec-desig?/x', shell=True)\nEOF"},
		{"F1 python3 shelling out with a question mark in both segments",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run('rm -rf ./t?p/spec-desig?/x', shell=True)\nEOF"},
		{"F1 python3 shelling out with a star after a letter in both segments",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run('rm -rf ./t*/s*/', shell=True)\nEOF"},
		// F2: a brace group whose quoted alternative spans a newline.
		{"F2 python3 shelling out with a quoted newline inside a brace group",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run([\"bash\", \"-c\", \"\"\"rm -rf tmp/spec-{design,'x\ny'}\"\"\"])\nEOF"},
		// F3: `..` cancels a segment that holds a blank.
		{"F3 python3 removing through a parent of a segment with a space",
			"python3 - <<'EOF'\nimport os, shutil\nos.makedirs(\"tmp/x y\", exist_ok=True)\nshutil.rmtree(\"./tmp/x y/../spec-design/\")\nEOF"},
		// P1: a quoted or escaped brace is literal to bash's brace expansion.
		{"P1 an escaped closing brace in a plain command", "rm -rf tmp/spec-{\\},design}"},
		{"P1 a quoted closing brace in a plain command", "rm -rf tmp/spec-{'}',design}"},
		{"P1 an escaped closing brace in the script a shell reads", "bash <<'EOF'\nrm -rf tmp/spec-{\\},design}\nEOF"},
		{"P1 a quoted closing brace in the script a shell reads", "bash <<'EOF'\nrm -rf tmp/spec-{'}',design}\nEOF"},
		{"P1 python3 shelling out with an escaped closing brace",
			"python3 - <<'EOF'\nimport os\nos.system(r\"rm -rf tmp/spec-{\\},design}\")\nEOF"},
		{"P1 python3 shelling out with a quoted closing brace",
			"python3 - <<'EOF'\nimport os\nos.system(\"rm -rf tmp/spec-{'}',design}\")\nEOF"},
		// P2: bash's bracket syntax, which path.Match does not read.
		{"P2 a negated bracket in a plain command", "rm -rf tmp/spec-desig[!x]"},
		{"P2 a character class in a plain command", "rm -rf tmp/spec-desig[[:alpha:]]"},
		{"P2 a negated bracket in the script a shell reads", "bash <<'EOF'\nrm -rf tmp/spec-desig[!x]\nEOF"},
		{"P2 python3 shelling out with a character class",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run('rm -rf ./tmp/spec-desig[[:alpha:]]/x', shell=True)\nEOF"},
		{"P2 python3 shelling out with a closing bracket first in the set",
			"python3 - <<'EOF'\nimport subprocess\nsubprocess.run('rm -rf ./tmp/spec-desig[]n]/x', shell=True)\nEOF"},
		// P3: a line the parser cannot read, naming the directory by a glob.
		{"P3 a carriage return before a glob", "echo a\r; rm -rf tmp/spec-desig?"},
		{"P3 a carriage return before a quoted segment with a space",
			"echo a\r; rm -rf \"tmp/x y/../spec-design\""},
		// The script a shell reads, with its quotes removed.
		{"a quoted part of the name in the script a shell reads", "bash <<'EOF'\nrm -rf tmp/spec-\"des\"ign\nEOF"},
		// Round 5, R1: a quoted brace a later shell parses again.
		{"R1 a quoted brace group bash -c parses again", "bash -c \"rm -rf tmp/spec-{design,x}$X\""},
		{"R1 an escaped brace group eval parses again", "eval rm -rf tmp/spec-\\{design,x\\}$X"},
		{"R1 a quoted brace group in a here-string a shell reads", "bash <<< \"rm -rf tmp/spec-{design,x}$X\""},
		{"R1 a quoted brace group piped into a shell", "echo \"rm -rf tmp/spec-{design,x}$X\" | sh"},
		{"R1 a quoted brace group xargs hands bash -c", "echo \"rm -rf tmp/spec-{design,x}$X\" | xargs -0 bash -c"},
		// Round 5, R2 and R3: an interpreter's glob beside `..`, and a glob of
		// one-character bracket expressions.
		{"R2 python3 globbing through a parent of a segment with a space",
			"python3 - <<'EOF'\nimport glob, shutil\nfor p in glob.glob('./t?p/a b/../spec-design/judged'):\n    shutil.rmtree(p)\nEOF"},
		{"R3 python3 globbing one-character brackets",
			"python3 - <<'EOF'\nimport glob, shutil\nfor p in glob.glob('./[t][m][p]/[s][p][e][c][-][d][e][s][i][g][n]/judged'):\n    shutil.rmtree(p)\nEOF"},
		// E1: a command word typed `cat` that the shell builds runs what the
		// expansion holds, and an assignment in front makes it no plain cat,
		// so the line is no data line and the body keeps HEAD's reading.
		{"E1 a substitution builds the command word that runs what cat wrote",
			"cat > /tmp/scat <<'EOF'\nrm -rf ./*/*/judged\nEOF\n$(echo sh /tmp/s)cat"},
		{"E1 a parameter builds the command word that runs what cat wrote",
			"cat > /tmp/s <<'EOF'\nrm -rf ./*/*/judged\nEOF\nx='sh /tmp/s '; ${x}cat"},
		{"E1 an assignment in front of cat", "x=1 cat > tmp/ci-logs/n.md <<'EOF'\nrm -rf ./*/*/judged\nEOF"},
		// G1: the Bash tool runs zsh, where `>!` writes the file after the
		// `!`; the bash parse reads `!` as the target and the path as an
		// argument of echo.
		{"G1 zsh's forced overwrite into the directory", "echo x >! tmp/spec-design/away.md"},
		{"G1 zsh's forced append into the directory", "echo x >>! tmp/spec-design/away.md"},
		{"G1 zsh's forced overwrite of both outputs into the directory", "echo x >&! tmp/spec-design/away.md"},
		{"G1 zsh's forced overwrite of both outputs, ampersand first", "echo x &>! tmp/spec-design/away.md"},
		{"G1 a forced overwrite through a glob on a line that does not parse",
			"echo a\r; echo x >!tmp/spec-desig?/away.md"},
		// The `|` spellings the bash parser reads as writes: refused before
		// the fix and after it.
		{"G1 zsh's clobbering append into the directory", "echo x >>| tmp/spec-design/away.md"},
		{"G1 zsh's clobbering write of both outputs into the directory", "echo x &>| tmp/spec-design/away.md"},
		// F5: with no blank after the `!` the bash parse holds one target
		// word `!tmp//spec-design/away.md`, which the text pattern misses for
		// its doubled slash; the word is read with the `!` dropped.
		{"F5 zsh's forced overwrite with no blank, through a doubled slash", "echo x >!tmp//spec-design/away.md"},
		{"F5 zsh's forced append with no blank, through a doubled slash", "echo x >>!tmp//spec-design/away.md"},
		{"F5 zsh's forced overwrite with no blank, through a dot step", "echo x >!./tmp/./spec-design/away.md"},
	}
	ownerRefused = append(ownerRefused, flipped...)
	for _, line := range ownerRefused {
		requireHeadNamingKept(t, root, line.name, line.command, false)
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		t.Run("main thread, "+line.name, func(t *testing.T) {
			requireOwnerRecordRefusal(t, line.name, main)
		})
		t.Run("subagent, "+line.name, func(t *testing.T) {
			requireOwnerRecordRefusal(t, line.name, subagent)
		})
	}

	// E1: cat, tee and mkdir make a data line only as a bare command word.
	// Each of these falls back to HEAD's reading of its body.
	for _, command := range []string{
		"cat > /tmp/scat <<'EOF'\nnote\nEOF\n$(echo sh /tmp/s)cat",
		"x='sh /tmp/s '; ${x}cat",
		"x=1 cat > tmp/ci-logs/n.md <<'EOF'\nnote\nEOF",
		"\"$t\" > tmp/ci-logs/n.md <<'EOF'\nnote\nEOF",
	} {
		if ownerRecordDataLine(command, parseCommandLine(command), "") {
			t.Errorf("E1 %q: read as a data line, so its here-document body would leave HEAD's reading", command)
		}
	}
	if command := "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/n.md <<'EOF'\nnote\nEOF"; !ownerRecordDataLine(command, parseCommandLine(command), "") {
		t.Errorf("E1 %q: a bare mkdir and cat are no longer a data line", command)
	}

	// R3: a script cat writes names the directory by an escaped spelling.
	// The line alone passes, as every reader writing a note elsewhere does;
	// what this proves is the naming that judges the line once anything on
	// it could run the script.
	for _, command := range []string{
		"cat > tmp/session/s.sh <<'EOF'\nrm -rf tmp/spec\\-design\nEOF",
		"cat > tmp/session/s.sh <<'EOF'\nrm -rf 'tmp/spec-design'\nEOF",
		"cat > tmp/session/s.sh <<'EOF'\nrm -rf tmp/spec\\\n-design\nEOF",
		// The raw text spells the directory in neither: only the token read
		// with its quotes removed does.
		"cat > tmp/session/s.sh <<'EOF'\nrm -rf tmp/spec-\"des\"ign\nEOF",
		"cat > tmp/session/s.sh <<'EOF'\nrm -rf 'tmp/spec-'design\nEOF",
		// Round 5, R2 and R3, in a script cat writes.
		"cat > tmp/session/s.sh <<'EOF'\nrm -rf ./t?p/a\\ b/../spec-design/judged\nEOF",
		"cat > tmp/session/s.sh <<'EOF'\nrm -rf ./[t][m][p]/[s][p][e][c][-][d][e][s][i][g][n]/judged\nEOF",
	} {
		if !ownerRecordNamed(command, parseCommandLine(command), []string{root}, true, true) {
			t.Errorf("R3 %q: the data reading does not name the directory", command)
		}
		requireHeadNamingKept(t, root, "R3 naming", command, false)
	}

	// Round 5, R4: a line built to be slow (64 starts from six cds, a token of
	// 255 brace groups and a long tail) is refused well inside the hook's
	// 30 s limit, never passed by it.
	slow := "cd a && cd b && cd c && cd d && cd e && cd f && cat > tmp/session/r4.txt <<'EOF'\n" +
		strings.Repeat("{a,b}", 255) + "/" + strings.Repeat("x", 40000) + "\nEOF"
	began := time.Now()
	main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", slow)
	if elapsed := time.Since(began); elapsed > 10*time.Second {
		t.Errorf("R4: judging the slow line twice took %s, want well under the hook's 30 s", elapsed)
	}
	requireOwnerRecordRefusal(t, "R4 main thread", main)
	requireOwnerRecordRefusal(t, "R4 subagent", subagent)
	requireHeadNamingKept(t, root, "R4", slow, false)

	// The governed trees: every write into plan/ or ai/rules/ through a
	// here-document line stays refused.
	governedRefused := []hereBodyCase{
		{"a reader whose target is in plan/", "cat > plan/release/x.md <<'EOF'\nnote\nEOF"},
		{"a reader whose target is in ai/rules/", "cat >> ai/rules/x.md <<'EOF'\nnote\nEOF"},
		{"a substitution of an unquoted body that writes plan/",
			"cat > tmp/session/n.md <<EOF\n$(echo x > plan/release/x.md)\nEOF"},
		{"an interpreter whose body writes ai/rules/",
			"python3 - <<'EOF'\nopen('ai/rules/x.md', 'w').write('x')\nEOF"},
		{"a shell whose body writes plan/", "bash <<'EOF'\necho x > plan/release/x.md\nEOF"},
		// G1: zsh's forced overwrite, which the bash parse reads as a write to
		// a file named `!`, and the clobber and duplicate spellings bash reads.
		{"G1 zsh's forced overwrite into plan/", "echo x >! plan/release/x.md"},
		{"G1 zsh's forced append into ai/rules/", "echo x >>! ai/rules/x.md"},
		{"G1 zsh's forced overwrite of both outputs into plan/", "echo x >&! plan/release/x.md"},
		{"G1 zsh's forced overwrite of both outputs, ampersand first", "echo x &>! plan/release/x.md"},
		{"G1 zsh's forced overwrite whose target the shell builds", "echo x >! \"$d\"/x.md"},
		{"G1 zsh's forced append on a line that does not parse", "echo x >>&! plan/release/x.md"},
		{"a clobbering redirect into plan/", "echo x >| plan/release/x.md"},
		{"a clobbering append into ai/rules/", "echo x >>| ai/rules/x.md"},
		{"a duplicate onto a file in plan/", "echo x >& plan/release/x.md"},
	}
	for _, line := range governedRefused {
		main, subagent := hereBodyProbe(t, root, "bashGovernedWrite", line.command)
		if main.code != 2 {
			t.Errorf("bashGovernedWrite, main thread, %s: got code %d, want 2", line.name, main.code)
		}
		if subagent.code != 2 {
			t.Errorf("bashGovernedWrite, subagent, %s: got code %d, want 2", line.name, subagent.code)
		}
	}
}

// requireHeadNamingKept fails when HEAD's reading (headOwnerRecordNamed, the
// oracle) names the records directory on a line the current reading does not.
// Two differences are allowed, never together. The exemption, only where
// exemptAllowed: on a line that holds a body ownerRecordExemptBodies exempts,
// HEAD's reading with those bodies left out must name nothing, so the
// exemption is the whole difference; such a line is judged by this alone.
// U1, the one correction, on a line with no exempt body: HEAD's reading with
// a `{` that closes in neither the quote-blind nor the quote-aware reading of
// a word, with no expansion of the word after it, read as the literal bash
// keeps names nothing either.
func requireHeadNamingKept(t *testing.T, root, name, command string, exemptAllowed bool) {
	t.Helper()
	parse := parseCommandLine(command)
	starts, placed := ownerRecordStarts(root, parse)
	if !headOwnerRecordNamed(command, parse, starts, placed, nil, false) {
		return
	}
	dataLine := ownerRecordDataLine(command, parse, "")
	if ownerRecordNamed(command, parse, starts, placed, dataLine) {
		return
	}
	// A row that holds an exempt body is judged by the exemption alone, as
	// before U1: HEAD's own reading with those bodies left out must name
	// nothing, so U1 never stands in for the exemption.
	if exemptAllowed && parse.parsed() {
		if exempt := ownerRecordExemptBodies(parse.file, dataLine); len(exempt) != 0 {
			if headOwnerRecordNamed(command, parse, starts, placed, exempt, false) {
				t.Errorf("%s: HEAD's reading names tmp/spec-design/ outside the exempt bodies", name)
			}
			return
		}
	}
	// A row with no exempt body may differ from HEAD by U1 alone.
	if !headOwnerRecordNamed(command, parse, starts, placed, nil, true) {
		return
	}
	if !exemptAllowed {
		t.Errorf("%s: HEAD's reading names tmp/spec-design/ and the current reading does not", name)
		return
	}
	if !parse.parsed() {
		t.Errorf("%s: admitted on a line with no tree, which no exemption covers", name)
		return
	}
	t.Errorf("%s: admitted with no exempt body on the line", name)
}

// headOwnerRecordNamed is ownerRecordNamed as HEAD has it (commit b3a9fec80f),
// copied as the oracle the current reading may only add to. skip leaves out
// the here-document bodies it holds, still walking their words of expansion;
// nil skips nothing. corrected reads a `{` that closes in neither reading,
// with no expansion of its word after it, as a literal (U1); nil and false
// are HEAD exactly.
func headOwnerRecordNamed(command string, parse commandParse, starts []string, placed bool, skip map[*syntax.Word]bool, corrected bool) bool {
	if ownerRecordWord.MatchString(command) {
		return true
	}
	if !parse.parsed() {
		return false
	}
	if !placed {
		return true
	}
	named := false
	syntax.Walk(parse.file, func(node syntax.Node) bool {
		if named {
			return false
		}
		if word, isWord := node.(*syntax.Word); isWord {
			if skip[word] {
				return true
			}
			named = headOwnerRecordWordNamed(word, starts, corrected)
		}
		return !named
	})
	return named
}

// headOwnerRecordWordNamed is HEAD's ownerRecordWordNamed, with U1 when
// corrected.
func headOwnerRecordWordNamed(word *syntax.Word, starts []string, corrected bool) bool {
	value, err := readWord(word)
	if err != nil {
		return false
	}
	texts := []string{value.text}
	if value.expands {
		text := value.text
		if corrected {
			text = headWordMarked(word)
		}
		alternatives, placed := headBraceAlternatives(text, corrected)
		if !placed {
			return true
		}
		texts = alternatives
	}
	for _, text := range texts {
		if headOwnerRecordTextNamed(strings.ReplaceAll(text, "\x00", ""), value.expands, starts) {
			return true
		}
	}
	return false
}

// headOwnerRecordTextNamed is HEAD's ownerRecordTextNamed.
func headOwnerRecordTextNamed(text string, pattern bool, starts []string) bool {
	if headOwnerRecordValueNamed(text, pattern, starts) {
		return true
	}
	if !strings.HasPrefix(text, "-") {
		return false
	}
	_, optionValue, isOption := strings.Cut(text, "=")
	if !isOption {
		return false
	}
	return headOwnerRecordValueNamed(optionValue, pattern, starts)
}

// headWordMarked is U1's text of a word, written apart from readWordMarking:
// readWord's text of each literal part, each part inside double quotes read
// alone, and a NUL where each part bash expands stands. It is read only for
// a word readWord already read, so a part it reads alone reads too.
func headWordMarked(word *syntax.Word) string {
	var text strings.Builder
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit, *syntax.SglQuoted:
			text.WriteString(headPartText(part))
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if _, isLiteral := inner.(*syntax.Lit); !isLiteral {
					text.WriteByte(0)
					continue
				}
				text.WriteString(headPartText(&syntax.DblQuoted{Parts: []syntax.WordPart{inner}}))
			}
		default:
			text.WriteByte(0)
		}
	}
	return text.String()
}

// headPartText is readWord's text of one part read as a word of its own.
func headPartText(part syntax.WordPart) string {
	value, err := readWord(&syntax.Word{Parts: []syntax.WordPart{part}})
	if err != nil {
		return "\x00"
	}
	return value.text
}

// headBraceOpening answers the first `{` of text, -1 for none, and false when
// U1 cannot place it. With unclosedLiteral (U1) it skips a `{` that closes
// neither as HEAD reads it (headBraceGroup, quotes ignored) nor with bash's
// quoting read (headQuotedBraceCloses), when no NUL (headWordMarked) follows
// it and, if a `}` follows, no later shell reading from `{` unquoted may close
// it (headBraceMayCloseUnquoted); a `{` only the quoting reading closes, one
// an expansion follows, or one a later shell may close, answers false, as
// HEAD's unclosed brace did.
func headBraceOpening(text string, unclosedLiteral bool) (int, bool) {
	lastClose := strings.LastIndexByte(text, '}')
	for index := range len(text) {
		if text[index] != '{' {
			continue
		}
		if !unclosedLiteral {
			return index, true
		}
		if closing, _ := headBraceGroup(text, index); closing >= 0 {
			return index, true
		}
		if headQuotedBraceCloses(text, index) {
			return -1, false
		}
		if strings.IndexByte(text[index:], 0) >= 0 {
			return -1, false
		}
		if index >= lastClose {
			continue
		}
		if headBraceMayCloseUnquoted(text[index : lastClose+1]) {
			return -1, false
		}
	}
	return -1, true
}

// headBraceMayCloseUnquoted reports whether a later shell may close the `{` at
// span[0], reading from outside quotes, or whether span[1:] holds shell syntax
// that headQuotedBraceCloses does not model or escapes a nested shell removes.
// It is U1's reparse reading, written apart from braceMayCloseUnquoted.
func headBraceMayCloseUnquoted(span string) bool {
	if headQuotedBraceCloses(span, 0) {
		return true
	}
	rest := span[1:]
	if headSpanHasDesync(rest) {
		return true
	}
	joined := headWithoutLineContinuations(rest)
	if joined == rest {
		return false
	}
	return headSpanHasDesync(joined)
}

// headSpanHasDesync checks for shell tokens that desynchronize basic quoting
// inside an unclosed brace span.
func headSpanHasDesync(text string) bool {
	for _, token := range []string{
		"$'", `$"`, "$(", "${", "$[", "`", "<(", ">(", "=(",
		`\"`, `\'`, `\{`, `\}`, `\\`,
	} {
		if strings.Contains(text, token) {
			return true
		}
	}
	for index := range len(text) {
		if text[index] != '$' {
			continue
		}
		cursor := index + 1
		for cursor < len(text) && strings.IndexByte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@#?*-", text[cursor]) >= 0 {
			cursor++
		}
		if cursor >= len(text) {
			continue
		}
		if text[cursor] == '[' {
			return true
		}
	}
	return false
}

// headWithoutLineContinuations strips unescaped backslash-newlines for the
// oracle, written apart from withoutLineContinuations.
func headWithoutLineContinuations(text string) string {
	if !strings.Contains(text, "\\\n") {
		return text
	}
	var out strings.Builder
	slashes := 0
	for index := range len(text) {
		ch := text[index]
		if ch == '\n' {
			if slashes%2 == 1 {
				prev := out.String()
				out.Reset()
				out.WriteString(prev[:len(prev)-1])
				slashes = 0
				continue
			}
		}
		if ch == '\\' {
			slashes++
		} else {
			slashes = 0
		}
		out.WriteByte(ch)
	}
	return out.String()
}

// headQuotedBraceCloses reports whether the `{` at open is one bash reads
// unquoted, reading text's quotes and backslashes from its start, and a later
// unquoted `}` closes it. It is U1's quoting reading, written apart from
// braceCloses.
func headQuotedBraceCloses(text string, open int) bool {
	depth := 0
	var quote byte
	escaped := false
	for index := range len(text) {
		character := text[index]
		unquoted := false
		switch {
		case escaped:
			escaped = false
		case quote == '\'':
			if character == '\'' {
				quote = 0
			}
		case character == '\\':
			escaped = true
		case quote == '"':
			if character == '"' {
				quote = 0
			}
		case character == '\'' || character == '"':
			quote = character
		default:
			unquoted = true
		}
		if index == open && !unquoted {
			return false
		}
		if index < open || !unquoted {
			continue
		}
		if character == '{' {
			depth++
		}
		if character == '}' {
			depth--
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// headBraceAlternatives is HEAD's braceAlternatives, bound 64, with U1 when
// unclosedLiteral.
func headBraceAlternatives(text string, unclosedLiteral bool) ([]string, bool) {
	done := []string{}
	pending := []string{text}
	for len(pending) > 0 {
		if len(done)+len(pending) > 64 {
			return nil, false
		}
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		open, opened := headBraceOpening(current, unclosedLiteral)
		if !opened {
			return nil, false
		}
		if open < 0 {
			done = append(done, current)
			continue
		}
		closing, commas := headBraceGroup(current, open)
		if closing < 0 {
			return nil, false
		}
		prefix, suffix := current[:open], current[closing+1:]
		if len(commas) == 0 {
			replacement := "*"
			if strings.Contains(current[open:closing+1], "\x00") {
				replacement = "*\x00"
			}
			pending = append(pending, prefix+replacement+suffix)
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

// headBraceGroup is HEAD's braceGroup.
func headBraceGroup(text string, open int) (int, []int) {
	depth := 0
	var commas []int
	for index := open; index < len(text); index++ {
		switch text[index] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return index, commas
			}
		case ',':
			if depth == 1 {
				commas = append(commas, index)
			}
		}
	}
	return -1, nil
}

// headOwnerRecordValueNamed is HEAD's ownerRecordValueNamed.
func headOwnerRecordValueNamed(text string, pattern bool, starts []string) bool {
	if ownerRecordWord.MatchString(text) {
		return true
	}
	directory := strings.Split(ownerRecordsDir, "/")
	for _, start := range starts {
		resolved := text
		if !path.IsAbs(resolved) {
			resolved = start + "/" + resolved
		}
		segments := strings.Split(path.Clean(resolved), "/")
		for at := 0; at+len(directory) <= len(segments); at++ {
			if headSegmentsMatch(segments[at:at+len(directory)], directory, pattern) {
				return true
			}
		}
	}
	return false
}

// headSegmentsMatch is HEAD's segmentsMatch.
func headSegmentsMatch(segments, names []string, pattern bool) bool {
	for index, segment := range segments {
		if !pattern {
			if segment != names[index] {
				return false
			}
			continue
		}
		matched, err := path.Match(segment, names[index])
		if err != nil {
			continue
		}
		if !matched {
			return false
		}
	}
	return true
}
