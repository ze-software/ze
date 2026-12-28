//go:build ze_vpp && ze_l2tp && ze_vrrp

// Design: docs/research/vpp-deployment-reference.md -- bundle plugin list matches built-in plugins and registered features.
package buildvpp_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/plugin/all"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// TestBundlePluginListMatchesDeclarations proves third_party/vpp-patches-v26.06/bundle-plugins.txt
// matches the union of VPP's built-in plugins, every registered startup
// feature plugin, and sflow_plugin.so (AC-10, AC-27).
func TestBundlePluginListMatchesDeclarations(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "third_party", "vpp-patches-v26.06", "bundle-plugins.txt")) //nolint:gosec // G304: fixed repo file.
	if err != nil {
		t.Fatal(err)
	}
	var actual []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		actual = append(actual, line)
	}

	wantSet := map[string]bool{
		"af_packet_plugin.so": true,
		"dpdk_plugin.so":      true,
		"lacp_plugin.so":      true,
		"linux_cp_plugin.so":  true,
		"linux_nl_plugin.so":  true,
		"sflow_plugin.so":     true,
		"tap_plugin.so":       true,
		"urpf_plugin.so":      true,
		"wireguard_plugin.so": true,
	}
	for _, feature := range vppcomp.RegisteredStartupFeatures() {
		wantSet[feature.Plugin] = true
	}
	var want []string
	for plug := range wantSet {
		want = append(want, plug)
	}
	slices.Sort(want)

	if !slices.Equal(actual, want) {
		t.Fatalf("bundle-plugins.txt = %v, want sorted declarations %v", actual, want)
	}
}
