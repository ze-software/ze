// Design: docs/architecture/testing/ci-format.md -- conditions of a suite that admits its own cases

package runner

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

const webSampleCondition = "needs-build-tag:value=ze_fleet_ui_sample:state=present"

// webAdmission answers an admission over a DUT built with tags.
func webAdmission(tags string) *DUTAdmission {
	return &DUTAdmission{dut: newDUTBuildTags("ze", func(string) (*debug.BuildInfo, error) {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "-tags", Value: tags}}}, nil
	})}
}

// parsedWebCondition answers the record of a case declaring the sample tag.
func parsedWebCondition(t *testing.T) *Record {
	t.Helper()

	record := &Record{}
	handled, err := ParseDUTOption(record, webSampleCondition)
	if !handled || err != nil {
		t.Fatalf("ParseDUTOption(%q) = %v, %v; want handled with no error", webSampleCondition, handled, err)
	}
	return record
}

// TestParseDUTOptionAcceptsADevelopmentTag pins the vocabulary of a suite
// that admits its own cases: a tag outside the manifest that a review build
// names is a condition, not an unknown tag.
func TestParseDUTOptionAcceptsADevelopmentTag(t *testing.T) {
	record := parsedWebCondition(t)

	want := []buildTagRequirement{{name: "ze_fleet_ui_sample", state: buildTagPresent}}
	if !slices.Equal(record.buildTags, want) {
		t.Fatalf("buildTags = %v, want %v", record.buildTags, want)
	}
}

// TestParseDUTOptionRefusesAnUnknownTag pins that a misspelled tag is a parse
// error, never a case skipped forever.
func TestParseDUTOptionRefusesAnUnknownTag(t *testing.T) {
	_, err := ParseDUTOption(&Record{}, "needs-build-tag:value=ze_fleet_ui_sampel:state=present")
	if err == nil || !strings.Contains(err.Error(), "unknown feature build tag") {
		t.Fatalf("err = %v, want the unknown-tag refusal", err)
	}
}

// TestParseResourceOptionStillRefusesADUTCondition pins the adapters with no
// selected DUT: they keep refusing the condition they could not check.
func TestParseResourceOptionStillRefusesADUTCondition(t *testing.T) {
	handled, err := ParseResourceOption(&Record{}, webSampleCondition)
	if !handled || err == nil {
		t.Fatalf("ParseResourceOption = %v, %v; want handled with the selected-DUT refusal", handled, err)
	}
}

// TestDUTAdmissionRunsACaseWhoseTagIsPresent pins the present path: a DUT
// built with the tag through ze.tags runs the case.
func TestDUTAdmissionRunsACaseWhoseTagIsPresent(t *testing.T) {
	reason, err := webAdmission("ze_core,ze_web,ze_fleet_ui_sample").Admit(parsedWebCondition(t))
	if err != nil || reason != "" {
		t.Fatalf("Admit = %q, %v; want the case admitted", reason, err)
	}
}

// TestDUTAdmissionSkipsACaseWhoseTagIsAbsent pins the absent path: the case
// is skipped, and the reason names the tag and how to build with it.
func TestDUTAdmissionSkipsACaseWhoseTagIsAbsent(t *testing.T) {
	reason, err := webAdmission("ze_core,ze_web").Admit(parsedWebCondition(t))
	if err != nil {
		t.Fatalf("Admit error = %v, want a skip reason", err)
	}
	for _, text := range []string{"value=ze_fleet_ui_sample:state=present", "env ze.tags=ze_fleet_ui_sample"} {
		if !strings.Contains(reason, text) {
			t.Fatalf("skip reason %q does not hold %q", reason, text)
		}
	}
}

// TestDUTAdmissionSkipsWithAllMissingPresentTags verifies multi-tag admission
// for cases that require both ze_fleet_ui and ze_fleet_ui_sample.
//
// VALIDATES: when multiple state=present tags are missing, Admit names every
// missing condition and joins all missing tags into env ze.tags=...; when only
// one is missing, it names only that tag; when all are present, it admits.
// PREVENTS: a skip message that tells the operator to pass only the first
// missing tag, forcing repeated rebuilds to discover the rest.
func TestDUTAdmissionSkipsWithAllMissingPresentTags(t *testing.T) {
	record := &Record{}
	for _, option := range []string{
		"needs-build-tag:value=ze_fleet_ui:state=present",
		webSampleCondition,
	} {
		handled, err := ParseDUTOption(record, option)
		if !handled {
			t.Fatalf("ParseDUTOption(%q) handled = false, want true", option)
		}
		if err != nil {
			t.Fatalf("ParseDUTOption(%q) error = %v, want nil", option, err)
		}
	}

	bothMissing, err := webAdmission("ze_core,ze_web").Admit(record)
	if err != nil {
		t.Fatalf("Admit(both missing) error = %v, want skip reason", err)
	}
	for _, text := range []string{
		"value=ze_fleet_ui:state=present",
		"value=ze_fleet_ui_sample:state=present",
		"env ze.tags=ze_fleet_ui,ze_fleet_ui_sample",
	} {
		if !strings.Contains(bothMissing, text) {
			t.Fatalf("both-missing skip reason %q does not hold %q", bothMissing, text)
		}
	}

	sampleMissing, err := webAdmission("ze_core,ze_web,ze_fleet_ui").Admit(record)
	if err != nil {
		t.Fatalf("Admit(sample missing) error = %v, want skip reason", err)
	}
	for _, text := range []string{
		"value=ze_fleet_ui_sample:state=present",
		"env ze.tags=ze_fleet_ui_sample",
	} {
		if !strings.Contains(sampleMissing, text) {
			t.Fatalf("sample-missing skip reason %q does not hold %q", sampleMissing, text)
		}
	}
	if strings.Contains(sampleMissing, "value=ze_fleet_ui:state=present") {
		t.Fatalf("sample-missing skip reason %q unexpectedly names already-present ze_fleet_ui", sampleMissing)
	}

	admitted, err := webAdmission("ze_core,ze_web,ze_fleet_ui,ze_fleet_ui_sample").Admit(record)
	if err != nil {
		t.Fatalf("Admit(both present) error = %v, want nil", err)
	}
	if admitted != "" {
		t.Fatalf("Admit(both present) reason = %q, want empty", admitted)
	}
}

// TestDevelopmentBuildTagsStayOutsideTheManifest compares each development
// tag with its declaration: the file it names constrains its build by the
// tag, and the manifest, which every shipped build sets, does not hold it.
func TestDevelopmentBuildTagsStayOutsideTheManifest(t *testing.T) {
	root, err := repoRootFrom("")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := repofeaturetags.DaemonTags(root)
	if err != nil {
		t.Fatal(err)
	}

	for _, tag := range developmentBuildTags {
		if slices.Contains(manifest, tag.name) {
			t.Errorf("%s is in %s, so every shipped build would set it", tag.name, featureGatesFile)
		}
		source, readErr := os.ReadFile(filepath.Join(root, tag.declaredIn)) //nolint:gosec // a path the table declares, inside the checkout
		if readErr != nil {
			t.Errorf("%s: %v", tag.name, readErr)
			continue
		}
		constraint := regexp.MustCompile(`(?m)^//go:build .*\b` + regexp.QuoteMeta(tag.name) + `\b`)
		if !constraint.Match(source) {
			t.Errorf("%s does not constrain its build by %s", tag.declaredIn, tag.name)
		}
	}
}
