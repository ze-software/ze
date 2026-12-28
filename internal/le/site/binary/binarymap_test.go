package sitebinary

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

const testAreas = `{
  "areas": [
    {"name": "Routing", "parts": [
      {"name": "BGP", "paths": ["internal/component/bgp"]},
      {"name": "BGP RIB", "paths": ["internal/component/bgp/plugins/rib", "internal/core/rib"]}]},
    {"name": "Core", "parts": [{"name": "Rest", "paths": [""]}]}
  ],
  "libraries": {"modules": "Modules", "standard": "Standard", "generated": "Generated"},
  "excluded": ["internal/test/", "zetest"]
}`

// websiteWith answers a website source directory holding one areas file.
func websiteWith(t *testing.T, areas string) string {
	t.Helper()
	website := t.TempDir()
	if err := os.Mkdir(filepath.Join(website, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(website, "data", "binary-areas.json"), []byte(areas), 0o600); err != nil {
		t.Fatal(err)
	}
	return website
}

// VALIDATES: each source file lands under one named area, the longest path
// wins whatever the entry order, and test code stays out of the map.
func TestPlaceNamesTheAreaOfEachFile(t *testing.T) {
	areas, err := readAreas(websiteWith(t, testAreas), zeProgram)
	if err != nil {
		t.Fatal(err)
	}
	modules := []string{"github.com/a/b", "github.com/a/b/v2", "golang.org/x/net"}
	for source, want := range map[string]string{
		"example.org/ze/internal/component/bgp/reactor/peer.go":    "Routing|BGP|reactor|peer.go",
		"example.org/ze/internal/component/bgp/plugins/rib/rib.go": "Routing|BGP RIB|rib.go",
		"example.org/ze/internal/core/rib/store.go":                "Routing|BGP RIB|core|rib|store.go",
		"example.org/ze/internal/component/ssh/server.go":          "Core|Rest|ssh|server.go",
		"net/http/server.go":                       "Standard|net|http|server.go",
		"github.com/a/b/v2/c/d.go":                 "Modules|a/b/v2|c|d.go",
		"golang.org/x/net/html/parse.go":           "Modules|golang.org/x/net|html|parse.go",
		generatedFile:                              "Standard|Generated",
		"example.org/ze/internal/test/x.go":        "",
		"example.org/ze/cmd/ze/register_zetest.go": "",
	} {
		place, counted, err := areas.place(source, "example.org/ze/", modules)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(place, "|"); got != want || counted != (want != "") {
			t.Errorf("%s is placed at %q (counted %v), want %q", source, got, counted, want)
		}
	}
	if _, _, err := areas.place("example.net/unknown/x.go", "example.org/ze/", modules); err == nil {
		t.Error("code of a module the build record does not name was accepted")
	}
}

// VALIDATES: an areas file that would leave code with no box, or two boxes for
// one path, is refused.
func TestReadAreasRefusesAnUnusableFile(t *testing.T) {
	for name, change := range map[string][2]string{
		"no part takes the rest":  {`[""]`, `["cmd/"]`},
		"one path in two parts":   {`"internal/core/rib"`, `"internal/component/bgp"`},
		"a part with no name":     {`"BGP RIB"`, `""`},
		"an unnamed library box":  {`"Modules"`, `""`},
		"an unnamed generated":    {`"Generated"`, `""`},
		"same modules & standard": {`"Standard"`, `"Modules"`},
		"area collides with lib":  {`"Routing"`, `"Modules"`},
	} {
		if !strings.Contains(testAreas, change[0]) {
			t.Fatalf("%s: the fixture does not hold %s", name, change[0])
		}
		if _, err := readAreas(websiteWith(t, strings.Replace(testAreas, change[0], change[1], 1)), zeProgram); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// VALIDATES: the committed areas files are ones the command accepts.
func TestTheCommittedAreasAreUsable(t *testing.T) {
	for _, of := range []program{zeProgram, leProgram} {
		if _, err := readAreas(filepath.Join("..", "..", "..", "..", "website"), of); err != nil {
			t.Fatalf("%s: %v", of.name, err)
		}
	}
}

// VALIDATES: a function is counted under its own package, not under one named
// in a type argument, and code naming no package answers empty.
func TestPackageOfReadsTheLongestKnownPackage(t *testing.T) {
	packages := map[string]bool{"a.org/x": true, "a.org/x/y": true, "gopkg.in/yaml.v3": true, "b.org/z": true}
	for name, want := range map[string]string{
		"a.org/x/y.(*T).Run.func1":     "a.org/x/y",
		"a.org/x.Map[b.org/z.Key]":     "a.org/x",
		"gopkg.in/yaml%2ev3.Unmarshal": "gopkg.in/yaml.v3",
		"type:.eq.a.org/x.T":           "a.org/x",
		"type:.eq.[4]a.org/x.T":        "a.org/x",
		"type:.eq.*[]a.org/x.T":        "a.org/x",
		"main.main":                    "main",
		"type:.eq.struct { F int }":    "",
		"type:.eq.M1K7SM1K7S":          "",
	} {
		if got := packageOf(name, packages); got != want {
			t.Errorf("%s belongs to %q, want %q", name, got, want)
		}
	}
}

// VALIDATES: the map orders parts by size, skips a level that holds a single
// directory, loses no code doing either, and reads back as written.
func TestTheMapKeepsEverySizeThroughTheFile(t *testing.T) {
	inside := &Node{Name: "dir"}
	inside.add([]string{"only", "small.go"}, 10)
	inside.add([]string{"only", "large.go"}, 30)
	inside.add([]string{"only", "small.go"}, 5)
	inside.join()
	inside.order()
	var names []string
	for _, part := range inside.Parts {
		names = append(names, part.Name)
	}
	if inside.Name != "dir/only" || !slices.Equal(names, []string{"large.go", "small.go"}) {
		t.Errorf("the box is %q holding %v", inside.Name, names)
	}
	website := websiteWith(t, testAreas)
	if err := write(website, LeDataFile, &File{OS: "linux", Tree: inside}); err != nil {
		t.Fatal(err)
	}
	file, err := Read(website, LeDataFile)
	if err != nil {
		t.Fatal(err)
	}
	if file.Tree.Total() != 45 || file.Tree.Files() != 2 {
		t.Errorf("the file holds %d octets in %d files, want 45 in 2", file.Tree.Total(), file.Tree.Files())
	}
}

// VALIDATES: the build tags alone tell le from Ze, and a le that links all of Ze
// or one named zone is refused.
func TestProgramOfReadsTheBuildTags(t *testing.T) {
	for tags, want := range map[string]program{"ze_core,ze_bgp": zeProgram, "ze_le,zone_scoped,ze_bgp": leProgram, "ze_legacy": zeProgram,
		"ze_le,ze_bgp": {}, "ze_le,zone_scoped,zone_ze": {}} {
		info := debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "-tags", Value: tags}}}
		got, err := programOf(&info)
		if got != want {
			t.Errorf("tags %q describe %q, want %q", tags, got.name, want.name)
		}
		if refused := err != nil; refused != (want == program{}) {
			t.Errorf("tags %q answered the error %v", tags, err)
		}
	}
}

// VALIDATES: a binary that is not a Linux Ze built from a commit is refused
// and leaves the committed map alone. A test binary records no commit.
func TestUpdateRefusesABinaryItCannotDescribe(t *testing.T) {
	website := websiteWith(t, testAreas)
	committed := filepath.Join(website, "data", DataFile)
	if err := os.WriteFile(committed, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, binary := range []string{self, filepath.Join(website, "data", "binary-areas.json")} {
		if _, err := update(website, binary); err == nil {
			t.Errorf("%s was accepted", binary)
		}
	}
	if content, err := os.ReadFile(committed); err != nil || string(content) != "kept" {
		t.Errorf("a refused update changed the committed map to %q (%v)", content, err)
	}
}
