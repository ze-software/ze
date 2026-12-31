package appliance

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: an image carries VPP unless its build file says "vpp": false, and
// the value survives a load and a save.
// PREVENTS: an absent setting read as false, which would ship every existing
// appliance without VPP.
func TestImageCarriesVPPUnlessOptedOut(t *testing.T) {
	for _, tc := range []struct {
		name  string
		image string
		want  bool
	}{
		{"absent", `{"arch":"amd64"}`, true},
		{"true", `{"arch":"amd64","vpp":true}`, true},
		{"false", `{"arch":"amd64","vpp":false}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "appliance.json")
			writeTestFile(t, path, `{"image":`+tc.image+`}`)
			for _, step := range []string{"loaded", "saved and loaded"} {
				cfg, err := LoadConfig(path)
				if err != nil {
					t.Fatalf("%s: %v", step, err)
				}
				if got := cfg.Image.carriesVPP(); got != tc.want {
					t.Errorf("%s: carriesVPP = %v, want %v", step, got, tc.want)
				}
				if err := saveConfig(path, cfg); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// VALIDATES: the image of an appliance that opts out is prepared without
// asking for the bundle, and its instance carries no VPP directory and no
// ZE_FOLDER. The default image of the same fixture carries both.
// PREVENTS: an opt-out that still needs the bundle, or that ships VPP anyway.
func TestOptedOutImageIsPreparedWithoutVPP(t *testing.T) {
	root := writeGokrazyFixture(t)
	archive := filepath.Join(root, VPPBundleArchiveName)
	writeTestFile(t, archive, "bundle")
	asked := 0
	vppBundleReachableFn = func(_, _ string) (VPPBundleEntry, error) {
		asked++
		return VPPBundleEntry{ArchivePath: archive}, nil
	}
	off := false
	for _, tc := range []struct {
		name      string
		vpp       *bool
		wantAsked int
		wantVPP   bool
	}{
		{"default", nil, 1, true},
		{"opted out", &off, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked = 0
			parent, cleanup, err := resolveBuildParentDir(&applianceConfig{Image: ImageConfig{Arch: runtime.GOARCH, VPP: tc.vpp}})
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			if asked != tc.wantAsked {
				t.Errorf("the bundle was asked for %d times, want %d", asked, tc.wantAsked)
			}
			config, err := os.ReadFile(filepath.Join(parent, "ze", "config.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, word := range []string{"ZE_FOLDER", "/usr/lib/ze/vpp"} {
				if got := strings.Contains(string(config), word); got != tc.wantVPP {
					t.Errorf("instance config holds %s = %v, want %v:\n%s", word, got, tc.wantVPP, config)
				}
			}
		})
	}
}

// VALIDATES: with a cold bundle cache, `ze appliance build` of an appliance
// that opts out passes the bundle check and says the image has no VPP.
// PREVENTS: an opt-out the build command itself does not honor. The same cold
// cache without the setting is refused (TestApplianceBuildRefusesMissingBundle).
func TestBuildOfAnOptedOutApplianceNeedsNoBundle(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(repoRoot)
	entries, err := defaultRuntimeKernelEntries(repoRoot, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	writeRuntimeKernelTree(t, entries[0], runtime.GOARCH)

	dir := initTestAppliance(t, "no-vpp", nil)
	path := ConfigPath(dir, "no-vpp")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	cfg.Image.Arch = runtime.GOARCH
	cfg.Image.VPP = &off
	if err := saveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}

	// The build stops at its last step before an image exists, or earlier on
	// a host without e2fsprogs. Both are past the bundle check.
	oldBuild := gokBuildFn
	gokBuildFn = func([]string) error { return errors.New("stopped by the test") }
	t.Cleanup(func() { gokBuildFn = oldBuild })
	printed, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = printed
	t.Cleanup(func() { os.Stdout = oldStdout })
	stderr := captureStderr(t, func() { buildOne("no-vpp") })
	os.Stdout = oldStdout
	if err := printed.Close(); err != nil {
		t.Fatal(err)
	}
	stdout, err := os.ReadFile(printed.Name())
	if err != nil {
		t.Fatal(err)
	}
	if want := noVPPNotice("no-vpp", path); !strings.Contains(string(stdout), want) {
		t.Errorf("the build did not print %q:\n%s", want, stdout)
	}
	if strings.Contains(stderr, "./le build vpp bundle") {
		t.Errorf("the build still asks for the bundle:\n%s", stderr)
	}
}

// VALIDATES: a missing bundle is refused with the command that builds it on the
// last line, and names the setting and the file that build the image without it.
// PREVENTS: an operator who does not want VPP waiting an hour for it.
func TestMissingBundleRefusalNamesTheOptOut(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	_, cold := CachedVPPBundle(seedVPPBundleFixtureRoot(t), archAMD64, "")
	if cold == nil {
		t.Fatal("an empty cache answered a bundle")
	}
	for _, tc := range []struct {
		name string
		err  error
	}{{"cold cache", cold}, {"unreadable input", fs.ErrPermission}} {
		t.Run(tc.name, func(t *testing.T) {
			refusal := missingVPPBundle(tc.err, "lab", "/etc/lab/appliance.json", archAMD64)
			text := refusal.Error()
			for _, want := range []string{"appliance lab cannot be built", `"vpp": false under "image" in /etc/lab/appliance.json`} {
				if !strings.Contains(text, want) {
					t.Errorf("the refusal lacks %q:\n%s", want, text)
				}
			}
			if want := "\nfix: ./le build vpp bundle arch amd64"; !strings.HasSuffix(text, want) {
				t.Errorf("the refusal does not end with %q:\n%s", want, text)
			}
		})
	}
	if refusal := missingVPPBundle(fs.ErrPermission, "lab", "f", archAMD64); !errors.Is(refusal, fs.ErrPermission) {
		t.Error("the refusal lost its cause")
	}
	if _, ok := errors.AsType[*opererr.Error](cold); !ok {
		t.Errorf("a cold cache answered %T, want an operator error", cold)
	}
}

// VALIDATES: the notice of an opted-out build says the image has no VPP, what
// the device does instead, and which setting and file decided it.
func TestNoVPPNoticeNamesTheSettingAndTheFile(t *testing.T) {
	notice := noVPPNotice("lab", "/etc/lab/appliance.json")
	for _, want := range []string{"appliance lab", "this image has no VPP", `"vpp" is false under "image" in /etc/lab/appliance.json`, "Linux kernel only"} {
		if !strings.Contains(notice, want) {
			t.Errorf("the notice lacks %q: %s", want, notice)
		}
	}
}

// VALIDATES: the overlay maps the two files the go:embed lines name onto the
// cache entry, by paths relative to the checkout.
// PREVENTS: a build that embeds nothing because a name drifted.
func TestVPPOverlayMapsTheEmbeddedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "overlay.json")
	entry := VPPBundleEntry{ManifestPath: "/cache/manifest.json", ArchivePath: "/cache/vpp-bundle.tar.zst"}
	if err := WriteVPPOverlay(path, entry); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var overlay struct{ Replace map[string]string }
	if err := json.Unmarshal(body, &overlay); err != nil {
		t.Fatal(err)
	}
	embed, err := os.ReadFile(filepath.Join("..", "component", "vpp", "bundle_embed.go"))
	if err != nil {
		t.Fatal(err)
	}
	if len(overlay.Replace) != 2 {
		t.Fatalf("the overlay replaces %v, want two files", overlay.Replace)
	}
	for name, target := range map[string]string{VPPBundleManifestName: entry.ManifestPath, VPPBundleArchiveName: entry.ArchivePath} {
		if got := overlay.Replace["internal/component/vpp/embedded/"+name]; got != target {
			t.Errorf("%s maps to %q, want %q", name, got, target)
		}
		if !strings.Contains(string(embed), "//go:embed embedded/"+name+"\n") {
			t.Errorf("bundle_embed.go embeds no embedded/%s", name)
		}
	}
	left, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 {
		t.Errorf("the write left %d files, want the overlay alone", len(left))
	}
}
