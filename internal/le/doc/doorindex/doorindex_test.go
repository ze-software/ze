// VALIDATES: the door index answers the doors whose base is the longest whole
// component prefix of a file, and refuses a door that lost its header.
// PREVENTS: the derivation of `le spec design documents` and the door read gate
// disagreeing about which door a file sits under.
package doorindex

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeDoor writes one page under the fixture's ai/doors.
func writeDoor(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, filepath.FromSlash(Dir))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestCoveringTakesTheLongestBase is the rule. Method: a system door over
// internal and a command door over internal/component/command; a file under
// the command tree answers the command door alone, a sibling tree whose name
// extends it answers the system door, and a door with no header is an error.
func TestCoveringTakesTheLongestBase(t *testing.T) {
	root := t.TempDir()
	writeDoor(t, root, "README.md", "# Doors\n")
	writeDoor(t, root, "system.md", "# System\n\n<!-- door-base: pkg cmd/ze internal -->\n")
	writeDoor(t, root, "commands-cli.md", "# Commands\n\n<!-- door-base: internal/component/command/ -->\n")
	index, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := index.Covering("internal/component/command/pipe.go"); !slices.Equal(got, []string{Dir + "/commands-cli.md"}) {
		t.Fatalf("pipe.go is covered by %q", got)
	}
	if got := index.Covering("internal/component/commander/x.go"); !slices.Equal(got, []string{SystemDoor}) {
		t.Fatalf("a sibling tree is covered by %q", got)
	}
	if got := index.Covering("docs/architecture/x.md"); len(got) != 0 {
		t.Fatalf("a path no base reaches is covered by %q", got)
	}

	writeDoor(t, root, "broken.md", "# Broken\n")
	_, err = Load(root)
	if _, ok := errors.AsType[*HeaderError](err); !ok {
		t.Fatalf("a door with no header loaded (err %v)", err)
	}
}

// TestHoldsAnswersTheDoorsAlone is the membership the spec door gate filters a
// derivation's pages by. Method: a checkout with a README index and two doors;
// each door is held, and the README, a page under ai/doors the checkout does
// not hold, and a docs page are not.
func TestHoldsAnswersTheDoorsAlone(t *testing.T) {
	root := t.TempDir()
	writeDoor(t, root, "README.md", "# Doors\n")
	writeDoor(t, root, "system.md", "# System\n\n<!-- door-base: pkg cmd/ze internal -->\n")
	writeDoor(t, root, "commands-cli.md", "# Commands\n\n<!-- door-base: internal/component/command/ -->\n")
	index, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, page := range []string{SystemDoor, Dir + "/commands-cli.md"} {
		if !index.Holds(page) {
			t.Fatalf("Holds(%q) = false, want true", page)
		}
	}
	for _, page := range []string{indexPage, Dir + "/absent.md", "docs/architecture/core-design.md", "commands-cli.md"} {
		if index.Holds(page) {
			t.Fatalf("Holds(%q) = true, want false", page)
		}
	}
}

// TestLoadRefusesDuplicateDoorBaseHeader pins that a door carrying two
// `<!-- door-base:` lines is refused instead of silently ignoring the second.
func TestLoadRefusesDuplicateDoorBaseHeader(t *testing.T) {
	root := t.TempDir()
	writeDoor(t, root, "system.md", "# System\n\n<!-- door-base: internal -->\n<!-- door-base: pkg -->\n")

	_, err := Load(root)
	headerErr, ok := errors.AsType[*HeaderError](err)
	if !ok {
		t.Fatalf("Load answered %v, want *HeaderError", err)
	}
	if headerErr.Page != SystemDoor {
		t.Errorf("HeaderError.Page = %q, want %q", headerErr.Page, SystemDoor)
	}
	if !strings.Contains(headerErr.Reason, "more than one") {
		t.Errorf("HeaderError.Reason = %q, want mention of multiple door-base headers", headerErr.Reason)
	}
}

// TestValidateTargetsChecksEveryBaseOnDisk pins that ValidateTargets accepts
// existing files and directories and reports missing or escaping targets while
// Load itself still succeeds without requiring target trees on disk.
func TestValidateTargetsChecksEveryBaseOnDisk(t *testing.T) {
	root := t.TempDir()
	writeDoor(t, root, "system.md", "# System\n\n<!-- door-base: internal cmd/ze/main.go -->\n")
	writeDoor(t, root, "broken.md", "# Broken\n\n<!-- door-base: internal/missing ../outside -->\n")
	if err := os.MkdirAll(filepath.Join(root, "internal"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd", "ze"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "ze", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	index, err := Load(root)
	if err != nil {
		t.Fatalf("Load should not fail on missing target paths: %v", err)
	}
	problems := index.ValidateTargets(root)
	if len(problems) != 2 {
		t.Fatalf("ValidateTargets returned %d problems, want 2: %+v", len(problems), problems)
	}
	if problems[0].Page != Dir+"/broken.md" || !strings.Contains(problems[0].Reason, "internal/missing") {
		t.Errorf("problem[0] = %+v, want broken.md missing internal/missing", problems[0])
	}
	if problems[1].Page != Dir+"/broken.md" || !strings.Contains(problems[1].Reason, "../outside") {
		t.Errorf("problem[1] = %+v, want broken.md escaping ../outside", problems[1])
	}
}

// VALIDATES: doorBases refuses "/" (never trimming it to "") and
// ValidateTargets refuses non-canonical forms (".", "./internal", "internal//",
// "internal/a/../b") so ValidateTargets and underBase cannot disagree.
// PREVENTS: a door-base entry passing ValidateTargets while failing to match
// files in Covering/underBase, or "/" silently collapsing into an empty base.
func TestDoorBaseRefusesRootAndNonCanonicalPaths(t *testing.T) {
	t.Run("root slash rejected at Load", func(t *testing.T) {
		root := t.TempDir()
		writeDoor(t, root, "root.md", "# Root\n\n<!-- door-base: / -->\n")

		_, err := Load(root)
		headerErr, ok := errors.AsType[*HeaderError](err)
		if !ok {
			t.Fatalf("Load answered %v, want *HeaderError", err)
		}
		if !strings.Contains(headerErr.Reason, "root or an empty path") {
			t.Errorf("HeaderError.Reason = %q, want mention of root or empty path", headerErr.Reason)
		}
	})

	for _, tc := range []struct {
		name string
		base string
	}{
		{name: "dot", base: "."},
		{name: "dot slash prefix", base: "./internal"},
		{name: "double trailing slash", base: "internal//"},
		{name: "unclean parent segment", base: "internal/a/../b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "internal", "a"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(root, "internal", "b"), 0o750); err != nil {
				t.Fatal(err)
			}
			writeDoor(t, root, "bad.md", "# Bad\n\n<!-- door-base: "+tc.base+" -->\n")

			index, err := Load(root)
			if err != nil {
				t.Fatalf("Load(%s): %v", tc.base, err)
			}
			problems := index.ValidateTargets(root)
			if len(problems) != 1 {
				t.Fatalf("ValidateTargets(%s) = %+v, want 1 problem", tc.base, problems)
			}
			if problems[0].Page != Dir+"/bad.md" {
				t.Errorf("problem.Page = %q, want %q", problems[0].Page, Dir+"/bad.md")
			}
		})
	}
}
