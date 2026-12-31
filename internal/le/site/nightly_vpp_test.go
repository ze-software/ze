// Design: third_party/unkernel/README.md -- the VPP a nightly carries and the sources it offers
// Related: nightly_publish_test.go -- the bundle fixture and the site layout

package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	buildpreview "github.com/ze-software/ze/internal/le/build/preview"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

const (
	nightlyVPPVersion    = "26.06"
	nightlyVPPSource     = "libx_1.0.orig.tar.xz"
	nightlyVPPSourceBody = "source of an LGPL library"
)

// nightlyVPP is one entry of vpp-sources in ze/build.json.
type nightlyVPP struct {
	Name      string `json:"name"`
	Component string `json:"component"`
	License   string `json:"license"`
}

// nightlyVPPPin is the VPP pin of the bundle fixture. It names one source archive.
func nightlyVPPPin(t *testing.T) []byte {
	t.Helper()
	body, err := json.Marshal(buildrelease.VPPBundlePin{
		Version: nightlyVPPVersion,
		Sources: []buildrelease.VPPPinnedSource{{
			Name: nightlyVPPSource, Component: "libx", License: "LGPL-2.1-only", SHA256: nightlySum([]byte(nightlyVPPSourceBody)),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// VALIDATES: the nightly names the VPP its downloads carry and offers, byte for
// byte, the source of each LGPL library in it.
// PREVENTS: shipping those libraries without their source.
func TestNightlyOffersTheSourceOfItsVPP(t *testing.T) {
	bundle := writeNightlyBundle(t, nightlyHead(t), false)
	site := t.TempDir()
	if output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site); err != nil {
		t.Fatalf("publish-ze: %v\n%s", err, output)
	}
	ze := filepath.Join(site, "ze")
	body, err := os.ReadFile(filepath.Join(ze, nightlyVPPSource)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != nightlyVPPSourceBody {
		t.Errorf("%s holds %q, want the bundle's bytes", nightlyVPPSource, body)
	}
	var build nightlyZeBuild
	nightlyDecode(t, filepath.Join(ze, nightlyBuildJSON), &build)
	if build.VPPVersion != nightlyVPPVersion {
		t.Errorf("build.json names VPP %q, want %s", build.VPPVersion, nightlyVPPVersion)
	}
	if want := []nightlyVPP{{Name: nightlyVPPSource, Component: "libx", License: "LGPL-2.1-only"}}; !slices.Equal(build.VPPSources, want) {
		t.Errorf("build.json offers %v, want %v", build.VPPSources, want)
	}
	page, err := os.ReadFile(filepath.Join(ze, nightlyIndexHTML)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Ze's own VPP " + nightlyVPPVersion, `<a href="` + nightlyVPPSource + `">` + nightlyVPPSource + "</a>: libx, LGPL-2.1-only"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("ze/index.html lacks %q", want)
		}
	}
}

// VALIDATES: publish-ze refuses a bundle whose downloads carry no VPP, that lacks
// a source archive, or that has no lab binary of its own. Each change keeps the
// bundle's checksums valid.
// PREVENTS: a nightly without VPP or its sources, and a lab archive made from the
// binary with VPP, which every visitor of the homepage would download.
func TestNightlyZeRefusesABundleWithoutItsVPPFiles(t *testing.T) {
	find := func(m *buildpreview.Manifest, kind, arch string) *buildpreview.Artifact {
		index := slices.IndexFunc(m.Artifacts, func(a buildpreview.Artifact) bool { return a.Kind == kind && a.Arch == arch })
		return &m.Artifacts[index]
	}
	drop := func(m *buildpreview.Manifest, kind string) {
		m.Artifacts = slices.DeleteFunc(m.Artifacts, func(a buildpreview.Artifact) bool { return a.Kind == kind })
	}
	for name, tc := range map[string]struct {
		change func(m *buildpreview.Manifest)
		want   string
	}{
		"no VPP version": {func(m *buildpreview.Manifest) { m.Source.VPP = nil }, "records no VPP version"},
		"no pin":         {func(m *buildpreview.Manifest) { drop(m, "vpp-pin") }, "does not list one VPP pin"},
		"no source":      {func(m *buildpreview.Manifest) { drop(m, "vpp-source") }, "lacks the VPP source archive " + nightlyVPPSource},
		"no lab binary":  {func(m *buildpreview.Manifest) { drop(m, "lab-binary") }, "file of the kind lab-binary"},
		"another binary in the arm64 archive": {func(m *buildpreview.Manifest) {
			arm64, amd64 := find(m, "archive", "arm64"), find(m, "archive", "amd64")
			arm64.File, arm64.SHA256 = amd64.File, amd64.SHA256
		}, "is not the checked arm64 binary"},
	} {
		t.Run(name, func(t *testing.T) {
			bundle := writeNightlyBundle(t, nightlyHead(t), false)
			var manifest buildpreview.Manifest
			nightlyDecode(t, filepath.Join(bundle.dir, "manifest.json"), &manifest)
			tc.change(&manifest)
			nightlyWriteManifest(t, bundle.dir, manifest)
			site := filepath.Join(t.TempDir(), "site")
			output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site)
			if err == nil {
				t.Fatalf("publish-ze accepted the bundle:\n%s", output)
			}
			if !strings.Contains(output, tc.want) {
				t.Errorf("the refusal lacks %q:\n%s", tc.want, output)
			}
			nightlyRequireNoProject(t, site)
		})
	}
}

// nightlyWriteManifest replaces a bundle's manifest and writes the checksums of
// what it lists.
func nightlyWriteManifest(t *testing.T, dir string, manifest buildpreview.Manifest) {
	t.Helper()
	body, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	nightlyWrite(t, filepath.Join(dir, "manifest.json"), body)
	listed := map[string]bool{}
	var sums strings.Builder
	for _, artifact := range manifest.Artifacts {
		if listed[artifact.File] {
			continue
		}
		listed[artifact.File] = true
		sums.WriteString(artifact.SHA256 + "  " + artifact.File + "\n")
	}
	sums.WriteString(nightlySum(body) + "  manifest.json\n")
	nightlyWrite(t, filepath.Join(dir, nightlyChecksums), []byte(sums.String()))
}
