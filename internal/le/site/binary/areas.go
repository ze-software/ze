// Design: docs/architecture/site-facts.md -- the binary map's areas are data an editor changes
// Related: binarymap.go -- the measurement these areas arrange
package sitebinary

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Areas is one file of areas under website/data/: the names a reader sees for the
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

// libraries names the top-level areas of code Ze did not write, and the bucket
// under standard for compiler-generated code that names no package of its own.
type libraries struct {
	Modules   string `json:"modules"`
	Standard  string `json:"standard"`
	Generated string `json:"generated"`
}

// readAreas reads the areas of one program and refuses a file that would leave a box
// unnamed, give one path to two parts, or have no place for a new package.
func readAreas(website string, of program) (*Areas, error) {
	areasPath := dataDirectory + of.areas
	content, err := os.ReadFile(filepath.Join(website, "data", of.areas)) //nolint:gosec // the command reads its own checkout
	if err != nil {
		return nil, err
	}
	var areas Areas
	if err := json.Unmarshal(content, &areas); err != nil {
		return nil, fmt.Errorf("read %s: %w", areasPath, err)
	}
	if slices.Contains([]string{areas.Libraries.Modules, areas.Libraries.Standard, areas.Libraries.Generated}, "") {
		return nil, fmt.Errorf("%s leaves a name under libraries empty; give modules, standard and generated one each", areasPath)
	}
	if areas.Libraries.Modules == areas.Libraries.Standard {
		return nil, fmt.Errorf("%s gives modules and standard the same name %q; keep them distinct", areasPath, areas.Libraries.Modules)
	}
	claimed := make(map[string]string)
	for _, area := range areas.Areas {
		if area.Name == "" {
			return nil, fmt.Errorf("%s holds an area with no name; give it one", areasPath)
		}
		if area.Name == areas.Libraries.Modules {
			return nil, fmt.Errorf("%s uses %q for both an area and a library area; keep them distinct", areasPath, area.Name)
		}
		if area.Name == areas.Libraries.Standard {
			return nil, fmt.Errorf("%s uses %q for both an area and a library area; keep them distinct", areasPath, area.Name)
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
	if source == generatedFile {
		return []string{a.Libraries.Standard, a.Libraries.Generated}, true, nil
	}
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
		return append([]string{a.Libraries.Standard}, strings.Split(source, "/")...), true, nil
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
	return append([]string{a.Libraries.Modules, strings.TrimPrefix(module, "github.com/")}, files...), true, nil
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
