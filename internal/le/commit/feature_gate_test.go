// Related: specsubsystem.go -- specOwnerRefusals, the owner comparison
// Related: ../feature/change.go -- the `feature check` change-set check Create runs
//
// VALIDATES: `./le commit create` refuses a new plugin no feature declaration
// names, a declaration that starts listing an RFC nothing accounts for, and a
// spec whose Subsystem row contradicts the one component that owns every
// directory it changes; it admits what the parent already held, judges a
// `hunks` commit on the text it carries, and answers exit 3 when an input
// cannot be read.
// PREVENTS: work the website counts nowhere or in the wrong tile landing with
// no word to its author, and a commit held for debt it did not add.
package commit

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/commit/hunks"
	"github.com/ze-software/ze/internal/le/rfc"
)

const (
	examplePluginFile = "internal/plugins/example/register.go"
	examplePlugin     = "package example\n\nfunc init() { register() }\n\nfunc register() {}\n"
	bgpFeaturePath    = "features/bgp.md"
	ownedSpecPath     = "plan/post-release/features/spec-widget.md"
)

// placementCatalog holds two release components, evidence, and one component
// that comes after the first release.
const placementCatalog = `{
  "quarter": "2026-10-01",
  "release": [
    {"id": "bgp", "short": "BGP", "title": "BGP", "specs": []},
    {"id": "forwarding", "short": "Forwarding", "title": "Forwarding", "specs": []},
    {"id": "evidence", "short": "Evidence", "title": "Evidence", "specs": []}
  ],
  "after": [{"id": "vpp", "short": "VPP", "title": "VPP", "note": "after", "specs": []}]
}
`

// featureDeclaration is a declaration that parses, in the given component.
func featureDeclaration(subsystem, directories, rfcs string) string {
	return "# Example\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n| Name | Example |\n| Kind | daemon |\n" +
		"| Subsystem | " + subsystem + " |\n| Scope | complete |\n| Level | experimental |\n| Components | " + directories + " |\n" +
		"| RFCs | " + rfcs + " |\n\n## Description\n\n1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"
}

// ownedSpec is a skeleton spec tagged with subsystem that changes directories.
func ownedSpec(subsystem string, directories ...string) string {
	var text strings.Builder
	text.WriteString(subsystemSpec("| Subsystem | " + subsystem + " |\n"))
	text.WriteString("\n## Subsystems changed\n\n")
	for _, directory := range directories {
		text.WriteString("- `")
		text.WriteString(directory)
		text.WriteString("` - the work\n")
	}
	return text.String()
}

// placementRepository is a checkout whose HEAD holds placementCatalog, a
// declaration per component, and the given files.
func placementRepository(t *testing.T, committed map[string]string) string {
	t.Helper()
	files := map[string]string{
		"website/data/release-components.json": placementCatalog,
		bgpFeaturePath:                         featureDeclaration("bgp", "internal/component/bgp", "-"),
		"features/interfaces.md":               featureDeclaration("forwarding", "internal/component/iface, internal/plugins/iface", "-"),
		"features/plugins.md":                  featureDeclaration("forwarding", "internal/component/bgp/plugins", "-"),
		"features/shared.md":                   featureDeclaration("forwarding", "internal/component/shared", "-"),
		"features/shared-too.md":               featureDeclaration("bgp", "internal/component/shared", "-"),
		"features/vpp.md":                      featureDeclaration("vpp", "internal/component/vpp", "-"),
		"features/broken.md":                   "# Broken\n\n| Components | internal/component/lost |\n",
	}
	maps.Copy(files, committed)
	root := newCommitRepository(t)
	commitFixture(t, root, "placement", files, nil)
	return root
}

func requireRefusal(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("the commit was admitted, want:\n%s", want)
	}
	if err.Error() != want {
		t.Fatalf("the commit was refused with:\n%s\n\nwant:\n%s", err, want)
	}
	if code := exitCodeOf(err); code != 1 {
		t.Fatalf("exit code = %d, want 1 (refused)", code)
	}
}

