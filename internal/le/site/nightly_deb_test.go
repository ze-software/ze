// Design: third_party/unkernel/README.md -- publish the nightly site
// Related: nightly_publish_test.go -- the archive-only preview and publication checks

package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildpreview "github.com/ze-software/ze/internal/le/build/preview"
)

// nightlyAddDebs extends the original archive-only preview with the indicated
// packages. The publisher copies the checked bytes without unpacking them.
func nightlyAddDebs(t *testing.T, bundle nightlyBundle, arches ...string) {
	t.Helper()
	var manifest buildpreview.Manifest
	nightlyDecode(t, filepath.Join(bundle.dir, "manifest.json"), &manifest)
	for _, arch := range arches {
		name := strings.TrimSuffix(bundle.archives[arch], ".tar.gz") + ".deb"
		data := []byte("package for " + arch)
		nightlyWrite(t, filepath.Join(bundle.dir, name), data)
		manifest.Artifacts = append(manifest.Artifacts, buildpreview.Artifact{
			File: name, Kind: "deb", OS: "linux", Arch: arch, SHA256: nightlySum(data),
		})
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	nightlyWrite(t, filepath.Join(bundle.dir, "manifest.json"), body)
	var sums strings.Builder
	for _, artifact := range manifest.Artifacts {
		sums.WriteString(artifact.SHA256)
		sums.WriteString("  ")
		sums.WriteString(artifact.File)
		sums.WriteByte('\n')
	}
	sums.WriteString(nightlySum(body))
	sums.WriteString("  manifest.json\n")
	nightlyWrite(t, filepath.Join(bundle.dir, nightlyChecksums), []byte(sums.String()))
}

// VALIDATES: both Debian packages retain their checked bytes, appear beside
// their archives on both pages and have verification and installation steps.
// PREVENTS: a package published under the wrong architecture or left unlinked.
func TestNightlyDebDownloads(t *testing.T) {
	bundle := writeNightlyBundle(t, nightlyHead(t), false)
	nightlyAddDebs(t, bundle, "amd64", "arm64")
	site := t.TempDir()
	if output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site); err != nil {
		t.Fatalf("publish-ze: %v\n%s", err, output)
	}
	if output, err := nightlyRun(t, nil, "index", site); err != nil {
		t.Fatalf("index: %v\n%s", err, output)
	}
	ze := filepath.Join(site, "ze")
	nightlyCheckSums(t, ze)
	var build nightlyZeBuild
	nightlyDecode(t, filepath.Join(ze, nightlyBuildJSON), &build)
	nightlyCheckEntries(t, ze, build.Files, []string{"ze-linux-amd64.tar.gz", "ze-linux-amd64.deb",
		"ze-linux-arm64.tar.gz", "ze-linux-arm64.deb", nightlyLabArchive, "ze-lab-configs.tar.gz", "preview-manifest.json", nightlyVPPSource})
	for dir, prefix := range map[string]string{site: "ze/", ze: ""} {
		data, err := os.ReadFile(filepath.Join(dir, nightlyIndexHTML)) //nolint:gosec // test output
		if err != nil {
			t.Fatal(err)
		}
		page := string(data)
		nightlyCheckWebsiteDesign(t, dir, page)
		for _, arch := range []string{"amd64", "arm64"} {
			name := "ze-linux-" + arch + ".deb"
			_, rest, _ := strings.Cut(page, `id="download-`+arch+`">`)
			card, _, _ := strings.Cut(rest, "</article>")
			for _, want := range []string{`href="` + prefix + name + `" download>`, "0.01 MB (17 bytes)",
				nightlySum([]byte("package for " + arch)), "ze-linux-" + arch + ".tar.gz"} {
				if !strings.Contains(card, want) {
					t.Errorf("%s download card for %s lacks %q", dir, arch, want)
				}
			}
			if dir == ze {
				_, steps, _ := strings.Cut(page, "/ze/"+name)
				steps, _, _ = strings.Cut(steps, "</code></pre>")
				if !strings.Contains(steps, "sha256sum --check") || !strings.Contains(steps, "sudo apt install ./"+name) {
					t.Errorf("missing verification and installation steps for %s: %s", name, steps)
				}
			}
		}
	}
}

// VALIDATES: the publisher checks both packages whenever a preview carries them.
// PREVENTS: silently shipping only one package or a damaged download.
func TestNightlyDebRefusesIncompleteOrChangedPackages(t *testing.T) {
	bundle := writeNightlyBundle(t, nightlyHead(t), false)
	nightlyAddDebs(t, bundle, "amd64")
	refuse := func() {
		t.Helper()
		site := t.TempDir()
		output, err := nightlyRun(t, nil, "publish-ze", bundle.dir, site)
		if err == nil || !strings.Contains(output, "is not a checked bundle") || len(nightlyFiles(t, site)) != 0 {
			t.Fatalf("expected refusal before publishing: %v\n%s", err, output)
		}
	}
	refuse()
	nightlyAddDebs(t, bundle, "arm64")
	name := strings.TrimSuffix(bundle.archives["arm64"], ".tar.gz") + ".deb"
	nightlyWrite(t, filepath.Join(bundle.dir, name), []byte("changed"))
	refuse()
}

// VALIDATES: the root index uses the older Ze project's actual downloads
// when a lab-only publication carries forward an archive-only build.
// PREVENTS: package links that return 404 until the next Ze build.
func TestNightlyDebCarryForward(t *testing.T) {
	site := t.TempDir()
	build := nightlyZeBuild{
		Project: "ze", Version: "nightly-26.51.30", Commit: strings.Repeat("1", 40), BuildDate: "2026-12-16T01:02:03Z",
		Files: []nightlyFile{
			{Name: "ze-linux-amd64.tar.gz", Bytes: 15000, SHA256: strings.Repeat("a", 64)},
			{Name: "ze-linux-arm64.tar.gz", Bytes: 12000, SHA256: strings.Repeat("b", 64)},
		},
	}
	body, err := json.Marshal(build)
	if err != nil {
		t.Fatal(err)
	}
	nightlyWrite(t, filepath.Join(site, "ze", nightlyBuildJSON), body)
	if output, err := nightlyRun(t, nil, "index", site); err != nil {
		t.Fatalf("index: %v\n%s", err, output)
	}
	data, err := os.ReadFile(filepath.Join(site, nightlyIndexHTML)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	for _, file := range build.Files {
		if !strings.Contains(page, `href="ze/`+file.Name+`"`) {
			t.Errorf("index.html omits the carried-forward %s", file.Name)
		}
	}
	if strings.Contains(page, ".deb") {
		t.Error("index.html advertises Debian packages for a carried-forward build that only lists archives")
	}
}
