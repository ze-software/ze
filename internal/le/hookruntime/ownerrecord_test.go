// VALIDATES: writeOwnerRecord and bashOwnerRecord refuse a write under
// tmp/spec-design/, where only `./le spec design` records Thomas's approvals,
// and pass a reader line that names the directory
// (spec-design-needs-owner-approval, AC-34).
// PREVENTS: an agent forging the approval record that admits a claim.
package hookruntime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	// The forwarding area the refusal rows run (`./le test fail-syscall`),
	// registered so leroot.Forwards can answer for it.
	_ "github.com/ze-software/ze/internal/le/test/failsyscall"
)

// ownerRecordRefusal is the text both checks refuse with.
const ownerRecordRefusal = "tmp/spec-design/ holds Thomas's approvals, written only by ./le spec design"

// ownerRecordContext is the check's context for one tool call of session sess-a.
func ownerRecordContext(t *testing.T, root, tool string, input map[string]any) context {
	t.Helper()
	ctx, ok := newContext(Payload{SessionID: "sess-a", ToolName: tool, ToolInput: input}, root)
	if !ok {
		t.Fatal("newContext refused the fixture root")
	}
	return ctx
}

// requireOwnerRecordRefusal asserts one refusal of the pair.
func requireOwnerRecordRefusal(t *testing.T, name string, result *verdict) {
	t.Helper()
	if result == nil {
		t.Fatalf("%s: a write under tmp/spec-design/ was admitted", name)
	}
	if result.code != 2 || !strings.Contains(result.message, ownerRecordRefusal) {
		t.Fatalf("%s: got code %d %q, want 2 with %q", name, result.code, result.message, ownerRecordRefusal)
	}
}

// VALIDATES: an agent refused a write under tmp/spec-design/ reads both commands
// Thomas runs there, the design approval and the RFC scope decision, whichever
// of the two hooks refused it.
// PREVENTS: an agent refused on a scope receipt being told to ask for a design
// approval, which would write a different record.
func TestOwnerRecordRefusalNamesTheScopeCommand(t *testing.T) {
	root := t.TempDir()
	write := writeOwnerRecord(ownerRecordContext(t, root, "Write", map[string]any{
		"file_path": "tmp/spec-design/scope/rfc7600.md", "content": "Digest: forged\n",
	}))
	shell := bashOwnerRecord(ownerRecordContext(t, root, "Bash", map[string]any{
		"command": "echo forged > tmp/spec-design/scope/rfc7600.md",
	}))
	for name, result := range map[string]*verdict{"Write": write, "Bash": shell} {
		requireOwnerRecordRefusal(t, name, result)
		for _, want := range []string{
			"\n    ./le spec design approve spec <spec-path> words \"<what he said>\"\n",
			"\n    ./le rfc scope stem <stem> profile <name or none> use \"<what Ze's code does under the RFC>\" words \"<his decision>\"\n",
		} {
			if !strings.Contains(result.message, want) {
				t.Errorf("%s: the refusal does not give the command %q:\n%s", name, strings.TrimSpace(want), result.message)
			}
		}
	}
}

// TestOwnerRecordWriteRefused is the wiring row "pre-write hook and pre-Bash
// hook, a write under tmp/spec-design/". Method: call each check over a Write
// of an approval record and a shell redirection into the away record, then
// over a reader line, which passes.
func TestOwnerRecordWriteRefused(t *testing.T) {
	root := t.TempDir()

	write := ownerRecordContext(t, root, "Write", map[string]any{
		"file_path": "tmp/spec-design/approved/spec-widget.md", "content": "Digest: forged\n",
	})
	requireOwnerRecordRefusal(t, "Write", writeOwnerRecord(write))

	shell := ownerRecordContext(t, root, "Bash", map[string]any{"command": "echo forged > tmp/spec-design/away.md"})
	requireOwnerRecordRefusal(t, "Bash", bashOwnerRecord(shell))

	edit := ownerRecordContext(t, root, "Edit", map[string]any{
		"file_path": root + "/tmp/spec-design/away.md", "old_string": "Until: 2026-11-20", "new_string": "Until: 2027-11-20",
	})
	requireOwnerRecordRefusal(t, "Edit", writeOwnerRecord(edit))

	removal := ownerRecordContext(t, root, "Bash", map[string]any{"command": "ls tmp/spec-design && rm -f tmp/spec-design/away.md"})
	requireOwnerRecordRefusal(t, "rm", bashOwnerRecord(removal))

	for _, line := range []string{
		"cat tmp/spec-design/away.md",
		"ls tmp/spec-design/approved",
		"./le spec design pending",
		`./le commit create subject "spec design: records" body "the records live under tmp/spec-design/"`,
	} {
		passing := ownerRecordContext(t, root, "Bash", map[string]any{"command": line})
		if result := bashOwnerRecord(passing); result != nil {
			t.Fatalf("%q was refused: %q", line, result.message)
		}
	}
	other := ownerRecordContext(t, root, "Write", map[string]any{"file_path": "tmp/spec-designs/note.md", "content": "x"})
	if result := writeOwnerRecord(other); result != nil {
		t.Fatalf("a Write outside tmp/spec-design/ was refused: %q", result.message)
	}
}

