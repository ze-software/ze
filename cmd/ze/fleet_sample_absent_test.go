// VALIDATES: AC-8 and owner decision -- no default shipped ze build links the
// fleet interface or its sample data source, opting into ze_fleet_ui links the
// fleet interface without the sample, and adding ze_fleet_ui_sample links the
// sample too.
// PREVENTS: the fleet interface or sample data reaching a default shipped ze
// binary, or opt-in ze_fleet_ui builds losing the ability to link the fleet
// interface.
package main

import (
	"slices"
	"testing"
)

const (
	webImport          = "github.com/ze-software/ze/internal/component/web"
	fleetUIImport      = webImport + "/fleetui"
	fleetHistoryImport = fleetUIImport + "/history"
	fleetSampleImport  = fleetUIImport + "/sample"
	// fleetSchemaImport is the directory for the YANG module of the fleet
	// interface. The composition root generator links every schema package into
	// every ze, except one that a file links under a tag no shipped build sets.
	fleetSchemaImport = fleetUIImport + "/yang"
	// fleetSampleRegister is the registration of the sample, the package the
	// hub's tagged import names. It links the sample package itself.
	fleetSampleRegister = fleetSampleImport + "/register"
	fleetUITag          = "ze_fleet_ui"
	fleetSampleTag      = "ze_fleet_ui_sample"
)

// fleetSamplePackages are the two packages no shipped build may link: the
// sample estate and the registration of it as every part.
var fleetSamplePackages = []string{fleetSampleImport, fleetSampleRegister}

// TestShippedZeLinksNoFleetSample lists the dependencies of every shipped
// build flavor and refuses the fleet interface, its schema package, the sample
// package, and the sample registration in each. The flavors are the ones
// TestNormalZeLinksNoInternalLe reads, so a new flavor joins the check without
// an edit here.
//
// At least one flavor must link the web package itself. Without that, the
// listing never reached the hub's web imports, and the absence of the fleet
// packages beside it would prove nothing.
func TestShippedZeLinksNoFleetSample(t *testing.T) {
	root := personalityRepoRoot(t)
	featureTags := personalityFeatureTags(t, root)
	for _, forbidden := range []string{fleetUITag, fleetSampleTag} {
		if slices.Contains(featureTags, forbidden) {
			t.Fatalf("feature-gates.txt declares %s, so every shipped build would set it", forbidden)
		}
	}

	webLinked := false
	for name, tags := range shippedFlavors(t, root) {
		deps := personalityDeps(t, root, slices.Concat(tags, featureTags))
		if slices.Contains(deps, fleetUIImport) {
			t.Errorf("the %s flavor (%v) links the fleet interface package %s", name, tags, fleetUIImport)
		}
		if slices.Contains(deps, fleetHistoryImport) {
			t.Errorf("the %s flavor (%v) links the fleet history package %s", name, tags, fleetHistoryImport)
		}
		if slices.Contains(deps, fleetSchemaImport) {
			t.Errorf("the %s flavor (%v) links the fleet schema package %s, so a default ze accepts the settings of the fleet interface",
				name, tags, fleetSchemaImport)
		}
		for _, sample := range fleetSamplePackages {
			if slices.Contains(deps, sample) {
				t.Errorf("the %s flavor (%v) links the sample package %s", name, tags, sample)
			}
		}
		if slices.Contains(deps, webImport) {
			webLinked = true
		}
	}
	if !webLinked {
		t.Fatalf("no shipped flavor links %s, so the fleet check read nothing", webImport)
	}
}

// TestFleetSampleTagLinksTheSample lists the dependencies of the distro
// flavor with ze_fleet_ui and ze_fleet_ui_sample added, which is a review
// build. TestZemDemoLinksOnlyItsOwnGates (zem_test.go) covers ./zem-demo, the
// review build the root zem-demo script makes, and TestZemLinksOnlyItsOwnGates
// refuses the sample in ./zem, the real manager.
//
// It is the other half of the test above: the tags that no default shipped
// build sets are the ones that link the fleet interface and both sample
// packages, through cmd/ze/hub/register_fleet_ui.go and
// cmd/ze/hub/register_fleet_ui_sample.go, so the listing above could see them.
func TestFleetSampleTagLinksTheSample(t *testing.T) {
	root := personalityRepoRoot(t)
	tags := slices.Concat([]string{"ze_core", "ze_distro", fleetUITag, fleetSampleTag}, personalityFeatureTags(t, root))

	deps := personalityDeps(t, root, tags)
	if !slices.Contains(deps, fleetUIImport) {
		t.Errorf("a build with %s and %s does not link %s", fleetUITag, fleetSampleTag, fleetUIImport)
	}
	if !slices.Contains(deps, fleetSchemaImport) {
		t.Errorf("a build with %s and %s does not link %s, so it refuses the settings of the fleet interface",
			fleetUITag, fleetSampleTag, fleetSchemaImport)
	}
	for _, sample := range fleetSamplePackages {
		if !slices.Contains(deps, sample) {
			t.Errorf("a build with %s and %s does not link %s", fleetUITag, fleetSampleTag, sample)
		}
	}
}

// TestFleetUITagLinksFleetUIWithoutSample lists the dependencies of the distro
// flavor with ze_fleet_ui opted in and without ze_fleet_ui_sample.
//
// VALIDATES: ze_fleet_ui remains an opt-in build tag on ze that links the
// fleet interface without pulling in the sample estate.
// PREVENTS: removing ze_fleet_ui from feature-gates.txt from breaking opt-in
// ze builds or linking sample data when only ze_fleet_ui is enabled.
func TestFleetUITagLinksFleetUIWithoutSample(t *testing.T) {
	root := personalityRepoRoot(t)
	tags := slices.Concat([]string{"ze_core", "ze_distro", fleetUITag}, personalityFeatureTags(t, root))

	deps := personalityDeps(t, root, tags)
	if !slices.Contains(deps, fleetUIImport) {
		t.Errorf("a build with %s does not link %s", fleetUITag, fleetUIImport)
	}
	if !slices.Contains(deps, fleetHistoryImport) {
		t.Errorf("a build with %s does not link %s", fleetUITag, fleetHistoryImport)
	}
	if !slices.Contains(deps, fleetSchemaImport) {
		t.Errorf("a build with %s does not link %s, so it refuses the settings of the fleet interface",
			fleetUITag, fleetSchemaImport)
	}
	for _, sample := range fleetSamplePackages {
		if slices.Contains(deps, sample) {
			t.Errorf("a build with %s alone links the sample package %s", fleetUITag, sample)
		}
	}
}

// TestDefaultBuildHasNoFleetStreamSetting verifies AC-22: every default shipped
// ze build refuses bus hub live-streams because ze-fleet-ui-conf is not linked.
func TestDefaultBuildHasNoFleetStreamSetting(t *testing.T) {
	root := personalityRepoRoot(t)
	featureTags := personalityFeatureTags(t, root)
	for name, tags := range shippedFlavors(t, root) {
		deps := personalityDeps(t, root, slices.Concat(tags, featureTags))
		if slices.Contains(deps, fleetSchemaImport) {
			t.Errorf("default flavor %s links %s and would accept bus hub live-streams", name, fleetSchemaImport)
		}
	}
}
