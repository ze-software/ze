package main

import (
	"slices"
	"testing"
)

const memlibImport = "github.com/ze-software/ze/internal/core/programbundle/memlib"

// bundleTag is the tag of a build that carries a program to start from memory.
const bundleTag = "ze_vpp_runtime"

// VALIDATES: AC-20: a Linux ze built without VPP does not link the package that
// embeds the memory library, and it compiles with CGO_ENABLED=0.
// PREVENTS: a ze that carries a library it never loads.
func TestBuildWithoutVPPLinksNoLibrary(t *testing.T) {
	// The library is embedded in Linux builds alone, so another host asks for one.
	t.Setenv("GOOS", "linux")
	root := personalityRepoRoot(t)
	featureTags := personalityFeatureTags(t, root)
	for name, tags := range shippedFlavors(t, root) {
		if slices.Contains(tags, bundleTag) {
			continue
		}
		t.Run(name, func(t *testing.T) {
			if slices.Contains(personalityDeps(t, root, slices.Concat(tags, featureTags)), memlibImport) {
				t.Errorf("the %s flavor (%v) links %s", name, tags, memlibImport)
			}
		})
	}
}
