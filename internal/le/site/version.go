// Design: website/AI.md -- documentation is published under the development version.
// Related: producer.go records the public routes and catalog.go writes the pages.
package site

import (
	"regexp"
	"strings"
)

const (
	releaseRoot         = "release"
	documentationBranch = "master"
	documentationPrefix = "/" + releaseRoot + "/" + documentationBranch
)

// versionRoute maps a site-rooted logical URL path to its public path. The
// technical contributor guides move with the product. Project information
// and instructions for joining the project keep their global URLs.
func versionRoute(route string) string {
	logical := logicalRoute(route)
	path, rooted := strings.CutPrefix(logical, "/")
	if !rooted {
		return route
	}
	family, rest, _ := strings.Cut(path, "/")
	switch family {
	case "docs", "guides", featuresDirectory, "reference", "compare", "use-cases",
		architectureDirectory, "developers", "labs", "demos", "quality", performanceDirectory, "faq":
		return documentationPrefix + logical
	case "contribute":
		guide, _, _ := strings.Cut(rest, "/")
		switch guide {
		case "developer-setup", "documentation-testing", "rfc-implementation-guide", "testing":
			return documentationPrefix + logical
		}
	}
	return route
}

// logicalRoute gives the path used in the source manifests and navigation.
// The first preview used /master/ without the release directory.
func logicalRoute(route string) string {
	if logical, ok := strings.CutPrefix(route, documentationPrefix+"/"); ok {
		return "/" + logical
	}
	if logical, ok := strings.CutPrefix(route, "/"+documentationBranch+"/"); ok {
		return "/" + logical
	}
	return route
}

// versionPath applies the same rule to artifact-relative file names.
func versionPath(name string) string {
	return strings.TrimPrefix(versionRoute("/"+name), "/")
}

// A release directory is a snapshot of its own build. A later build must
// leave every file under it as published, publication stamps included.
//
// The stylesheet, scripts, menu and data shared by all pages are outside the
// snapshot. They stay at the site root and follow the latest build. On a
// release page site.js keeps the menu's documentation links in that release
// and leaves the printed site figures alone.
var releaseDirectory = regexp.MustCompile("^" + releaseRoot + `/\d{2}\.\d{2}\.\d{2}$`)

func isReleaseDirectory(name string) bool {
	return releaseDirectory.MatchString(name)
}

// isReleasePath accepts either a public route or an artifact-relative path.
func isReleasePath(name string) bool {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(name, "/"), releaseRoot+"/")
	if !ok {
		return false
	}
	version, _, _ := strings.Cut(rest, "/")
	return isReleaseDirectory(releaseRoot + "/" + version)
}
