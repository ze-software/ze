// Design: docs/research/vpp-deployment-reference.md -- one pinned VPP release across patches, bindings and builds.
package buildvpp

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	pinnedVPPCommit = "c3200b88dc46bd380f00a49ca3392a102cc1980b"
	pinnedVPPSHA256 = "ee226ca1336c69ebe8b1e14535bd09bcab3ab46fbf341a69fa57e16d340af305"
)

// TestOneVPPPin proves that Ze builds, patches, reference sources, and Go
// bindings all pin the single VPP v26.06 release.
func TestOneVPPPin(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	patchDir := assertSinglePatchDirectory(t, root)
	assertOneSourcePinAcrossActions(t, root, patchDir)
	assertExpectedPatchSeries(t, patchDir)
	assertBindingHeaders(t, filepath.Join(root, "vendor", "go.fd.io", "govpp", "binapi"),
		"VPP:              26.06-release", "25.10")
	assertBindingHeaders(t, filepath.Join(root, filepath.FromSlash(apiOutputRoot)),
		pinnedVPPCommit+"-pppoe-patched", "25.10")
	assertLinuxCPReferencePin(t, filepath.Join(root, "third_party", "vpp-linux-cp", "README.md"))
}

func assertSinglePatchDirectory(t *testing.T, root string) string {
	t.Helper()
	thirdParty := filepath.Join(root, "third_party")
	entries, err := os.ReadDir(thirdParty)
	if err != nil {
		t.Fatal(err)
	}
	var patchDirs []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "vpp-patches") && entry.IsDir() {
			patchDirs = append(patchDirs, entry.Name())
		}
	}
	if !slices.Equal(patchDirs, []string{"vpp-patches-v26.06"}) {
		t.Fatalf("third_party patch directories = %v, want only [vpp-patches-v26.06]", patchDirs)
	}
	if _, err := os.Lstat(filepath.Join(thirdParty, "vpp-patches")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("obsolete third_party/vpp-patches still exists: %v", err)
	}
	return filepath.Join(thirdParty, "vpp-patches-v26.06")
}

func assertOneSourcePinAcrossActions(t *testing.T, root, patchDir string) {
	t.Helper()
	pins, err := apiSourcePins(root)
	if err != nil {
		t.Fatal(err)
	}
	if pins.commit != pinnedVPPCommit || pins.sha256 != pinnedVPPSHA256 {
		t.Fatalf("Dockerfile pin = (%q, %q), want (%q, %q)", pins.commit, pins.sha256, pinnedVPPCommit, pinnedVPPSHA256)
	}
	ctx := interoplab.ImageContext{Root: root}
	cases := [...]struct {
		name  string
		build interoplab.ImageBuild
	}{
		{name: "lab", build: imageRecipe(ctx)},
		{name: "lab-variant", build: metadataImageRecipe(ctx)},
		{name: "deployment", build: deploymentImageRecipe(ctx)},
	}
	for i := range cases {
		tc := &cases[i]
		if tc.build.Context != patchDir {
			t.Fatalf("%s build context = %q, want %q", tc.name, tc.build.Context, patchDir)
		}
		if tc.build.Dockerfile != filepath.Join(patchDir, "Dockerfile") {
			t.Fatalf("%s Dockerfile = %q, want %q", tc.name, tc.build.Dockerfile, filepath.Join(patchDir, "Dockerfile"))
		}
	}
	apiBuild, err := apiBuildRecipe(root, t.TempDir(), pins)
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"VPP_COMMIT=" + pinnedVPPCommit, "VPP_SHA256=" + pinnedVPPSHA256}
	if !slices.Equal(apiBuild.BuildArgs, wantArgs) {
		t.Fatalf("api build args = %v, want %v", apiBuild.BuildArgs, wantArgs)
	}
}

func assertExpectedPatchSeries(t *testing.T, patchDir string) {
	t.Helper()
	required := []string{
		"0013-pppoe.-Automated-session-management.-12.patch",
		"0014-pppoe-Added-option-enable-pass-nd-and-dhcpv6.patch",
		"0018-policer-Added-features-for-unicast-multicast-arc.-29.patch",
		"0025-T8231-Removed-PPPoE-input-feature-setup-41.patch",
		"0031-PPPoE-Added-cp_binding_dump-API-call-49.patch",
		"0098-crc32-portable-scalar-helpers.patch",
		"0099-pppoe-bound-frame-parsing.patch",
		"0106-ipsec-judge-unprotected-inbound-traffic.patch",
		"0109-ipsec-inbound-bypass-discard-l4-match.patch",
		"0110-tunnel-fix-encap-copy-df-ip4-checksum.patch",
		filepath.Join("ze", "0100-pppoe-cp-binding-tests.patch"),
		filepath.Join("ze", "0101-pppoe-validate-cp-bindings.patch"),
		filepath.Join("ze", "0102-pppoe-receiver-bounds-tests.patch"),
		filepath.Join("ze", "0103-pppoe-owned-reconciliation.patch"),
		filepath.Join("ze", "0104-pppoe-session-details-message-id.patch"),
		filepath.Join("ze", "0105-pppoe-vlan-session-source-mac.patch"),
		filepath.Join("proof", "missing-frame-metadata.diff"),
	}
	for _, rel := range required {
		info, err := os.Stat(filepath.Join(patchDir, rel))
		if err != nil {
			t.Fatalf("missing patch %s: %v", rel, err)
		}
		if info.Size() == 0 {
			t.Fatalf("empty patch %s", rel)
		}
	}
}

func assertBindingHeaders(t *testing.T, dir, want, forbidden string) {
	t.Helper()
	count := 0
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".ba.go") {
			return nil
		}
		count++
		data, err := os.ReadFile(path) //nolint:gosec // G304: path comes from WalkDir over repository binding tree.
		if err != nil {
			return err
		}
		header := string(data[:min(len(data), 512)])
		if !strings.HasSuffix(entry.Name(), "_rpc.ba.go") && !strings.Contains(header, want) {
			t.Errorf("%s header missing %q", path, want)
		}
		if strings.Contains(header, forbidden) {
			t.Errorf("%s header still contains %q", path, forbidden)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatalf("no .ba.go files found under %s", dir)
	}
}

func assertLinuxCPReferencePin(t *testing.T, readmePath string) {
	t.Helper()
	data, err := os.ReadFile(readmePath) //nolint:gosec // G304: readmePath is fixed relative to repository root.
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "frozen at VPP v26.06") {
		t.Errorf("%s does not pin VPP v26.06", readmePath)
	}
	if !strings.Contains(text, pinnedVPPCommit) {
		t.Errorf("%s does not name pinned commit %s", readmePath, pinnedVPPCommit)
	}
	if strings.Contains(text, "frozen at VPP v25.10") {
		t.Errorf("%s still pins v25.10", readmePath)
	}
}
