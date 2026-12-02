package hookruntime

import (
	"testing"
)

// VALIDATES: commandNamesArtifact names an artifact only by its path, a path
// inside it, a directory holding it written with a slash in the word, or a
// glob that reaches one of those, read word by word from the parsed line; a
// line that does not parse, a word the shell builds, and a script handed to a
// shell (`bash -c`, a here-document or here-string a shell reads) are read by
// their text.
// PREVENTS: the refusal "plan/release/roadmap.md is derived, and another
// session is rebuilding it now" of `wc -c plan/templates/TEMPLATE.md`, and the
// rebuild every command naming any file under ai/, plan/, docs/ or standards/rfc/ paid.
func TestCommandNamesArtifactByWordsNotText(t *testing.T) {
	root := t.TempDir()
	for _, row := range []struct {
		artifact, command string
		want              bool
	}{
		{"plan/release/roadmap.md", "grep -n x plan/release/roadmap.md", true},
		{"plan/release/roadmap.md", "grep -rn x plan/", true},
		{"plan/release/roadmap.md", "grep -rn x plan/release/", true},
		{"plan/release/roadmap.md", "grep -rn x ./plan/", true},
		{"plan/release/roadmap.md", "grep -rn x " + root + "/plan/", true},
		{"plan/release/roadmap.md", "cat plan/*/roadmap.md", true},
		{"plan/release/roadmap.md", "grep -rn x plan/*/", true},
		{"plan/release/roadmap.md", `grep -rn x "$HOME"/plan/`, true},
		{"plan/release/roadmap.md", "cat <<EOF\n$(grep -rn x plan/)\nEOF", true},
		{"plan/release/roadmap.md", "grep -rn x plan/ 'unterminated", true},
		{"ai/PACKAGE-MAP.md", "grep -rn x ai/", true},
		{"standards/rfc/requirements", "cat standards/rfc/requirements/rfc4271.md", true},
		{"standards/rfc/requirements", "grep -rn x standards/rfc/", true},
		{"plan/release/roadmap.md", "grep -rn x plan/release", true},
		{"plan/release/roadmap.md", "grep -rn x ./plan", true},
		{"plan/release/roadmap.md", "grep -rn x plan/rel*", true},
		{"plan/release/roadmap.md", "bash -c 'grep -rn x plan/'", true},
		{"plan/release/roadmap.md", "bash <<'EOF'\ngrep -rn x plan/\nEOF", true},
		{"plan/release/roadmap.md", "sh -s <<< 'grep -rn x plan/'", true},

		{"plan/release/roadmap.md", "wc -c plan/templates/TEMPLATE.md", false},
		{"plan/release/roadmap.md", "ls tmp/spec-design/judged/ 2>&1 | head -30", false},
		{"plan/release/roadmap.md", "sed -n 1,20p plan/release/fixes/spec-x.md", false},
		{"plan/release/roadmap.md", "ls plan/*.md", false},
		{"plan/release/roadmap.md", "grep -rn x plan", false},
		{"plan/release/roadmap.md", "cat >> tmp/session/notes.md <<'EOF'\nsee plan/ and ai/\nEOF", false},
		{"ai/PACKAGE-MAP.md", "sed -n 1,5p ai/rules/CORE.md", false},
		{"ai/PACKAGE-MAP.md", "grep -n x ai/doors/system.md docs/architecture/core-design.md", false},
		{"standards/rfc/requirements", "cat standards/rfc/short/rfc4271.md", false},
		{"plan/release/roadmap.md", "grep -rn x pl*", false},
		{"plan/release/roadmap.md", "cat > tmp/session/x.sh <<'EOF'\ngrep -rn x plan/\nEOF", false},
	} {
		got := commandNamesArtifact(row.command, parseCommandLine(row.command), root, row.artifact)
		if got != row.want {
			t.Errorf("commandNamesArtifact(%q, %s) = %v, want %v", row.command, row.artifact, got, row.want)
		}
	}
}
