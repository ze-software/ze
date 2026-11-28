// Design: docs/contributing/feature-maturity.md -- matching the recorded case's build.
// Related: ../test/functional/binaries.go -- the host and guest functional binary sets.
package feature

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
	testqemu "github.com/ze-software/ze/internal/le/test/qemu"
	testrunner "github.com/ze-software/ze/internal/test/runner"
)

// ciPlacement holds the differences from this run's normal daemon build.
type ciPlacement struct {
	guest           bool
	enable, disable []string
}

func placeFeatureCI(tc gotoolchain.Toolchain) func(string) (ciPlacement, error) {
	tags := slices.Concat(tc.Features, tc.ExtraTags)
	return func(file string) (ciPlacement, error) {
		record, err := testrunner.ParseCIFile(file)
		if err != nil {
			return ciPlacement{}, err
		}
		enable, disable := record.DUTTagChanges(tags)
		return ciPlacement{guest: record.NeedsGuest(), enable: enable, disable: disable}, nil
	}
}

type variantKey struct {
	arch, enable, disable string
}

// caseSet reuses the normal build whenever it meets the case's declarations.
// Effective tag changes are sorted by the parser, so cases with extra satisfied
// requirements share the same variant, independent of declaration order.
func (r *repoRunner) caseSet(plan ciPlacement, base testfunctional.BinarySet, guestParent, arch string) (testfunctional.BinarySet, error) {
	if len(plan.enable) == 0 && len(plan.disable) == 0 {
		return base, nil
	}
	key := variantKey{arch: arch, enable: strings.Join(plan.enable, " "), disable: strings.Join(plan.disable, " ")}
	if set, ok := r.variants[key]; ok {
		return set, nil
	}
	tc := r.toolchain
	omit := func(tag string) bool { return slices.Contains(plan.disable, tag) }
	tc.Features = slices.DeleteFunc(slices.Clone(tc.Features), omit)
	tc.ExtraTags = slices.DeleteFunc(slices.Clone(tc.ExtraTags), omit)
	tc.ExtraTags = append(tc.ExtraTags, plan.enable...)
	set, err := r.buildVariant(tc, guestParent, arch)
	if err != nil {
		return testfunctional.BinarySet{}, fmt.Errorf("build functional binaries with tags added %v and omitted %v: %w", plan.enable, plan.disable, err)
	}
	if r.variants == nil {
		r.variants = make(map[variantKey]testfunctional.BinarySet)
	}
	r.variants[key] = set
	return set, nil
}

// guestSet retains the guest le, image and kernel built for the run. Only
// the daemon set changes for a case with different build requirements.
func (r *repoRunner) guestSet(plan ciPlacement) (*guestBuild, string, error) {
	build, err := r.guestReady()
	if err != nil {
		return nil, "", err
	}
	base := testfunctional.BinarySet{Dir: filepath.Join(r.tree, build.binaries)}
	set, err := r.caseSet(plan, base, filepath.Dir(base.Dir), testqemu.GuestArch())
	if err != nil {
		return nil, "", err
	}
	rel, err := filepath.Rel(r.tree, set.Dir)
	if err != nil {
		return nil, "", err
	}
	return build, rel, nil
}
