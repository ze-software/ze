// Design: third_party/vpp-patches-v26.06/README.md -- the patched VPP the deployment run boots.
// VALIDATES: `./le build vpp deployment` builds the registered deployment image
// from its own directory, cached per CPU, keeps its immutable identity, and
// releases only the run-owned tag.
package buildvpp

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

func TestVPPDeploymentBuildUsesItsRegisteredImage(t *testing.T) {
	root := t.TempDir()
	builder := &recordingBuilder{}
	report, err := buildDeploymentImage(t.Context(), root, builder)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "third_party", "vpp-patches-v26.06"); builder.build.Context != want {
		t.Fatalf("build context = %q, want %q: must build from third_party/vpp-patches-v26.06", builder.build.Context, want)
	}
	if len(builder.build.BuildArgs) != 0 {
		t.Fatalf("deployment build args = %v, want empty so all plugins build", builder.build.BuildArgs)
	}
	if builder.build.Tag != DeploymentImageName {
		t.Fatalf("build tag = %q, want %q, the tag the deployment run boots", builder.build.Tag, DeploymentImageName)
	}
	if !builder.build.Cache || !builder.build.HostCPUSpecific {
		t.Fatalf("a native-only VPP build must be cached per CPU: %#v", builder.build)
	}
	if report.Image.Reference != "sha256:fixture" {
		t.Fatalf("immutable image identity lost: %#v", report)
	}
	if builder.releases != 1 {
		t.Fatalf("released image %d times, want one", builder.releases)
	}
}

func TestVPPDeploymentBuildFailureIsReported(t *testing.T) {
	want := errors.New("patch rejected a hunk")
	builder := &recordingBuilder{buildError: want}
	if _, err := buildDeploymentImage(t.Context(), t.TempDir(), builder); !errors.Is(err, want) {
		t.Fatalf("build failure = %v, want %v", err, want)
	}
	if builder.releases != 0 {
		t.Fatal("a failed build released an image it never retained")
	}
}

func TestVPPDeploymentVariantBuildsWithout0108(t *testing.T) {
	root := t.TempDir()
	variant, err := parseDeploymentVariant(DeploymentWithout0108Variant)
	if err != nil {
		t.Fatal(err)
	}
	builder := &recordingBuilder{}
	report, err := buildDeploymentImageForVariant(t.Context(), root, variant, builder)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "third_party", "vpp-patches-v26.06"); builder.build.Context != want {
		t.Fatalf("build context = %q, want %q", builder.build.Context, want)
	}
	if want := filepath.Join(root, "third_party", "vpp-patches-v26.06", "Dockerfile"); builder.build.Dockerfile != want {
		t.Fatalf("build Dockerfile = %q, want %q", builder.build.Dockerfile, want)
	}
	if builder.build.Tag != DeploymentWithout0108ImageName {
		t.Fatalf("build tag = %q, want %q", builder.build.Tag, DeploymentWithout0108ImageName)
	}
	if !slices.Equal(builder.build.BuildArgs, []string{"VPP_PROOF_VARIANT=without-0108"}) {
		t.Fatalf("build args = %v, want [VPP_PROOF_VARIANT=without-0108]", builder.build.BuildArgs)
	}
	if !builder.build.Cache || !builder.build.HostCPUSpecific {
		t.Fatalf("without-0108 deployment build must stay cached per CPU: %#v", builder.build)
	}
	if report.ProofVariant != DeploymentWithout0108Variant {
		t.Fatalf("report ProofVariant = %q, want %q", report.ProofVariant, DeploymentWithout0108Variant)
	}
	if report.Image.Tag != DeploymentWithout0108ImageName {
		t.Fatalf("report Image.Tag = %q, want %q", report.Image.Tag, DeploymentWithout0108ImageName)
	}
	if builder.releases != 1 {
		t.Fatalf("released image %d times, want one", builder.releases)
	}
}

func TestVPPDeploymentVariantPreservesBaselineRecipe(t *testing.T) {
	root := t.TempDir()
	builds, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root},
		[]string{DeploymentImageName, DeploymentWithout0108ImageName})
	if err != nil {
		t.Fatal(err)
	}
	if len(builds) != 2 {
		t.Fatalf("resolved %d deployment images, want 2", len(builds))
	}
	if builds[0].Dockerfile != builds[1].Dockerfile {
		t.Fatal("without-0108 deployment uses a different Dockerfile")
	}
	if builds[0].Context != builds[1].Context {
		t.Fatal("without-0108 deployment uses a different context")
	}
	if len(builds[0].BuildArgs) != 0 {
		t.Fatalf("baseline deployment build args = %v, want empty", builds[0].BuildArgs)
	}
}

func TestVPPDeploymentVariantOmissionSelectsBaseline(t *testing.T) {
	for _, value := range []string{"", baselineVariantName} {
		variant, err := parseDeploymentVariant(value)
		if err != nil {
			t.Fatal(err)
		}
		if variant != deploymentBaseline {
			t.Fatalf("deployment variant %q = %v, want baseline", value, variant)
		}
		builder := &recordingBuilder{}
		report, err := buildDeploymentImageForVariant(t.Context(), t.TempDir(), variant, builder)
		if err != nil {
			t.Fatal(err)
		}
		if report.ProofVariant != baselineVariantName {
			t.Fatalf("baseline report ProofVariant = %q, want %q", report.ProofVariant, baselineVariantName)
		}
		if builder.build.Tag != DeploymentImageName {
			t.Fatalf("baseline build tag = %q, want %q", builder.build.Tag, DeploymentImageName)
		}
	}
}

func TestVPPDeploymentVariantRefusesUnknownName(t *testing.T) {
	for _, value := range []string{BundleWithout0107Variant, metadataVariantName, "other"} {
		if _, err := parseDeploymentVariant(value); err == nil {
			t.Fatalf("unknown deployment variant %q was accepted", value)
		}
		if _, err := BuildDeploymentVariant(t.Context(), t.TempDir(), value); err == nil {
			t.Fatalf("BuildDeploymentVariant accepted unknown variant %q", value)
		}
	}
	if _, code := Answer([]string{"deployment", variantKeyword, "other"}); code != 2 {
		t.Fatalf("Answer(deployment variant other) exited %d, want 2", code)
	}
}

func TestVPPDeploymentActionDispatchesVariant(t *testing.T) {
	orig := newImageBuilder
	builder := &recordingBuilder{}
	newImageBuilder = func() imageBuilder { return builder }
	t.Cleanup(func() { newImageBuilder = orig })

	payload, code := Answer([]string{"deployment", variantKeyword, DeploymentWithout0108Variant})
	if code != 0 {
		t.Fatalf("Answer(deployment variant without-0108) exited %d", code)
	}
	report, ok := payload.(DeploymentReport)
	if !ok {
		t.Fatalf("payload = %T, want DeploymentReport", payload)
	}
	if report.Image.Tag != DeploymentWithout0108ImageName {
		t.Fatalf("report Image.Tag = %q, want %q", report.Image.Tag, DeploymentWithout0108ImageName)
	}
	if report.ProofVariant != DeploymentWithout0108Variant {
		t.Fatalf("report ProofVariant = %q, want %q", report.ProofVariant, DeploymentWithout0108Variant)
	}
}