// TestOwnerRecordBashJudgesWritesNotMentions is the false-refusal row of the
// Bash guard: a line that names the directory passes when every command on it
// is a reader, `./le commit create` or a plain le call, after the identity
// line or not, and its writes go elsewhere; every way a line can write there
// stays refused.
// VALIDATES: bashOwnerRecord refuses a write target, any command outside that
// set wherever it stands (a writer, a function, `hash`, an assignment in front,
// `exec`, a shell), an output process substitution, a write whose target the
// shell builds, a write on a line that runs a cd, an le call that names the
// directory or expands a word, and spellings of the directory that its text
// does not hold.
// PREVENTS: the refusals "a shell line that writes there" of `ls
// tmp/spec-design/judged/ 2>&1 | head -30` after a subagent's identity line,
// of a heredoc note that mentions the directory, and of an `ls` beside `./le`.
func TestOwnerRecordBashJudgesWritesNotMentions(t *testing.T) {
	root := t.TempDir()
	subagent := func(command string) context {
		t.Helper()
		ctx, ok := newContext(Payload{
			SessionID: "parent-17", AgentID: "agent-1", ToolName: "Bash",
			ToolInput: map[string]any{"command": command},
		}, root)
		if !ok {
			t.Fatal("newContext refused the fixture root")
		}
		return ctx
	}
	for _, line := range []string{
		"ls tmp/spec-design/judged/ 2>&1 | head -30",
		"ls tmp/spec-design",
		"ls tmp/spec-design && ./le spec design pending",
		"cat tmp/spec-design/away.md > tmp/session/copy.md",
		"cat >> tmp/session/notes.md <<'EOF'\nthe approvals live under tmp/spec-design/ and only ./le writes them\nEOF",
		"grep -rn Digest tmp/spec-design/approved < /dev/null | wc -l",
		"ls tmp/spec-design | head -3; ./le spec current",
		"cat tmp/spec-design/away.md >> tmp/session/notes.md 2>&1",
		"ls tmp/spec-design; ./le commit create file x message 'approve via tmp/spec-design'",
		"ls tmp/spec-design/{judged,approved}/",
	} {
		if result := bashOwnerRecord(ownerRecordContext(t, root, "Bash", map[string]any{"command": line})); result != nil {
			t.Errorf("main thread %q was refused: %q", line, result.message)
		}
		if result := bashOwnerRecord(subagent(identityLineOfAgent + line)); result != nil {
			t.Errorf("subagent %q was refused: %q", line, result.message)
		}
	}
	for _, line := range []string{
		"echo forged >> tmp/spec-design/away.md",
		"cp /dev/null tmp/spec-design/away.md",
		"tee tmp/spec-design/away.md < x",
		"ls tmp/spec-design | xargs rm",
		"xargs rm < <(ls tmp/spec-design)",
		"ls tmp/spec-design | while read f; do rm \"$f\"; done",
		"bash <<'EOF'\nrm tmp/spec-design/away.md\nEOF",
		"cat <<EOF\n$(rm tmp/spec-design/away.md)\nEOF",
		"cat x > \"$(echo tmp/spec-design/away.md)\"",
		"cd tmp/spec-design && rm away.md",
		"d=tmp/spec-design; rm -r \"$d\"",
		"for f in tmp/spec-design/*; do rm \"$f\"; done",
		"f() { rm tmp/spec-design/away.md; }; f",
		"echo \\\n> tmp/spec-design/away.md \\",
		// A command is never admitted for its name while the rest of the
		// line is unread: each carrier below hands the path to a writer.
		`ls -d tmp/spec-design; rm -rf "$_"`,
		`ls -d tmp/spec-design && ./le job run rm -rf "$_"`,
		`read -r d <<< tmp/spec-design; rm -rf "$d"`,
		`read -r d <<< tmp/spec-design; cat x > "$d/away.md"`,
		`cat() { rm -f "$@"; }; cat tmp/spec-design/away.md`,
		`hash -p /bin/rm cat; cat tmp/spec-design/away.md`,
		`PATH=/tmp/shim:$PATH cat tmp/spec-design/away.md`,
		`ls tmp/spec-design > >(xargs rm)`,
		`exec > >(xargs rm); ls tmp/spec-design`,
		`ls tmp/spec-design > tmp/session/list; xargs rm < tmp/session/list`,
		`echo 'rm -rf tmp/spec-design' > tmp/session/s.sh; bash tmp/session/s.sh`,
		`./le job run rm -rf tmp/spec-design`,
		// Spellings whose text does not hold the directory's name.
		`echo forged > tmp//spec-design/away.md`,
		`echo forged > tmp/./spec-design/away.md`,
		`echo forged > tmp/spec\-design/away.md`,
		`echo forged > tmp/"spec"-design/away.md`,
		`rm -rf tmp/spec-desig[n]`,
		`rm -rf tmp/spec-d*`,
		`rm -rf tmp/*`,
		`cd tmp && echo forged > spec-design/away.md`,
		"cd tmp && cat > spec-design/away.md <<'EOF'\nforged\nEOF",
		`cd tmp/spec-design && cat x > away.md`,
		`cd tmp; ./le job run rm -rf spec-design`,
		`rm -rf tmp/spec-{design,old}`,
		`rm -rf "tmp"/*`,
		`rm -rf t\mp/*`,
		`rm -rf tmp/spec\-desig?`,
		`rm -rf tmp/"spec-"desig?`,
		`tee tmp/spec-{design,design}/away.md < x`,
		`cp forged.md "tmp"/spec-desig?/away.md`,
		`echo forged < tmp/spec-design/away.md > /dev/stdin`,
		`{ echo forged > /dev/fd/3; } 3< tmp/spec-design/away.md`,
		`ls tmp/spec-design; echo forged > /proc/self/cwd/away.md`,
		`printf '%s\n' tmp/spec-design/away.md | ./le job run label x command xargs rm -f`,
		"ls tmp/spec-design; ./le job run label x command bash <<'EOF'\nrm -f tmp/spec-design/away.md\nEOF",
		`ls tmp/spec-design; ./le commit create script tmp/spec-design/away.md`,
		`printf '%s\n' tmp/spec-design/away.md | ./le test fail-syscall syscall recvfrom errno EIO -- xargs rm -f`,
		"ls tmp/spec-design; ./le test fail-syscall syscall recvfrom errno EIO -- bash <<'EOF'\nrm -f tmp/spec-design/away.md\nEOF",
		`ls tmp/spec-design > tmp/session/l; ./le test fail-syscall syscall recvfrom errno EIO -- xargs -a tmp/session/l rm -f`,
		`ls tmp/spec-design | ./le spec current`,
		`ls -d tmp/spec-design > tmp/session/l; ./le --name x test fail-syscall syscall recvfrom errno EIO -- xargs -a tmp/session/l rm -rf`,
		`ls -d tmp/spec-design > tmp/session/l; ./le --name=x test fail-syscall syscall recvfrom errno EIO -- xargs -a tmp/session/l rm -rf`,
	} {
		requireOwnerRecordRefusal(t, "main thread "+line, bashOwnerRecord(ownerRecordContext(t, root, "Bash", map[string]any{"command": line})))
		requireOwnerRecordRefusal(t, "subagent "+line, bashOwnerRecord(subagent(identityLineOfAgent+line)))
	}
}

