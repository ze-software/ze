// Design: docs/architecture/container/runtime.md -- container config and command schema bounds.
// Related: ze-container-conf.yang, ze-container-cmd.yang.

package yang_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/plugins/container/registry"
	containeryang "github.com/ze-software/ze/internal/plugins/container/yang"
)

func loadContainerConfSchema(t *testing.T) *config.Schema {
	t.Helper()
	resolved, err := yang.Link([]*model.Module{coreyang.ZeExtensions, coreyang.ZeTypes, containeryang.ZeContainerConf})
	if err != nil {
		t.Fatalf("link container config module: %v", err)
	}
	schema, err := config.SchemaOf(resolved)
	if err != nil {
		t.Fatalf("build container config schema: %v", err)
	}
	return schema
}

func lookupLeaf(t *testing.T, schema *config.Schema, path string) *config.LeafNode {
	t.Helper()
	node, err := schema.Lookup(path)
	if err != nil {
		t.Fatalf("lookup %q: %v", path, err)
	}
	leaf, ok := node.(*config.LeafNode)
	if !ok {
		t.Fatalf("%q is %T, want *config.LeafNode", path, node)
	}
	return leaf
}

func checkModelLeafRanges(t *testing.T, path string, node *model.Node, wantMin, wantMax uint64) {
	t.Helper()
	if node == nil {
		t.Fatalf("missing model node %s", path)
	}
	if node.Type == nil || len(node.Type.Ranges) == 0 {
		t.Fatalf("%s has no numeric range constraint", path)
	}
	if len(node.Type.Ranges) != 1 {
		t.Fatalf("%s has %d range intervals, want 1", path, len(node.Type.Ranges))
	}
	iv := node.Type.Ranges[0]
	if iv.Min.Negative || iv.Min.Magnitude != wantMin {
		t.Errorf("%s min = %s, want %d", path, iv.Min.String(), wantMin)
	}
	if iv.Max.Negative || iv.Max.Magnitude != wantMax {
		t.Errorf("%s max = %s, want %d", path, iv.Max.String(), wantMax)
	}
}

func minFromRangeString(t *testing.T, path string, r config.NumericRange) uint64 {
	t.Helper()
	v, err := strconv.ParseUint(r.Min, 10, 64)
	if err != nil {
		t.Fatalf("%s has non-unsigned range min %q: %v", path, r.Min, err)
	}
	return v
}

// TestContainerSchemaHasNoUnlimitedValue proves every limit leaf in the
// container config and command schemas rejects zero and carries a minimum
// range bound >= 1.
//
// VALIDATES: spec-container-4-operator-surface -- no limit has an unlimited value.
// PREVENTS: a range lowered to 0 reintroducing an implicit "no limit" sentinel.
func TestContainerSchemaHasNoUnlimitedValue(t *testing.T) {
	schema := loadContainerConfSchema(t)
	limitPaths := []string{
		"container/instance/memory",
		"container/instance/shared-memory",
		"container/instance/cpu",
		"container/instance/process-limit",
		"container/instance/stop-timeout",
		"container/store/largest-image",
		"container/instance/tmpfs/size",
		"container/instance/volume/size",
		"container/network/mtu",
	}
	for _, path := range limitPaths {
		leaf := lookupLeaf(t, schema, path)
		if len(leaf.Ranges) == 0 {
			t.Errorf("%s has no numeric range", path)
			continue
		}
		for _, r := range leaf.Ranges {
			if gotMin := minFromRangeString(t, path, r); gotMin < 1 {
				t.Errorf("%s range min = %d, want >= 1", path, gotMin)
			}
		}
		if err := config.ValidateLeafValue(leaf, strings.Split(path, "/"), "0"); err == nil {
			t.Errorf("%s accepted 0", path)
		}
	}

	linesNode := findModelNode(containeryang.ZeContainerCmd.Nodes, []string{"show", "container", "log", "lines"})
	checkModelLeafRanges(t, "show/container/log/lines", linesNode, 1, 10000)
}

// TestImageNameFormsAccepted checks short, whole, and sha256 digest image
// references against both the schema leaf validator and registry.ParseReference,
// and confirms empty, over-length, and malformed forms are refused.
//
// VALIDATES: spec-container-4-operator-surface AC-18 image leaf forms.
// PREVENTS: a schema length change or reference grammar drift rejecting valid
// forms or accepting malformed image references.
func TestImageNameFormsAccepted(t *testing.T) {
	schema := loadContainerConfSchema(t)
	leaf := lookupLeaf(t, schema, "container/instance/image")
	path := []string{"container", "instance", "image"}

	validForms := []string{
		"redis",
		"redis:7",
		"ghcr.io/ze/probe:1.0",
		"docker.io/library/redis:latest",
		"ghcr.io/ze/probe@sha256:" + strings.Repeat("a", 64),
	}
	for _, ref := range validForms {
		if err := config.ValidateLeafValue(leaf, path, ref); err != nil {
			t.Errorf("schema refused valid image %q: %v", ref, err)
		}
		if _, err := registry.ParseReference(ref); err != nil {
			t.Errorf("registry.ParseReference refused valid image %q: %v", ref, err)
		}
	}

	for _, badSchema := range []string{
		"",
		"registry.example/" + strings.Repeat("a", 255),
	} {
		if err := config.ValidateLeafValue(leaf, path, badSchema); err == nil {
			t.Errorf("schema accepted invalid image length %d (%q)", len(badSchema), badSchema)
		}
	}

	for _, badGrammar := range []string{
		"Redis",
		"redis:",
		"ghcr.io/ze/probe@sha256:short",
		"ghcr.io/ze/probe@md5:" + strings.Repeat("0", 32),
	} {
		if _, err := registry.ParseReference(badGrammar); err == nil {
			t.Errorf("registry.ParseReference accepted malformed image %q", badGrammar)
		}
	}
}