// undeclaredExample is the whole refusal of a commit that registers the example
// plugin in file while no declaration names it.
func undeclaredExample(file string) string {
	return "./le feature check refused what this commit adds:\n" +
		"internal/plugins/example registers for the first time, in " + file + ", " +
		"and no features/*.md declaration that parses names it or a path below it (one naming a directory above it, or with Scope rejected, does not count)\n" +
		"the website lists what Ze ships from the declarations, so this directory would be missing from the feature status page and from its component\n" +
		"fix: add internal/plugins/example to the Components row of the features/*.md declaration it belongs to and renew that Doc review, " +
		"or write a new declaration with the row | Components | internal/plugins/example | and Scope future when the feature is not there yet, " +
		"and carry that file in this commit"
}

// taggedBGP is the whole refusal of ownedSpecPath tagged `bgp` while `forwarding`
// owns every directory it changes. owned names each directory and its owner.
func taggedBGP(owned string) string {
	return ownedSpecPath + " names bgp in its Subsystem row, and every directory it changes belongs to forwarding: " + owned + "\n" +
		"the homepage counts a spec in the component its row names, so this one would count in the wrong tile\n" +
		"fix: write | Subsystem | forwarding | in the header table of " + ownedSpecPath
}

func TestCreateRefusesANewPluginNoFeatureCovers(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "feature-new-plugin-fixture")
	root := newCommitRepository(t)
	commitFixture(t, root, "features", map[string]string{bgpFeaturePath: featureDeclaration("bgp", "internal/component/bgp", "-")}, nil)
	writeCommitFixture(t, root, examplePluginFile, examplePlugin)

	_, err := Create(root, &Options{Subject: "a new plugin", Files: []string{examplePluginFile}, NoTest: "a fixture", DryRun: true})

	requireRefusal(t, err, undeclaredExample(examplePluginFile))
}

func TestCreateRefusesAFeatureListingAnUnaccountedRFC(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "feature-unaccounted-rfc-fixture")
	root := newCommitRepository(t)
	files := rfc.FixtureFiles()
	files[bgpFeaturePath] = featureDeclaration("bgp", "internal/component/bgp", "-")
	commitFixture(t, root, "an unfinished summary", files, nil)
	writeCommitFixture(t, root, bgpFeaturePath, featureDeclaration("bgp", "internal/component/bgp", rfc.FixtureStem))
	account, err := rfc.AccountFor(func(rel string) (string, bool, error) {
		text, held := files[rel]
		return text, held, nil
	}, rfc.FixtureStem)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Create(root, &Options{Subject: "list the RFC", Files: []string{bgpFeaturePath}, DryRun: true})

	requireRefusal(t, err, "./le feature check refused what this commit adds:\n"+
		"features/bgp.md adds rfc9999 to its RFCs row, and rfc9999 is not accounted for: "+account.Detail+"\n"+
		"the website would list the RFC for this feature while the published share of proven requirements leaves it out\n"+
		"fix: "+rfc.AccountRepair(account))
}

func TestCreateRefusesASpecTaggedAgainstItsOwner(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "spec-owner-fixture")
	root := placementRepository(t, nil)
	writeCommitFixture(t, root, ownedSpecPath, ownedSpec("bgp", "internal/component/iface/yang", "internal/plugins/iface"))

	_, err := Create(root, &Options{Subject: "a spec in the wrong tile", Files: []string{ownedSpecPath}, DryRun: true})

	requireRefusal(t, err, taggedBGP("internal/component/iface/yang by features/interfaces.md, internal/plugins/iface by features/interfaces.md"))
}