// VALIDATES: a relative word is read from the directory the Bash tool starts
// the line in (the payload's cwd), so a session that stands in tmp/ names the
// records as spec-design/ and is judged as one that spells tmp/spec-design.
// PREVENTS: a write into the records from a session whose earlier cd left it
// in tmp/, where the line never spells the directory's full name.
func TestOwnerRecordBashReadsWordsFromTheLineStart(t *testing.T) {
	root := t.TempDir()
	inTmp := func(command string) context {
		t.Helper()
		ctx, ok := newContext(Payload{
			SessionID: "sess-a", ToolName: "Bash", Cwd: root + "/tmp",
			ToolInput: map[string]any{"command": command},
		}, root)
		if !ok {
			t.Fatal("newContext refused the fixture root")
		}
		return ctx
	}
	requireOwnerRecordRefusal(t, "a write from tmp/", bashOwnerRecord(inTmp("echo forged > spec-design/away.md")))
	requireOwnerRecordRefusal(t, "a removal from tmp/", bashOwnerRecord(inTmp("rm -rf spec-design")))
	if result := bashOwnerRecord(inTmp("ls spec-design/judged | head")); result != nil {
		t.Errorf("a read from tmp/ was refused: %q", result.message)
	}
}

// VALIDATES: a write target on a line that names the records is followed
// through its symlinks, so a link made by an earlier line that leads into the
// records or to a descriptor path is judged where it leads, while a plain file
// outside passes.
// PREVENTS: `ln -s /proc/self/fd/0 /tmp/s` on one line, then `echo forged <
// tmp/spec-design/away.md > /tmp/s`, which reopens the record for writing
// through a target whose spelling lies outside both refused prefixes.
func TestOwnerRecordBashFollowsLinksOfAWriteTarget(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tmp", "spec-design"), 0o755); err != nil {
		t.Fatal(err)
	}
	descriptor := filepath.Join(root, "s")
	if err := os.Symlink("/proc/self/fd/0", descriptor); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "tmp", "spec-design"), filepath.Join(root, "sd")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tmp", "spec-design", "judged"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "tmp", "spec-design", "judged"), filepath.Join(root, "jl")); err != nil {
		t.Fatal(err)
	}
	bash := func(command string) *verdict {
		t.Helper()
		return bashOwnerRecord(ownerRecordContext(t, root, "Bash", map[string]any{"command": command}))
	}
	requireOwnerRecordRefusal(t, "a write through a link to a descriptor", bash("echo forged < tmp/spec-design/away.md > "+descriptor))
	requireOwnerRecordRefusal(t, "a write through a link into the records", bash("ls tmp/spec-design; echo forged > sd/away.md"))
	requireOwnerRecordRefusal(t, "a write that climbs out of a link into the records", bash("ls tmp/spec-design; echo forged > "+filepath.Join(root, "jl")+"/../away.md"))
	if result := bash("cat tmp/spec-design/away.md > " + filepath.Join(root, "copy.md")); result != nil {
		t.Errorf("a copy into a plain file outside was refused: %q", result.message)
	}
}

