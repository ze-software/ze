// Design: docs/architecture/site-facts.md -- the binary map's areas are data an editor changes
// Related: binarymap.go -- the measurement these areas arrange
package sitebinary

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// areasPath names the areas of the map.
const areasPath = "website/data/binary-areas.json"

// Areas is website/data/binary-areas.json: the names a reader sees for the
// first two levels of the map. Below them the map shows the source tree.
type Areas struct {
	Areas     []area    `json:"areas"`
	Libraries libraries `json:"libraries"`
	// Excluded are pieces of a path. A file whose path holds one is left out of
	// the map: test code a development build links and a shipped Ze does not.
	Excluded []string `json:"excluded"`
}

type area struct {
	Name  string `json:"name"`
	Parts []part `json:"parts"`
}

// part is one feature. Paths are prefixes from the repository root, and the
// longest prefix of any part that matches a file takes it, so the order of the
// entries decides nothing. The first path is the part's own directory, which
// the map does not repeat inside the part.
type part struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// libraries names the area of the code Ze did not write.
type libraries struct {
	Name     string `json:"name"`
	Modules  string `json:"modules"`
	Standard string `json:"standard"`
}

// readAreas reads the areas and refuses a file that would leave a box
// unnamed, give one path to two parts, or have no place for a new package.
func readAreas(website string) (*Areas, error) {
	content, err := os.ReadFile(filepath.Join(website, "data", filepath.Base(areasPath))) //nolint:gosec // the command reads its own checkout
	if err != nil {
		return nil, err
	}
	var areas Areas
	if err := json.Unmarshal(content, &areas); err != nil {
		return nil, fmt.Errorf("read %s: %w", areasPath, err)
	}
	for _, name := range []string{areas.Libraries.Name, areas.Libraries.Modules, areas.Libraries.Standard} {
		if name == "" {
			return nil, fmt.Errorf("%s leaves a name under libraries empty; give name, modules and standard one each", areasPath)
		}
	}
	claimed := make(map[string]string)
	for _, area := range areas.Areas {
		if area.Name == "" {
			return nil, fmt.Errorf("%s holds an area with no name; give it one", areasPath)
		}
		for _, part := range area.Parts {
			if part.Name == "" {
				return nil, fmt.Errorf("%s holds a part of %q with no name; give it one", areasPath, area.Name)
			}
			if len(part.Paths) == 0 {
				return nil, fmt.Errorf("%s gives the part %q no path; name its directories", areasPath, part.Name)
			}
			for _, prefix := range part.Paths {
				if other, taken := claimed[prefix]; taken {
					return nil, fmt.Errorf("%s gives the path %q to both %q and %q; keep one", areasPath, prefix, other, part.Name)
				}
				claimed[prefix] = part.Name
			}
		}
	}
	if _, everything := claimed[""]; !everything {
		return nil, fmt.Errorf("%s has no part with the path \"\", which takes the code no other part names; add one", areasPath)
	}
	return &areas, nil
}

// place answers where one source file sits in the map, box by box, and false
// for a file the map leaves out. own is the import path prefix of Ze's code.
func (a *Areas) place(source, own string, modules []string) (where []string, counted bool, err error) {
	if inside, ours := strings.CutPrefix(source, own); ours {
		for _, piece := range a.Excluded {
			if strings.Contains(inside, piece) {
				return nil, false, nil
			}
		}
		return a.placeOwn(inside), true, nil
	}
	first, _, _ := strings.Cut(source, "/")
	if !strings.Contains(first, ".") { // only a module path starts with a domain name
		return append([]string{a.Libraries.Name, a.Libraries.Standard}, strings.Split(source, "/")...), true, nil
	}
	module := ""
	for _, candidate := range modules {
		if len(candidate) > len(module) && strings.HasPrefix(source, candidate+"/") {
			module = candidate
		}
	}
	if module == "" {
		return nil, false, fmt.Errorf("the binary holds code of %s, and its build record names no module for it", source)
	}
	files := strings.Split(source[len(module)+1:], "/")
	return append([]string{a.Libraries.Name, a.Libraries.Modules, strings.TrimPrefix(module, "github.com/")}, files...), true, nil
}

// placeOwn places one of Ze's own files under the part with the longest
// matching path. readAreas proved that a part takes the empty path, so every
// file has one.
func (a *Areas) placeOwn(inside string) []string {
	areaName, partName, home, longest := "", "", "", -1
	for _, area := range a.Areas {
		for _, part := range area.Parts {
			for _, prefix := range part.Paths {
				if len(prefix) > longest && strings.HasPrefix(inside, prefix) {
					areaName, partName, home, longest = area.Name, part.Name, part.Paths[0], len(prefix)
				}
			}
		}
	}
	rest, isHome := strings.CutPrefix(inside, home+"/")
	if !isHome {
		rest = strings.TrimPrefix(inside, "internal/")
		rest = strings.TrimPrefix(rest, "component/")
		rest = strings.TrimPrefix(rest, "plugins/")
	}
	return append([]string{areaName, partName}, strings.Split(rest, "/")...)
}
