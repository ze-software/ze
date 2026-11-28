// Design: docs/contributing/feature-maturity.md -- matching the recorded case's build.
package feature

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
)

// TestFeatureRunChoosesDUTFromCaseBuildTags drives the real case parser and
// feature runner. Only the build and the final suite executable are stand-ins.
// VALIDATES: two absent-VPP cases share one correctly tagged daemon; the
// present-VPP case still runs with the original binary after the first case.
func TestFeatureRunChoosesDUTFromCaseBuildTags(t *testing.T) {
	tc := repoToolchain(t)
	repo, err := filepath.Abs(tc.Root)
	if err != nil {
		t.Fatal(err)
	}
	// Even a tag supplied a second time through ZE_TAGS must be omitted.
	tc.ExtraTags = append(slices.Clone(tc.ExtraTags), "ze_vpp")
	place := placeFeatureCI(tc)
	for _, guest := range []bool{false, true} {
		name := "host"
		if guest {
			name = "guest"
		}
		t.Run(name, func(t *testing.T) {
			tree := t.TempDir()
			base := echoSet(t)
			variant := testfunctional.BinarySet{Dir: filepath.Join(tree, "variant", "bin")}
			if err := os.MkdirAll(variant.Dir, 0o750); err != nil {
				t.Fatal(err)
			}
			// Host suites show their actual ZE_BIN; a guest invocation also
			// prints the docker-lab command with its own guest ZE_BIN.
			script := []byte("#!/bin/sh\necho \"child-ze=$ZE_BIN\"\necho \"$*\"\n")
			for _, dir := range []string{base.Dir, variant.Dir} {
				if err := os.WriteFile(filepath.Join(dir, testfunctional.LE), script, 0o700); err != nil { //nolint:gosec // test command
					t.Fatal(err)
				}
			}
			builds := 0
			r := &repoRunner{tree: tree, toolchain: tc, prepared: true, set: base,
				guestSteps: fakeGuestSteps(t, tree, &guestBuilds{}),
				placeCI: func(file string) (ciPlacement, error) {
					rel, err := filepath.Rel(tree, file)
					if err != nil {
						return ciPlacement{}, err
					}
					plan, err := place(filepath.Join(repo, rel))
					plan.guest = guest // Exercise both routes on any host.
					return plan, err
				},
				buildVariant: func(build gotoolchain.Toolchain, _, arch string) (testfunctional.BinarySet, error) {
					builds++
					tags := slices.Concat(build.Features, build.ExtraTags)
					if slices.Contains(tags, "ze_vpp") || !slices.Contains(tags, "ze_l2tp") || !slices.Contains(tags, "ze_grpc") {
						t.Fatalf("wrong daemon tags: %v", tags)
					}
					if (arch != "") != guest {
						t.Fatalf("guest=%v built for architecture %q", guest, arch)
					}
					return variant, nil
				},
			}
			for _, file := range []string{
				"test/parse/pppoe-vpp-backend-refused.ci",
				"test/parse/pppoe-vpp-enabled-required.ci",
				"test/reload/pppoe-vpp-backend-reload-refused.ci",
			} {
				seen, err := r.run(file)
				if err != nil {
					t.Fatal(err)
				}
				dir := variant.Dir
				fullBuild := strings.HasSuffix(file, "enabled-required.ci")
				if fullBuild {
					dir = base.Dir
				}
				needle := "child-ze=" + filepath.Join(dir, "ze") + "\n"
				if guest {
					guestDir := "variant/bin"
					if fullBuild {
						guestDir = filepath.ToSlash(r.guest.binaries)
					}
					needle = "ZE_BIN=" + guestDir + "/ze "
				}
				if !seen.exited || !strings.Contains(seen.output, needle) {
					t.Fatalf("%s: want %q in command output: %s", file, needle, seen.output)
				}
			}
			if builds != 1 {
				t.Fatalf("built %d variants, want one shared by both absent-VPP cases", builds)
			}
		})
	}
}

// TestFeatureRunRefusesUnbuildableDUTVariant proves a failed build of a
// required variant cannot run the test on the default daemon or populate
// the cache with a set that was never built.
func TestFeatureRunRefusesUnbuildableDUTVariant(t *testing.T) {
	failure := errors.New("test daemon failed to build")
	tc := gotoolchain.Toolchain{Features: []string{"ze_l2tp", "ze_vpp"}, ExtraTags: []string{"ze_vpp"}}
	base := testfunctional.BinarySet{Dir: t.TempDir()}
	r := &repoRunner{set: base, toolchain: tc,
		buildVariant: func(got gotoolchain.Toolchain, _, _ string) (testfunctional.BinarySet, error) {
			if !slices.Equal(got.Features, []string{"ze_l2tp"}) || !slices.Equal(got.ExtraTags, []string{"ze_fleet_ui_sample"}) {
				t.Fatalf("unexpected feature and extra tags: %v, %v", got.Features, got.ExtraTags)
			}
			return testfunctional.BinarySet{}, failure
		},
	}
	plan := ciPlacement{enable: []string{"ze_fleet_ui_sample"}, disable: []string{"ze_vpp"}}
	set, err := r.caseSet(plan, base, "", "")
	if !errors.Is(err, failure) || set.Dir != "" || len(r.variants) != 0 {
		t.Fatalf("failed build returned set %v, error %v and %d cached sets", set, err, len(r.variants))
	}
	if !slices.Contains(tc.Features, "ze_vpp") || !slices.Contains(tc.ExtraTags, "ze_vpp") {
		t.Fatalf("variant build changed the base tags: %v, %v", tc.Features, tc.ExtraTags)
	}
}