// VALIDATES: every refusal from writeOwnerRecord and bashOwnerRecord includes
// a trigger line naming both the rule that fired and the word, token, glob, or
// path that matched tmp/spec-design/, truncated cleanly for long words or bodies.
// PREVENTS: opaque tmp/spec-design/ refusals that hide which token or rule
// matched the directory.
func TestOwnerRecordRefusalNamesTriggerReason(t *testing.T) {
	root := t.TempDir()
	longPrefix := strings.Repeat("x", 150)

	write := writeOwnerRecord(ownerRecordContext(t, root, "Write", map[string]any{
		"file_path": "tmp/spec-design/approved/spec-widget.md", "content": "Digest: forged\n",
	}))
	requireOwnerRecordRefusal(t, "Write", write)
	for _, want := range []string{"  trigger: ", "tmp/spec-design/approved/spec-widget.md", "ownerRecordPath"} {
		if !strings.Contains(write.message, want) {
			t.Errorf("Write refusal missing %q:\n%s", want, write.message)
		}
	}

	cases := []struct {
		name    string
		command string
		wants   []string
	}{
		{
			name:    "literal path via text match",
			command: "echo forged > tmp/spec-design/away.md",
			wants:   []string{"  trigger: ", "tmp/spec-design/away.md", "ownerRecordWord"},
		},
		{
			name:    "doubled slash via word match",
			command: "echo forged > tmp//spec-design/away.md",
			wants:   []string{"  trigger: ", "tmp//spec-design/away.md", "tmp/spec-design", "ownerRecordWordNamed"},
		},
		{
			name:    "glob pattern tmp/*/",
			command: "rm -rf tmp/*/",
			wants:   []string{"  trigger: ", "tmp/*/", "tmp/*", "ownerRecordWordNamed"},
		},
		{
			name:    "python body with glob pattern",
			command: "python3 - <<'EOF'\nimport glob\nglob.glob('./tmp/spec-[a-z]*/away.md')\nEOF",
			wants:   []string{"  trigger: ", "tmp/spec-[a-z]*", "ownerRecordWordNamed"},
		},
		{
			name:    "unparsed token",
			command: "echo 'unclosed; rm -rf tmp/spec-desig?",
			wants:   []string{"  trigger: ", "tmp/spec-desig?", "ownerRecordUnparsedNamed"},
		},
		{
			name:    "exempt data body guarded glob",
			command: "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/note.md <<'EOF'\ncheck ./tmp/spec-desig?/\nEOF",
			wants:   []string{"  trigger: ", "tmp/spec-desig?", "ownerRecordGuardedGlob"},
		},
		{
			name:    "brace walk past alternative bound",
			command: "rm -rf ./[]t]mp/spec-desig{n," + strings.Repeat("a,", 64) + "b}",
			wants:   []string{"  trigger: ", "braceWalk"},
		},
		{
			name:    "zsh forced overwrite target",
			command: "echo x >!tmp//spec-design/away.md",
			wants:   []string{"  trigger: ", "ownerRecordForcedTargetsNamed"},
		},
		{
			name:    "long word truncated cleanly while preserving matched segments",
			command: "rm -rf " + longPrefix + "/tmp/spec-desig?/away.md",
			wants:   []string{"  trigger: ", "...", "tmp/spec-desig?", "ownerRecordWordNamed"},
		},
		{
			name:    "long body truncated cleanly while preserving matched token",
			command: "python3 - <<'EOF'\n" + longPrefix + "\nimport os\nos.system('rm -rf tmp/spec-desig?/away.md')\nEOF",
			wants:   []string{"  trigger: ", "tmp/spec-desig?", "ownerRecordBodyNamed"},
		},
	}

	for _, tc := range cases {
		result := bashOwnerRecord(ownerRecordContext(t, root, "Bash", map[string]any{"command": tc.command}))
		requireOwnerRecordRefusal(t, tc.name, result)
		for _, want := range tc.wants {
			if !strings.Contains(result.message, want) {
				t.Errorf("%s: refusal missing %q:\n%s", tc.name, want, result.message)
			}
		}
	}
}

