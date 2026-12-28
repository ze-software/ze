// Design: docs/architecture/cli/command-namespacing.md -- network instance L3VPN parameters

package networkinstance

import (
	"slices"
	"strings"
	"testing"
)

func TestParseL3VPNMapValidAndDeduplicated(t *testing.T) {
	root := map[string]any{
		ConfigRoot: map[string]any{
			InstanceListKey: map[string]any{
				"red": map[string]any{
					TableLeaf:              "1001",
					RouteDistinguisherLeaf: "1.234:10",
					RouteTargetContainer: map[string]any{
						RouteTargetImportLeaf:  []string{"65000:1"},
						RouteTargetBothLeaf:    []string{"target:65000:1", "192.0.2.1:5"},
						RouteTargetAllowCELeaf: []string{"rt:65000:99"},
					},
				},
				"plain": map[string]any{
					TableLeaf: "1002",
				},
			},
		},
	}

	got, err := ParseL3VPNMap(root)
	if err != nil {
		t.Fatalf("ParseL3VPNMap: unexpected error: %v", err)
	}
	if _, ok := got["plain"]; ok {
		t.Fatalf("plain non-VPN instance should not appear in ParseL3VPNMap output")
	}

	red, ok := got["red"]
	if !ok {
		t.Fatalf("red instance missing from ParseL3VPNMap output")
	}
	if !red.HasRD || red.RouteDistinguisher != "2:65770:10" {
		t.Fatalf("red RD = (%v, %q), want (true, \"2:65770:10\")", red.HasRD, red.RouteDistinguisher)
	}
	if !red.ExportEnabled() {
		t.Fatalf("red ExportEnabled() = false, want true")
	}
	wantRT := []string{"65000:1", "192.0.2.1:5"}
	if !slices.Equal(red.RouteTargets.Import, wantRT) {
		t.Fatalf("Import = %v, want %v", red.RouteTargets.Import, wantRT)
	}
	if !slices.Equal(red.RouteTargets.Export, []string{"65000:1", "192.0.2.1:5"}) {
		t.Fatalf("Export = %v, want [65000:1 192.0.2.1:5]", red.RouteTargets.Export)
	}
	if !slices.Equal(red.RouteTargets.AllowCE, []string{"65000:99"}) {
		t.Fatalf("AllowCE = %v, want [65000:99]", red.RouteTargets.AllowCE)
	}
}

func TestParseL3VPNMapRefusals(t *testing.T) {
	tests := []struct {
		name    string
		root    map[string]any
		wantSub string
	}{
		{
			name: "export without RD",
			root: map[string]any{
				ConfigRoot: map[string]any{
					InstanceListKey: map[string]any{
						"red": map[string]any{
							TableLeaf: "1001",
							RouteTargetContainer: map[string]any{
								RouteTargetExportLeaf: []string{"65000:1"},
							},
						},
					},
				},
			},
			wantSub: "route-distinguisher",
		},
		{
			name: "duplicate RD across instances",
			root: map[string]any{
				ConfigRoot: map[string]any{
					InstanceListKey: map[string]any{
						"red": map[string]any{
							TableLeaf:              "1001",
							RouteDistinguisherLeaf: "65000:10",
						},
						"blue": map[string]any{
							TableLeaf:              "1002",
							RouteDistinguisherLeaf: "0:65000:10",
						},
					},
				},
			},
			wantSub: "duplicate route-distinguisher",
		},
		{
			name: "malformed RT",
			root: map[string]any{
				ConfigRoot: map[string]any{
					InstanceListKey: map[string]any{
						"red": map[string]any{
							TableLeaf:              "1001",
							RouteDistinguisherLeaf: "65000:10",
							RouteTargetContainer: map[string]any{
								RouteTargetImportLeaf: []string{"origin:65000:1"},
							},
						},
					},
				},
			},
			wantSub: "invalid route-target",
		},
		{
			name: "malformed RD",
			root: map[string]any{
				ConfigRoot: map[string]any{
					InstanceListKey: map[string]any{
						"red": map[string]any{
							TableLeaf:              "1001",
							RouteDistinguisherLeaf: "bad-rd",
						},
					},
				},
			},
			wantSub: "invalid route-distinguisher",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseL3VPNMap(tt.root)
			if err == nil {
				t.Fatalf("ParseL3VPNMap succeeded, want error containing %q", tt.wantSub)
			}
			if !strings.Contains(err.Error(), tt.wantSub) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tt.wantSub)
			}
		})
	}
}