func TestSpecOwnerComparisonNeedsOneAnswer(t *testing.T) {
	root := placementRepository(t, nil)
	cases := []struct {
		name, text string
	}{
		{"its owner's component", ownedSpec("forwarding", "internal/component/iface")},
		{"evidence", ownedSpec("evidence", "internal/component/iface")},
		{"owners in two components", ownedSpec("forwarding", "internal/component/bgp", "internal/component/iface")},
		{"a directory two components name", ownedSpec("vpp", "internal/component/shared")},
		{"a directory nobody owns", ownedSpec("bgp", "internal/component/iface", "internal/core/clock")},
		{"a directory only a broken declaration names", ownedSpec("bgp", "internal/component/lost")},
		{"no declared directory", ownedSpec("bgp")},
		{"a BGP plugin that only the plugin directory's declaration reaches", ownedSpec("bgp", "internal/component/bgp/plugins/gr")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			writeCommitFixture(t, root, ownedSpecPath, test.text)
			if err := specSubsystemRefusal(root, []string{ownedSpecPath}, nil, nil, "HEAD"); err != nil {
				t.Fatalf("the spec was refused:\n%v", err)
			}
		})
	}
}

// TestSpecOwnerComparisonMovesAReleaseSpecOfALaterComponent holds that the fix
// is one another gate accepts: a release spec cannot carry the id of a
// component that comes after the release.
func TestSpecOwnerComparisonMovesAReleaseSpecOfALaterComponent(t *testing.T) {
	const spec = "plan/release/fixes/spec-widget.md"
	root := placementRepository(t, nil)
	writeCommitFixture(t, root, spec, ownedSpec("bgp", "internal/component/vpp"))
	requireRefusal(t, specSubsystemRefusal(root, []string{spec}, nil, nil, "HEAD"),
		spec+" names bgp in its Subsystem row, and every directory it changes belongs to vpp: internal/component/vpp by features/vpp.md\n"+
			"the homepage counts a spec in the component its row names, so this one would count in the wrong tile\n"+
			"fix: move "+spec+" under plan/post-release/, because vpp comes after the first release, "+
			"and write | Subsystem | vpp | in its header table")
}

func TestSpecOwnerComparisonAdmitsWhatTheParentHeld(t *testing.T) {
	const moved = "plan/post-release/engineering/spec-widget.md"
	wrong := ownedSpec("bgp", "internal/component/iface")
	edited := wrong + "\nOne more sentence.\n"
	root := placementRepository(t, map[string]string{ownedSpecPath: wrong})

	writeCommitFixture(t, root, ownedSpecPath, edited)
	if err := specSubsystemRefusal(root, []string{ownedSpecPath}, nil, nil, "HEAD"); err != nil {
		t.Fatalf("an edit of a spec its parent already placed wrongly was refused:\n%v", err)
	}
	writeCommitFixture(t, root, moved, edited)
	if err := specSubsystemRefusal(root, []string{moved}, []string{ownedSpecPath}, nil, "HEAD"); err != nil {
		t.Fatalf("a move of a spec its parent already placed wrongly was refused:\n%v", err)
	}

	writeCommitFixture(t, root, ownedSpecPath, ownedSpec("vpp", "internal/component/iface"))
	err := specSubsystemRefusal(root, []string{ownedSpecPath}, nil, nil, "HEAD")
	if err == nil || !strings.Contains(err.Error(), "names vpp in its Subsystem row") {
		t.Fatalf("a spec retagged to another wrong component was answered: %v", err)
	}
}

// onlyFeatureCheck judges one carried path with the feature check alone, so
// another registered check cannot answer for it.
func onlyFeatureCheck(t *testing.T, root, path string, selection hunks.Selection) error {
	t.Helper()
	checks := slices.DeleteFunc(changecheck.Registered(), func(check changecheck.Check) bool { return check.Name != "feature check" })
	if len(checks) != 1 {
		t.Fatalf("%d checks are named `feature check`, want 1", len(checks))
	}
	return judgeChange(changeOf(root, []string{path}, nil, selection, "HEAD"), checks)
}

