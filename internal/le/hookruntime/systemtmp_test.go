// Design: docs/architecture/core-design.md -- native Bash hook policy
// Related: systemtmp.go -- namesSystemTmp, the judgment these rows drive
package hookruntime

import "testing"

// TestSystemTmpPassesATmpUnderTheHomeDirectory drives the /tmp guard with
// paths under `~/`, and with the spellings beside them that can still be the
// system directory. Every row is a reader line, so the word judgment decides
// it and never the text pattern.
//
// VALIDATES: `~/tmp` names a directory of the user's home and passes, while a
// `..`, an expansion, a glob above the tmp, `~user`, `~+` and `~-` keep the
// refusal.
// PREVENTS: `ls ~/tmp` refused as an access to /tmp, and a lift wide enough
// to pass `~/../../tmp`.
func TestSystemTmpPassesATmpUnderTheHomeDirectory(t *testing.T) {
	t.Setenv("HOME", "/home/operator")
	rows := []guardRow{
		{"tmp", bashSystemTmp, `ls ~/tmp`, false},
		{"tmp", bashSystemTmp, `cat ~/tmp/x.log`, false},
		{"tmp", bashSystemTmp, `ls ~/tmp/*.log`, false},
		{"tmp", bashSystemTmp, `cat ~/a/tmp/x`, false},
		{"tmp", bashSystemTmp, `cat ~/tmp/tmp/x`, false},
		{"tmp", bashSystemTmp, `cat < ~/tmp/x`, false},
		{"tmp", bashSystemTmp, `[[ -f ~/tmp/x ]]`, false},
		{"tmp", bashSystemTmp, `log=~/tmp; cat "$log/x"`, false},
		// A quoted tilde is a directory named `~`, or a search pattern.
		{"tmp", bashSystemTmp, `ls "~/tmp"`, false},
		{"tmp", bashSystemTmp, `grep -rn '~/tmp' docs`, false},

		{"tmp", bashSystemTmp, `ls ~operator/tmp`, true},
		{"tmp", bashSystemTmp, `ls "~"operator/tmp`, true},
		{"tmp", bashSystemTmp, `ls ~+/tmp`, true},
		{"tmp", bashSystemTmp, `ls ~-/tmp`, true},
		{"tmp", bashSystemTmp, `ls ~/../../tmp`, true},
		{"tmp", bashSystemTmp, `ls ~/'..'/../tmp`, true},
		{"tmp", bashSystemTmp, `cat ~/tmp/../../../tmp/x`, true},
		{"tmp", bashSystemTmp, `ls ~/.?/.?/tmp`, true},
		{"tmp", bashSystemTmp, `ls ~/*/tmp`, true},
		{"tmp", bashSystemTmp, `ls ~$D/tmp`, true},
		{"tmp", bashSystemTmp, `ls ~/"$D"/tmp`, true},
		// The split at `:` leaves no piece of the source with a `$` in
		// front of the /tmp, so only the whole word shows the expansion.
		{"tmp", bashSystemTmp, `ls ~/${x:-../..}/tmp`, true},
		{"tmp", bashSystemTmp, `cat ~/tmp/x /tmp/y`, true},
		{"tmp", bashSystemTmp, `log=~/tmp:/tmp; cat x`, true},
	}
	for _, row := range rows {
		if _, outside := readerLineCommands(row.command, ""); outside != "" {
			t.Errorf("%q: not a reader line: %s", row.command, outside)
		}
	}
	judgeGuardRows(t, t.TempDir(), rows)
}

// TestSystemTmpRefusesATildeWhoseHomeReachesTmp drives `~/tmp` with home
// directories that make it /tmp or a path under it, and with one the hook
// cannot read.
//
// VALIDATES: the home directory is read before `~/tmp` passes.
// PREVENTS: `ls ~/tmp` passing in a container whose HOME is `/`.
func TestSystemTmpRefusesATildeWhoseHomeReachesTmp(t *testing.T) {
	for _, home := range []string{"", "/", "//", "/tmp", "/tmp/operator", "/home/../tmp", "home"} {
		t.Run("home="+home, func(t *testing.T) {
			t.Setenv("HOME", home)
			judgeGuardRows(t, t.TempDir(), []guardRow{
				{"tmp", bashSystemTmp, `ls ~/tmp`, true},
			})
		})
	}
}

// TestLineThatAssignsHomeIsNoReaderLine pins what homeOutsideSystemTmp rests
// on: the word judgment reads the hook's own HOME, so no line it judges may
// change that variable.
//
// VALIDATES: each way a reader could assign HOME puts the line outside the
// reader line.
// PREVENTS: `HOME=/; ls ~/tmp` cleared against the home the line replaced.
func TestLineThatAssignsHomeIsNoReaderLine(t *testing.T) {
	for _, line := range []string{
		`HOME=/; ls ~/tmp`,
		`HOME=/ ls ~/tmp`,
		`export HOME=/; ls ~/tmp`,
		`for HOME in /; do ls ~/tmp; done`,
		`read -r HOME < f; ls ~/tmp`,
	} {
		if _, outside := readerLineCommands(line, ""); outside == "" {
			t.Errorf("%q: read as a reader line", line)
		}
	}
}
