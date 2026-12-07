// Design: docs/architecture/core-design.md -- native Bash hook policy
// Related: gobuild.go -- parsed go build and go test judgment
// Related: gobuild_text.go -- text fallback judgment and -o path parsing
package hookruntime

import (
	"strings"
	"testing"
)

// TestRootBuildGuardsGoTestCompileBinaryPlacement drives bashRootBuild over
// direct and job-admitted `go test -c` / `go test -o` commands alongside
// non-compiling `go test` invocations.
//
// VALIDATES: `go test -c` without `-o` or with `-o` outside `bin/` and
// `tmp/session/<id>/bin/` is refused on both the parsed and text paths with
// advice naming `bin/<name>.test` and `tmp/session/<id>/bin/<name>.test`;
// `-o` resolving inside `bin/` or `tmp/session/<id>/bin/` passes; non-compile
// `go test` invocations (such as `-count=1`, `-c=false`, `-args -c`, or
// `bash -c 'go test -count=1 ...'`) and readers mentioning `go test -c` pass.
// PREVENTS: `go test -c ./pkg` writing `<pkg>.test` directly into the
// checkout root, and false positives on `-count=1` or `bash -c`.
func TestRootBuildGuardsGoTestCompileBinaryPlacement(t *testing.T) {
	root := goBuildTree(t)

	for _, row := range []struct {
		command string
		wantBin string
		wantSes string
	}{
		{
			command: `go test -c ./internal/x`,
			wantBin: `go test -c -o bin/x.test ./internal/x`,
			wantSes: `go test -c -o tmp/session/<id>/bin/x.test ./internal/x`,
		},
		{
			command: `./le job run label x quiet command go test -c ./internal/x`,
			wantBin: `go test -c -o bin/x.test ./internal/x`,
			wantSes: `go test -c -o tmp/session/<id>/bin/x.test ./internal/x`,
		},
		{
			command: `./le job run label x quiet command go test -c -o x.test ./internal/x`,
			wantBin: `go test -c -o bin/x.test ./internal/x`,
			wantSes: `go test -c -o tmp/session/<id>/bin/x.test ./internal/x`,
		},
		{
			command: `go test -c -- ./internal/x`,
			wantBin: `go test -c -o bin/x.test ./internal/x`,
			wantSes: `go test -c -o tmp/session/<id>/bin/x.test ./internal/x`,
		},
	} {
		result := guardVerdict(bashRootBuild, root, row.command)
		if result == nil || result.code != 2 {
			t.Fatalf("%q: verdict = %+v, want exit 2 refusal", row.command, result)
		}
		if !strings.Contains(result.message, "go test -c without -o bin/") {
			t.Errorf("%q: refusal lacks header: %s", row.command, result.message)
		}
		if !strings.Contains(result.message, row.wantBin) {
			t.Errorf("%q: refusal lacks %q: %s", row.command, row.wantBin, result.message)
		}
		if !strings.Contains(result.message, row.wantSes) {
			t.Errorf("%q: refusal lacks %q: %s", row.command, row.wantSes, result.message)
		}
	}

	for _, command := range []string{
		`go test -c -o bin/ -- ./...`,
		`./le job run label x quiet command go test -c -o bin/ -- ./...`,
		`./le job run label x quiet command go test -c -o bin/ ./cmd/../...`,
		`./le job run label x quiet command go test -c -o bin/ .//...`,
	} {
		result := guardVerdict(bashRootBuild, root, command)
		if result == nil || result.code != 2 {
			t.Fatalf("%q: verdict = %+v, want exit 2 whole-tree refusal", command, result)
		}
		if !strings.Contains(result.message, "a go build of a package tree") {
			t.Errorf("%q: refusal lacks whole-tree header: %s", command, result.message)
		}
	}

	judgeGuardRows(t, root, []guardRow{
		// Refused `go test -c` / `-o` forms (parsed and text paths).
		{"build", bashRootBuild, `go test -c ./internal/x`, true},
		{"build", bashRootBuild, `go test --c ./internal/x`, true},
		{"build", bashRootBuild, `go test -c=true ./internal/x`, true},
		{"build", bashRootBuild, `go test -c=1 ./internal/x`, true},
		{"build", bashRootBuild, `go test -o x.test ./internal/x`, true},
		{"build", bashRootBuild, `go test -c -o tmp/x.test ./internal/x`, true},
		{"build", bashRootBuild, `go test -c -o bin/../x.test ./internal/x`, true},
		{"build", bashRootBuild, `go test -c -o bin/$X ./internal/x`, true},
		{"build", bashRootBuild, `GOFLAGS=-c go test ./internal/x`, true},
		{"build", bashRootBuild, `cd internal/x && go test -c -o bin/x.test .`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o tmp/x.test ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o bin/../x.test ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o bin/$X ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command env GOFLAGS=-c go test ./internal/x`, true},
		{"build", bashRootBuild, `bash -c 'go test -c ./internal/x'`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o bin/ze ./cmd/ze && go test -c ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o bin/ ./...`, true},
		{"build", bashRootBuild, `go test -c -o bin/ ./...`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test 2>&1 -c ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test &>/dev/null -c ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test <&0 -c ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test &>>log -c ./internal/x`, true},
		{"build", bashRootBuild, `env GOFLAGS=-c 2>&1 go test ./internal/x`, true},
		{"build", bashRootBuild, `env GOFLAGS=-c &>/dev/null go test ./internal/x`, true},
		{"build", bashRootBuild, `go test -artifacts -c ./internal/x`, true},
		{"build", bashRootBuild, `go test -artifacts -o x.test ./internal/x`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -artifacts -c ./internal/x`, true},
		{"build", bashRootBuild, `go test -c -o bin/ -- ./...`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o bin/ -- ./...`, true},
		{"build", bashRootBuild, `go test -c -- ./internal/x`, true},
		{"build", bashRootBuild, `bash -c "GOFLAGS=\"-c\" go test ./internal/x"`, true},
		{"build", bashRootBuild, `bash -c "go test \"-c\" ./internal/x"`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o bin/ ./cmd/../...`, true},

		// Allowed `go test -c` / `-o` forms (output inside bin/ or session bin/).
		{"build", bashRootBuild, `go test -c -o bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `go test -c -o=bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `go test -c --o=bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `go test -c -o tmp/session/2026-08-10-abc123/bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `go test -o bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `cd internal/x && go test -c -o ../../bin/x.test .`, false},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o=bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `./le job run label x quiet command go test -c -o tmp/session/2026-08-10-abc123/bin/x.test ./internal/x`, false},
		{"build", bashRootBuild, `bash -c 'go test -c -o bin/x.test ./internal/x'`, false},
		{"build", bashRootBuild, `bash -c "go test -c -o \"bin/x.test\" ./internal/x"`, false},

		// Allowed non-compiling `go test` invocations and reader lines.
		{"build", bashRootBuild, `./le job run label x quiet command go test -count=1 ./internal/x`, false},
		{"build", bashRootBuild, `bash -c 'go test -count=1 ./internal/x'`, false},
		{"build", bashRootBuild, `bash -o pipefail -c 'go test ./internal/x'`, false},
		{"build", bashRootBuild, `go test -count=1 ./internal/x`, false},
		{"build", bashRootBuild, `go test -c=false ./internal/x`, false},
		{"build", bashRootBuild, `go test ./internal/x -args -c`, false},
		{"build", bashRootBuild, `go test ./internal/x -args -o "$OUT"`, false},
		{"build", bashRootBuild, `go test -run -c ./internal/x`, false},
		{"build", bashRootBuild, `go test -run -o "$PKG" ./internal/x`, false},
		{"build", bashRootBuild, `grep -n 'go test -c ./internal/x' docs/foo.md`, false},
	})

	t.Run("env GOFLAGS on text path", func(t *testing.T) {
		t.Setenv("GOFLAGS", "-c")
		command := `./le job run label x quiet command go test ./internal/x`
		result := guardVerdict(bashRootBuild, root, command)
		if result == nil || result.code != 2 {
			t.Fatalf("%q with GOFLAGS=-c: verdict = %+v, want exit 2 refusal", command, result)
		}
		if !strings.Contains(result.message, "go test -c without -o bin/") {
			t.Errorf("%q with GOFLAGS=-c: refusal lacks header: %s", command, result.message)
		}
	})
}

// TestRootBuildTextOutputPathParsing drives bashRootBuild and goBuildText with
// `-o` path traversals, `=`-joined `-o` spellings, and compound build lines.
//
// VALIDATES: `goBuildText` refuses `-o bin/../ze-host` and session-bin `..`
// traversals, refuses a compound line whose second `go build` omits `-o bin/`,
// and accepts `-o=bin/ze`, `--o=bin/ze`, and `-o=tmp/session/<id>/bin/ze`.
// PREVENTS: regex `-o\s+bin/` allowing path traversal out of `bin/` and
// falsely refusing valid `-o=bin/<name>` flags.
func TestRootBuildTextOutputPathParsing(t *testing.T) {
	root := goBuildTree(t)
	judgeGuardRows(t, root, []guardRow{
		// Refused `-o` traversal and unguarded second builds on the text path.
		{"build", bashRootBuild, `./le job run label x quiet command go build -o bin/../ze-host ./cmd/ze`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o=bin/../ze-host ./cmd/ze`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o tmp/session/2026-08-10-abc123/bin/../../ze ./cmd/ze`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o bin/$X ./cmd/ze`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o "bin/ze`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go build -C cmd/ze -o bin/ze .`, true},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o bin/ze ./cmd/ze && go build ./cmd/other`, true},
		{"build", bashRootBuild, `go build -o bin/../ze-host ./cmd/z`, true},

		// Allowed `-o=` and `-o` spellings on the text and parsed paths.
		{"build", bashRootBuild, `./le job run label x quiet command go build -o=bin/ze ./cmd/ze`, false},
		{"build", bashRootBuild, `./le job run label x quiet command go build --o=bin/ze ./cmd/ze`, false},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o="bin/ze" ./cmd/ze`, false},
		{"build", bashRootBuild, `./le job run label x quiet command go build -o=tmp/session/2026-08-10-abc123/bin/ze ./cmd/ze`, false},
		{"build", bashRootBuild, `./le job run label x quiet command go build 2>&1 -o bin/ze ./cmd/ze`, false},
		{"build", bashRootBuild, `go build -o=bin/z ./cmd/z`, false},
	})
}