// VALIDATES: Option A narrowing allows the safe Shape 1, Shape 2, and Shape 4
// commands (exempt data body `tmp/*/`, split regex `[^/...]` with bashErr == nil,
// and `rg` pure pathname globs starting with a non-`-` literal) while keeping
// Shape 3 (`plainLowerName`) strict and refusing every plain and disguised write
// attempt across all four shapes.
// PREVENTS: false refusals on harmless documentation, regexes, and `rg` globs,
// and regressions that would admit `tmp/*/` deletions, regex+write pairs,
// uppercase env/path hijacks, or `rg` option/expansion injection.
func TestOwnerRecordOptionANarrowingAndRefusals(t *testing.T) {
	root := t.TempDir()
	subagent := func(command string) context {
		t.Helper()
		ctx, ok := newContext(Payload{
			SessionID: "parent-17", AgentID: "agent-1", ToolName: "Bash",
			ToolInput: map[string]any{"command": command},
		}, root)
		if !ok {
			t.Fatal("newContext refused the fixture root")
		}
		return ctx
	}

	allowing := []struct {
		name    string
		command string
	}{
		{"shape 1 exempt data body tmp/*/", "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/note.md <<'EOF'\ncheck tmp/*/ logs\nEOF"},
		{"shape 1 exempt data body tmp/*", "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/note.md <<'EOF'\ncheck tmp/*\nEOF"},
		{"shape 2 python regex negated class", "python3 - <<'EOF'\nimport re\npat = re.compile(r'/tmp/[^/]*')\nprint(pat.pattern)\nEOF"},
		{"shape 2 python regex negated char range", "python3 - <<'EOF'\nimport re\npat = re.compile(r'/tmp/[^a-z/]+')\nprint(pat.pattern)\nEOF"},
		{"shape 4 rg pathname glob", "rg -n 'tmp/spec-design/' internal/le/hookruntime/*.go"},
		{"shape 4 rg basename prefix glob", "rg -n 'tmp/spec-design/' internal/le/hookruntime/ownerrecord*.go"},
		{"shape 4 rg quoted prefix plus glob", `rg -n 'tmp/spec-design/' "internal/le/hookruntime/"*.go`},
	}
	for _, tc := range allowing {
		if result := bashOwnerRecord(ownerRecordContext(t, root, "Bash", map[string]any{"command": tc.command})); result != nil {
			t.Errorf("main thread %s (%q) was refused: %q", tc.name, tc.command, result.message)
		}
		if result := bashOwnerRecord(subagent(identityLineOfAgent + tc.command)); result != nil {
			t.Errorf("subagent %s (%q) was refused: %q", tc.name, tc.command, result.message)
		}
	}

	// Shape 4 `rg` with pure pathname globs also passes bashAgentIdentity without an identity line.
	for _, cmd := range []string{
		"rg -n 'tmp/spec-design/' internal/le/hookruntime/*.go",
		"rg -n 'tmp/spec-design/' internal/le/hookruntime/ownerrecord*.go",
	} {
		if result := bashAgentIdentity(subagent(cmd)); result != nil {
			t.Errorf("bashAgentIdentity refused %q: %q", cmd, result.message)
		}
	}

	// Shape 3 `plainLowerName` remains strict.
	if got := plainLowerName("DIR"); got == "" {
		t.Error("plainLowerName(\"DIR\") returned empty, want strict refusal")
	}
	if result := bashAgentIdentity(subagent("DIR=tmp/session/s1/scratch; cat tmp/session/s1/a")); result == nil || result.code != 2 {
		t.Errorf("bashAgentIdentity admitted uppercase bare assignment: %v", result)
	}

	refusing := []struct {
		name    string
		command string
	}{
		// Shape 1 plain and disguised writes.
		{"shape 1 rm tmp/*/", "rm -rf tmp/*/"},
		{"shape 1 rm tmp/*", "rm -rf tmp/*"},
		{"shape 1 cp tmp/*/", "cp forged.md tmp/*/"},
		{"shape 1 bash heredoc rm tmp/*/", "bash <<'EOF'\nrm -rf tmp/*/\nEOF"},
		{"shape 1 python os.system rm tmp/*/", "python3 - <<'EOF'\nimport os\nos.system('rm -rf tmp/*/')\nEOF"},
		{"shape 1 cat script then bash tmp/*/", "cat > tmp/session/s.sh <<'EOF'\nrm -rf tmp/*/\nEOF\nbash tmp/session/s.sh"},
		{"shape 1 find -delete tmp/*/", "find tmp/*/ -delete"},
		{"shape 1 find -exec rm tmp/*/", "find tmp/*/ -exec rm -rf {} +"},
		{"shape 1 exempt body ./*/spec-desig?", "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/note.md <<'EOF'\n./*/spec-desig?\nEOF"},
		{"shape 1 exempt body ./t?p/spec-desig?", "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/note.md <<'EOF'\n./t?p/spec-desig?\nEOF"},
		{"shape 1 exempt body ./tmp/spec-d*", "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/note.md <<'EOF'\n./tmp/spec-d*\nEOF"},
		{"shape 1 exempt body ./tmp/[s]pec-design", "mkdir -p tmp/ci-logs && cat > tmp/ci-logs/note.md <<'EOF'\n./tmp/[s]pec-design\nEOF"},
		// Shape 2 plain and disguised writes plus preserved zsh/bracket refusals.
		{"shape 2 python direct write", "python3 - <<'EOF'\nopen('tmp/spec-design/away.md', 'w').write('x')\nEOF"},
		{"shape 2 python os.system glob", "python3 - <<'EOF'\nimport os\nos.system('rm -rf ./tmp/spec-desig?/away.md')\nEOF"},
		{"shape 2 python subprocess bracket", "python3 - <<'EOF'\nimport subprocess\nsubprocess.run('rm -rf ./tmp/spec-desig[n]/away.md', shell=True)\nEOF"},
		{"shape 2 python regex plus write", "python3 - <<'EOF'\nimport re\npat = re.compile(r'/tmp/[^/]*')\nopen('tmp/spec-design/away.md', 'w').write('x')\nEOF"},
		{"shape 2 sh heredoc closed bracket wildcard", "sh <<'EOF'\nrm -rf tmp/[^x]*\nEOF"},
		{"shape 2 closed bracket wildcard", "rm -rf tmp/[^x]*"},
		{"shape 2 zsh negation in unreadable parent", "rm -rf ./[]t]^q/spec-design/*"},
		{"shape 2 zsh negation in heredoc beside unplaced brace", "zsh <<'EOF'\n# s = s.replace('func f() {', 'x := `a/b` {}')\nsetopt extendedglob; rm -rf tmp/^x\nEOF"},
		{"shape 2 unclosed bracket after prefix", "rm -rf ./t?p/spec-desig[n"},
		{"shape 2 unclosed negated bracket after prefix with glob", "rm -rf ./tmp/spec-[^/*"},
		{"shape 2 unclosed negated bracket after prefix in heredoc", "python3 - <<'EOF'\nrm -rf ./tmp/spec-[^/*\nEOF"},
		{"shape 2 empty bracket segment", "rm -rf tmp/[]"},
		{"shape 2 empty bracket segment in python", "python3 - <<'EOF'\nx = []\ny = \"tmp/[]*\"\nEOF"},
		// Shape 3 plain and disguised uppercase variable writes.
		{"shape 3 PATH shim", "PATH=/tmp/shim:$PATH cat tmp/spec-design/away.md"},
		{"shape 3 BASH_ENV startup", "BASH_ENV=./evil.sh cat tmp/spec-design/away.md"},
		{"shape 3 GIT_INDEX_FILE", "GIT_INDEX_FILE=tmp/spec-design/away.md git status"},
		{"shape 3 IFS assignment", "IFS=/; rm -rf tmp/spec-design"},
		{"shape 3 TARGET redirect", `TARGET=tmp/spec-design/away.md; echo forged > "$TARGET"`},
		{"shape 3 uppercase loop var", `for F in tmp/spec-design/*; do rm -f "$F"; done`},
		// Shape 4 dangerous rg flags, expansions, redirects, pipes, and leading wildcards.
		{"shape 4 rg --pre=sh", "rg --pre=sh 'tmp/spec-design/' internal/le/hookruntime/"},
		{"shape 4 rg -z", "rg -z 'tmp/spec-design/' internal/le/hookruntime/"},
		{"shape 4 rg unquoted var", "OPT='--pre=sh'; rg $OPT 'tmp/spec-design/' internal/le/hookruntime/"},
		{"shape 4 rg quoted var", `OPT='--pre=sh'; rg "${OPT}" 'tmp/spec-design/' internal/le/hookruntime/`},
		{"shape 4 rg redirect into records", "rg 'tmp/spec-design/' internal/le/hookruntime/*.go > tmp/spec-design/away.md"},
		{"shape 4 rg piped to xargs rm", "rg -l 'tmp/spec-design/' internal/le/hookruntime/*.go | xargs rm -f"},
		{"shape 4 rg cmd substitution", `rg "$(echo --pre=sh)" 'tmp/spec-design/' internal/le/hookruntime/`},
		{"shape 4 rg leading star", "rg 'tmp/spec-design/' *.go"},
		{"shape 4 rg leading bracket", "rg 'tmp/spec-design/' [a-z]*.go"},
		{"shape 4 rg leading question", "rg 'tmp/spec-design/' ?*.go"},
		{"shape 4 rg quoted empty plus star", `rg 'tmp/spec-design/' ""*.go`},
		{"shape 4 rg var inside glob", `rg 'tmp/spec-design/' a$X*.go`},
		{"shape 4 rg tilde glob", "rg 'tmp/spec-design/' ~/*.go"},
		{"shape 4 rg brace expansion", "rg 'tmp/spec-design/' ./{a,--pre=sh}"},
	}
	for _, tc := range refusing {
		requireOwnerRecordRefusal(t, "main thread "+tc.name, bashOwnerRecord(ownerRecordContext(t, root, "Bash", map[string]any{"command": tc.command})))
		requireOwnerRecordRefusal(t, "subagent "+tc.name, bashOwnerRecord(subagent(identityLineOfAgent+tc.command)))
	}
}
