// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Related: modules.go -- the YANG half these fixtures drive

// VALIDATES: a changed setting is found from two git trees, and named with its
// statement path and both of its texts.
// PREVENTS: a closure or a direct fix that changes a setting being asked
// nothing, and prose or another session's file being read as a setting.
package docsurface

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	thingPath   = "internal/component/thing/yang/ze-thing-conf.yang"
	thingName   = "ze-thing-conf"
	thingModule = `module ze-thing-conf {
  namespace "urn:ze:thing:conf";
  prefix thing;
  import ze-extensions { prefix ze; }
  description "Things.";
  revision 2026-01-01 { description "First."; }
  container thing {
    ze:help "Configures things.";
    leaf port { type uint16 { range "1..65535"; } default 80; ze:help "TCP port."; }
    leaf name { type string; }
  }
}
`
	// thingContainer is where thingModule holds its leaves.
	thingContainer = `module "ze-thing-conf" / container "thing"`
)

// yangRepository is a small git repository in a temporary directory.
type yangRepository struct {
	t    *testing.T
	root string
}

func newYANGRepository(t *testing.T) yangRepository {
	t.Helper()
	r := yangRepository{t: t, root: t.TempDir()}
	r.git("init", "-q", "--initial-branch=main")
	return r
}

func (r yangRepository) git(args ...string) string {
	r.t.Helper()
	command := exec.CommandContext(r.t.Context(), "git", append([]string{"-C", r.root,
		"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	output, err := command.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func (r yangRepository) write(name, text string) {
	r.t.Helper()
	filename := filepath.Join(r.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(filename), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r yangRepository) remove(directory string) {
	r.t.Helper()
	if err := os.RemoveAll(filepath.Join(r.root, filepath.FromSlash(directory))); err != nil {
		r.t.Fatal(err)
	}
}

// commit commits every file on disk and answers the commit.
func (r yangRepository) commit() string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", "fixture")
	return r.git("rev-parse", "HEAD")
}

// modules answers the YANG half of the comparison.
func (r yangRepository) modules(before, after string) []Change {
	r.t.Helper()
	compared, err := newTrees(r.root, before, after)
	if err != nil {
		r.t.Fatal(err)
	}
	changes, err := compareModules(compared)
	if err != nil {
		r.t.Fatal(err)
	}
	return changes
}

// editedModule answers the changes between thingModule and edited.
func editedModule(t *testing.T, edited string) []Change {
	t.Helper()
	r := newYANGRepository(t)
	r.write(thingPath, thingModule)
	before := r.commit()
	r.write(thingPath, edited)
	return r.modules(before, r.commit())
}

// replaceOnce edits thingModule and refuses an edit that changes nothing.
func replaceOnce(t *testing.T, old, replacement string) string {
	t.Helper()
	if strings.Count(thingModule, old) != 1 {
		t.Fatalf("the fixture module holds %q %d times, want once", old, strings.Count(thingModule, old))
	}
	return strings.Replace(thingModule, old, replacement, 1)
}

// onlyChange answers the one change of changes, to the module name.
func onlyChange(t *testing.T, changes []Change, name string) Change {
	t.Helper()
	if len(changes) != 1 {
		t.Fatalf("changes = %+v, want one, to %s", changes, name)
	}
	if changes[0].Kind != KindModule {
		t.Fatalf("kind = %d, want a module", changes[0].Kind)
	}
	if changes[0].Name != name {
		t.Fatalf("name = %q, want %q", changes[0].Name, name)
	}
	if len(changes[0].Differences) == 0 {
		t.Fatalf("the change to %s names no difference", name)
	}
	return changes[0]
}

func TestDetectionJudgesAModuleAnEarlierCommitRemoved(t *testing.T) {
	r := newYANGRepository(t)
	r.write("README.md", "one\n")
	r.write(thingPath, thingModule)
	declared := r.commit()
	r.remove("internal/component/thing")
	removed := r.commit()
	r.write("README.md", "two\n")
	latest := r.commit()

	for _, after := range []string{removed, latest} {
		change := onlyChange(t, r.modules(declared, after), thingName)
		difference := change.Differences[0]
		if difference.After != "" {
			t.Fatalf("after = %q, want nothing: the module is gone", difference.After)
		}
		if !strings.HasPrefix(difference.Before, `module "ze-thing-conf"`) {
			t.Fatalf("before = %q, want the module that was removed", difference.Before)
		}
	}
	if changes := r.modules(removed, latest); len(changes) != 0 {
		t.Fatalf("changes = %+v, want none once the module is gone from both sides", changes)
	}
}

func TestDetectionIgnoresAnUncommittedModule(t *testing.T) {
	r := newYANGRepository(t)
	r.write(thingPath, thingModule)
	before := r.commit()
	r.write("README.md", "documentation\n")
	after := r.commit()
	r.write(thingPath, replaceOnce(t, "default 80", "default 443"))
	r.write("internal/component/other/yang/ze-other-conf.yang", "module ze-other-conf { container other; }\n")

	if changes := r.modules(before, after); len(changes) != 0 {
		t.Fatalf("changes = %+v, want none: both edits are on disk alone", changes)
	}
	// The same edits are changes once a commit holds them.
	changes := r.modules(after, r.commit())
	names := make([]string, 0, len(changes))
	for _, change := range changes {
		names = append(names, change.Name)
	}
	if want := []string{"ze-other-conf", thingName}; !slices.Equal(names, want) {
		t.Fatalf("changed modules = %q, want %q", names, want)
	}
}

func TestDetectionIgnoresYANGProseAndSpelling(t *testing.T) {
	const respelled = `// A comment.
module ze-thing-conf {
  namespace "urn:ze:thing:" + "conf";
  prefix t;
  import ze-extensions { prefix zx; reference "The extensions."; }
  organization "Ze";
  contact "nobody@example.invalid";
  description "Every thing
     there is.";
  revision 2026-02-02 { description "Second."; }
  revision 2026-01-01 { description "First, reworded."; }
  container "thing" {
    description "Added.";
    leaf port {
      default "80";
      zx:help "The port to listen on.";
      type uint16 { range "1 .. 65535"; }
      reference "RFC 9293";
    }
    leaf name { type string { } description "Added at depth."; }
  }
}
`
	if changes := editedModule(t, respelled); len(changes) != 0 {
		t.Fatalf("changes = %+v, want none: only prose and spelling differ", changes)
	}
}

func TestDetectionNamesWhatChangedInAModule(t *testing.T) {
	for name, test := range map[string]struct {
		old, edited string
		want        Difference
	}{
		"value": {
			old: "default 80", edited: "default 443",
			want: Difference{Where: thingContainer + ` / leaf "port"`, Before: `default "80"`, After: `default "443"`},
		},
		"renamed leaf": {
			old: "leaf name", edited: "leaf label",
			want: Difference{Where: thingContainer, Before: `leaf "name" { type "string" }`, After: `leaf "label" { type "string" }`},
		},
		"added leaf": {
			old: "leaf name", edited: "leaf extra { type string; } leaf name",
			want: Difference{Where: thingContainer, After: `leaf "extra" { type "string" }`},
		},
		"removed leaf": {
			old: "    leaf name { type string; }\n", edited: "",
			want: Difference{Where: thingContainer, Before: `leaf "name" { type "string" }`},
		},
		"extension": {
			old: "leaf name { type string; }", edited: "leaf name { type string; ze:sensitive; }",
			want: Difference{Where: thingContainer + ` / leaf "name"`, After: "ze-extensions:sensitive"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			change := onlyChange(t, editedModule(t, replaceOnce(t, test.old, test.edited)), thingName)
			if want := []Difference{test.want}; !slices.Equal(change.Differences, want) {
				t.Fatalf("differences = %+v\nwant %+v", change.Differences, want)
			}
		})
	}
}

func TestDetectionNamesAChangedOrder(t *testing.T) {
	edited := replaceOnce(t, "    leaf name { type string; }\n", "")
	edited = strings.Replace(edited, "    leaf port", "    leaf name { type string; }\n    leaf port", 1)
	change := onlyChange(t, editedModule(t, edited), thingName)
	want := []Difference{{
		Where:  thingContainer + " / order",
		Before: `leaf "port" { default "80"; type "uint16" { range "1..65535" } }`,
		After:  `leaf "name" { type "string" }`,
	}}
	if !slices.Equal(change.Differences, want) {
		t.Fatalf("differences = %+v\nwant %+v", change.Differences, want)
	}
}

func TestDetectionKeepsALongDifferenceInView(t *testing.T) {
	shared := strings.Repeat("é", 200)
	r := newYANGRepository(t)
	r.write(thingPath, replaceOnce(t, "default 80", `default "`+shared+`1"`))
	before := r.commit()
	r.write(thingPath, replaceOnce(t, "default 80", `default "`+shared+`2"`))
	difference := onlyChange(t, r.modules(before, r.commit()), thingName).Differences[0]
	if !strings.HasSuffix(difference.Before, `1"`) {
		t.Fatalf("before = %q, want its end, where the two differ", difference.Before)
	}
	if !strings.HasSuffix(difference.After, `2"`) {
		t.Fatalf("after = %q, want its end, where the two differ", difference.After)
	}
	for _, text := range []string{difference.Before, difference.After} {
		if len(text) > shownBytesMax+2*len(cutMark) {
			t.Fatalf("%q is %d bytes, too long for a refusal", text, len(text))
		}
		if strings.ToValidUTF8(text, "") != text {
			t.Fatalf("%q was cut inside a character", text)
		}
	}
}

func TestDetectionReadsAModuleOnOneSideAlone(t *testing.T) {
	r := newYANGRepository(t)
	before := r.commit()
	r.write(thingPath, thingModule)
	difference := onlyChange(t, r.modules(before, r.commit()), thingName).Differences[0]
	if difference.Before != "" {
		t.Fatalf("before = %q, want nothing: the module is new", difference.Before)
	}
	if !strings.HasPrefix(difference.After, `module "ze-thing-conf" { `) {
		t.Fatalf("after = %q, want the new module", difference.After)
	}
}

func TestDetectionFollowsAModuleByItsName(t *testing.T) {
	r := newYANGRepository(t)
	r.write(thingPath, thingModule)
	before := r.commit()
	r.remove("internal/component/thing")
	r.write("internal/plugins/thing/yang/ze-thing-conf.yang", thingModule)
	moved := r.commit()
	if changes := r.modules(before, moved); len(changes) != 0 {
		t.Fatalf("changes = %+v, want none: the module only moved", changes)
	}

	r.remove("internal/plugins/thing")
	r.write("internal/plugins/thing/testdata/yang/ze-thing-conf.yang", thingModule)
	change := onlyChange(t, r.modules(moved, r.commit()), thingName)
	if change.Differences[0].After != "" {
		t.Fatalf("after = %q, want nothing: Ze no longer ships the module", change.Differences[0].After)
	}
}

func TestDetectionReportsAModuleThatDoesNotParse(t *testing.T) {
	const broken = "module ze-thing-conf { container thing {\n"
	change := onlyChange(t, editedModule(t, broken), thingName)
	if len(change.Differences) != 1 {
		t.Fatalf("differences = %+v, want the file alone", change.Differences)
	}
	difference := change.Differences[0]
	if difference.Where != thingPath {
		t.Fatalf("where = %q, want the file", difference.Where)
	}
	if difference.Before != `module "ze-thing-conf"` {
		t.Fatalf("before = %q, want the module that parsed", difference.Before)
	}
	if !strings.HasPrefix(difference.After, "does not parse: ") {
		t.Fatalf("after = %q, want the parse failure", difference.After)
	}

	// A new file declares its name nowhere else, so the file name gives it.
	r := newYANGRepository(t)
	before := r.commit()
	r.write("internal/component/thing/yang/ze-new-conf@2026-01-01.yang", broken)
	r.write("internal/component/thing/yang/ze-empty-conf.yang", "// nothing\n")
	changes := r.modules(before, r.commit())
	if len(changes) != 2 {
		t.Fatalf("changes = %+v, want both files", changes)
	}
	onlyChange(t, changes[:1], "ze-empty-conf")
	onlyChange(t, changes[1:], "ze-new-conf")
}

func TestDetectionParsesNoYANGTheChangeDoesNotCarry(t *testing.T) {
	r := newYANGRepository(t)
	r.write(thingPath, "module ze-thing-conf {\n")
	r.write("internal/test/plugins/fake/yang/ze-fake-conf.yang", "module ze-fake-conf {\n")
	before := r.commit()
	r.write("README.md", "documentation\n")
	r.write("internal/test/plugins/fake/yang/ze-fake-conf.yang", "module ze-fake-conf { leaf\n")
	if changes := r.modules(before, r.commit()); len(changes) != 0 {
		t.Fatalf("changes = %+v, want none: no shipped module is carried", changes)
	}
}

func TestCompareAnswersAChangedSetting(t *testing.T) {
	r := newYANGRepository(t)
	r.write(thingPath, thingModule)
	before := r.commit()
	r.write(thingPath, replaceOnce(t, "default 80", "default 443"))
	r.commit()
	changes, err := Compare(r.root, before, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	onlyChange(t, changes, thingName)
}
