// Design: docs/contributing/patching-the-standard-library.md -- tests carried by vendor patches
// Related: pkg.go -- host race and vet commands

package testunit

import (
	"context"
	"errors"
	"fmt"
	"go/build"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// vendorPatchPackages selects only tests Ze carries. Go drops upstream tests
// when vendoring and skips vendor in the tree suite. A tracked test can be
// platform-specific, so apply the host group's build constraints before naming
// a package. Never give Go an empty list, which would test the checkout root.
func vendorPatchPackages(tc gotoolchain.Toolchain, vet bool) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "ls-files", "-z", "--", "vendor/*_test.go")
	cmd.Dir = tc.Root
	listed, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list tracked vendor tests: %w", err)
	}
	target := build.Default
	target.CgoEnabled = true
	target.BuildTags = strings.Fields(tc.TestTags())
	if !vet {
		target.BuildTags = append(target.BuildTags, "race")
	}
	var packages []string
	for file := range strings.SplitSeq(string(listed), "\x00") {
		if file == "" {
			continue
		}
		dir := path.Dir(file)
		if strings.Contains(dir, "...") {
			return nil, fmt.Errorf("vendor test directory %q would expand as a Go package pattern", dir)
		}
		match, err := target.MatchFile(filepath.Join(tc.Root, filepath.FromSlash(dir)), path.Base(file))
		if err != nil {
			return nil, fmt.Errorf("check build constraints for %s: %w", file, err)
		}
		if match {
			packages = append(packages, "./"+dir+"/")
		}
	}
	if len(packages) == 0 {
		return nil, errors.New("no tracked vendor test matches this build")
	}
	slices.Sort(packages)
	return slices.Compact(packages), nil
}