// TestNetworkNameBound proves the 11-character kernel device-name bound on
// container network names (4-char "zcn-" prefix + 11 <= 15).
//
// VALIDATES: spec-container-4-operator-surface Table S-2 and A-8.
// PREVENTS: accepting a 12-character network name that exceeds IFNAMSIZ-1.
func TestNetworkNameBound(t *testing.T) {
	schema := loadContainerConfSchema(t)
	node, err := schema.Lookup("container/network")
	if err != nil {
		t.Fatalf("lookup %q: %v", "container/network", err)
	}
	listNode, ok := node.(*config.ListNode)
	if !ok {
		t.Fatalf("%q is %T, want *config.ListNode", "container/network", node)
	}
	if listNode.KeyLeaf == nil {
		t.Fatalf("%q has nil KeyLeaf", "container/network")
	}
	leaf := listNode.KeyLeaf
	path := []string{"container", "network", "name"}

	for _, valid := range []string{"a", "lan-1", strings.Repeat("a", 11)} {
		if err := config.ValidateLeafValue(leaf, path, valid); err != nil {
			t.Errorf("schema refused valid network name %q: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", strings.Repeat("a", 12), "-lan", "lan-", "LAN"} {
		if err := config.ValidateLeafValue(leaf, path, invalid); err == nil {
			t.Errorf("schema accepted invalid network name %q", invalid)
		}
	}
}

// TestContainerSchemaNumericBoundaries exercises every implemented numeric
// boundary in spec-container-4-operator-surface's Boundary Tests table.
//
// VALIDATES: spec-container-4-operator-surface Boundary Tests table (excluding
// deferred instance storage and container-5 shell leaves).
// PREVENTS: off-by-one range errors in ze-container-conf.yang or ze-container-cmd.yang.
func TestContainerSchemaNumericBoundaries(t *testing.T) {
	schema := loadContainerConfSchema(t)

	cases := []struct {
		path    string
		invalid []string
		valid   []string
	}{
		{
			path:    "container/instance/memory",
			invalid: []string{"63", "1048577"},
			valid:   []string{"64", "1048576"},
		},
		{
			path:    "container/instance/shared-memory",
			invalid: []string{"0", "1048577"},
			valid:   []string{"1", "1048576"},
		},
		{
			path:    "container/instance/cpu",
			invalid: []string{"0", "102401"},
			valid:   []string{"1", "102400"},
		},
		{
			path:    "container/instance/process-limit",
			invalid: []string{"0", "32769"},
			valid:   []string{"1", "32768"},
		},
		{
			path:    "container/instance/stop-timeout",
			invalid: []string{"0", "31"},
			valid:   []string{"1", "30"},
		},
		{
			path:    "container/store/largest-image",
			invalid: []string{"0", "65537"},
			valid:   []string{"1", "65536"},
		},
		{
			path:    "container/instance/user",
			invalid: []string{"65536"},
			valid:   []string{"0", "65535"},
		},
		{
			path:    "container/instance/group",
			invalid: []string{"65536"},
			valid:   []string{"0", "65535"},
		},
		{
			path:    "container/instance/tmpfs/size",
			invalid: []string{"0", "1048577"},
			valid:   []string{"1", "1048576"},
		},
		{
			path:    "container/instance/volume/size",
			invalid: []string{"0", "1048577"},
			valid:   []string{"1", "1048576"},
		},
		{
			path:    "container/network/mtu",
			invalid: []string{"67", "16001"},
			valid:   []string{"68", "16000"},
		},
		{
			path:    "container/registry/mirror/port",
			invalid: []string{"0", "65536"},
			valid:   []string{"1", "65535"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			leaf := lookupLeaf(t, schema, tc.path)
			parts := strings.Split(tc.path, "/")
			for _, value := range tc.valid {
				if err := config.ValidateLeafValue(leaf, parts, value); err != nil {
					t.Errorf("%s=%s refused: %v", tc.path, value, err)
				}
			}
			for _, value := range tc.invalid {
				if err := config.ValidateLeafValue(leaf, parts, value); err == nil {
					t.Errorf("%s=%s accepted", tc.path, value)
				}
			}
		})
	}

	// Verify command leaf lines (uint16 1..10000, default 100) and after (uint64)
	// directly against the compiled command model.
	linesNode := findModelNode(containeryang.ZeContainerCmd.Nodes, []string{"show", "container", "log", "lines"})
	checkModelLeafRanges(t, "show/container/log/lines", linesNode, 1, 10000)
	if linesNode.Type.Kind != model.TypeUint16 {
		t.Errorf("show/container/log/lines type = %v, want uint16", linesNode.Type.Kind)
	}
	if len(linesNode.Defaults) != 1 || linesNode.Defaults[0] != "100" {
		t.Errorf("show/container/log/lines defaults = %v, want [100]", linesNode.Defaults)
	}
	afterNode := findModelNode(containeryang.ZeContainerCmd.Nodes, []string{"show", "container", "log", "after"})
	if afterNode == nil {
		t.Fatal("missing model node show/container/log/after")
	}
	if afterNode.Type == nil || afterNode.Type.Kind != model.TypeUint64 {
		t.Errorf("show/container/log/after type = %v, want uint64", afterNode.Type)
	}
}