// TestFeatureAndOwnerChecksJudgeTheCarriedHunks selects one of two hunks of a
// shared file: with the harmless one the drift stays in the working tree and
// the commit is admitted, and with the drifting one it is refused.
func TestFeatureAndOwnerChecksJudgeTheCarriedHunks(t *testing.T) {
	padding := "// " + strings.ReplaceAll(strings.TrimSpace(hunkPadding), "\n", "\n// ") + "\n"
	specHead := ownedSpec("forwarding", "internal/component/iface") + "\n" + hunkPadding
	absent, err := rfc.AccountFor(func(string) (string, bool, error) { return "", false, nil }, "rfc7600")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, path, head string
		drift            func(string) string
		judge            func(*testing.T, string, string, hunks.Selection) error
		refusal          string
	}{
		{"a new plugin", "internal/plugins/example/example.go", "package example\n\n" + padding,
			func(text string) string {
				return strings.Replace(text, "package example\n", "package example\n\nfunc init() {}\n", 1)
			}, onlyFeatureCheck, undeclaredExample("internal/plugins/example/example.go")},
		{"an added RFC", "features/example.md", featureDeclaration("bgp", "internal/component/bgp", "-"),
			func(text string) string { return strings.Replace(text, "| RFCs | - |", "| RFCs | rfc7600 |", 1) },
			onlyFeatureCheck, "./le feature check refused what this commit adds:\n" +
				"features/example.md adds rfc7600 to its RFCs row, and " + absent.Detail + "\n" +
				"the website links each RFC a feature lists to its summary, and `./le feature check` accepts no RFC without one\n" +
				"fix: remove rfc7600 from the RFCs row of features/example.md and renew its Doc review"},
		{"a retagged spec", ownedSpecPath, specHead,
			func(text string) string {
				return strings.Replace(text, "| Subsystem | forwarding |", "| Subsystem | bgp |", 1)
			},
			func(_ *testing.T, root, path string, selection hunks.Selection) error {
				return specSubsystemRefusal(root, []string{path}, nil, selection, "HEAD")
			}, taggedBGP("internal/component/iface by features/interfaces.md")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			harmless := test.head + "// mine\n"
			both := test.drift(harmless)

			root := placementRepository(t, nil)
			selection := selectFixture(t, root, test.path, test.head, harmless, both)
			if err := test.judge(t, root, test.path, selection); err != nil {
				t.Fatalf("the drift sits outside the carried hunk, yet the commit was refused:\n%v", err)
			}

			root = placementRepository(t, nil)
			selection = selectFixture(t, root, test.path, test.head, test.drift(test.head), both)
			requireRefusal(t, test.judge(t, root, test.path, selection), test.refusal)
		})
	}
}

// TestFeatureAndOwnerChecksAnswerExitThreeOnAnUnreadableParent removes one
// declaration's blob from the object database, so the parent cannot be read.
func TestFeatureAndOwnerChecksAnswerExitThreeOnAnUnreadableParent(t *testing.T) {
	root := placementRepository(t, nil)
	blob := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD:"+bgpFeaturePath))
	if err := os.Remove(filepath.Join(root, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	writeCommitFixture(t, root, examplePluginFile, examplePlugin)
	writeCommitFixture(t, root, ownedSpecPath, ownedSpec("bgp", "internal/component/iface"))

	for name, err := range map[string]error{
		"the feature check":    onlyFeatureCheck(t, root, examplePluginFile, nil),
		"the owner comparison": specSubsystemRefusal(root, []string{ownedSpecPath}, nil, nil, "HEAD"),
	} {
		if err == nil {
			t.Errorf("%s admitted a commit whose parent it could not read", name)
			continue
		}
		if code := exitCodeOf(err); code != 3 {
			t.Errorf("%s: exit code = %d, want 3 (could not run): %v", name, code, err)
		}
		if !strings.Contains(err.Error(), "read the declarations under features at the commit's parent") {
			t.Errorf("%s does not name what it could not read: %v", name, err)
		}
	}
}
