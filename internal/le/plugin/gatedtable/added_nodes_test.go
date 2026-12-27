// Design: docs/architecture/plugin/feature-gates.md -- added nodes derived from committed YANG augments

package gatedtable

import (
	"slices"
	"strings"
	"testing"

	pluginimports "github.com/ze-software/ze/internal/le/plugin/imports"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// TestGatedTableDerivesAddedNodes proves gatedtable derives added config data
// nodes from committed YANG augments, resolving uses/groupings, stripping
// choice/case wrappers, computing missing tags as Requirement(augment) \
// Requirement(target), and skipping same-tag augments and non-config modules.
//
// VALIDATES: AC-3, AC-4, AC-6, AC-18 -- compound-gated client augments emit
// only the missing owner tag at exact schema paths, while same-tag augments
// and command/state augments emit nothing.
// PREVENTS: missing added-node entries, leaked target tags, unstripped
// choice/case path segments, or same-tag augments polluting gatedAddedNodes.
func TestGatedTableDerivesAddedNodes(t *testing.T) {
	gates := pluginimports.GateIndexFrom([]repofeaturetags.Gate{
		{Tag: "ze_bgp", Package: "internal/component/bgp"},
		{Tag: "ze_bgp", Package: "internal/component/bgp/plugins/gr"},
		{Tag: "ze_bfd", Package: "internal/component/bfd"},
		{Tag: "ze_bgp", Package: "internal/component/bfd/client/bgp"},
		{Tag: "ze_bfd", Package: "internal/component/bfd/client/static"},
		{Tag: "ze_ospf", Package: "internal/plugins/ospf"},
		{Tag: "ze_ldp", Package: "internal/plugins/ldp"},
		{Tag: "ze_ospf", Package: "internal/plugins/ldp/client/ospf"},
	})

	sources := map[string][]byte{
		"internal/component/bgp/yang/ze-bgp-conf.yang": []byte(`module ze-bgp-conf {
			namespace "urn:ze:test:bgp:conf";
			prefix bgp;
			container bgp {
				list peer {
					key "name";
					leaf name { type string; }
					container connection {
						leaf remote-ip { type string; }
					}
				}
			}
		}`),
		// Same-tag augment (ze_bgp on ze_bgp): missingTags is empty, must emit nothing.
		"internal/component/bgp/plugins/gr/yang/ze-gr-conf.yang": []byte(`module ze-gr-conf {
			namespace "urn:ze:test:gr:conf";
			prefix gr;
			import ze-bgp-conf { prefix bgp; }
			augment "/bgp:bgp/bgp:peer/bgp:connection" {
				container graceful-restart {
					leaf enabled { type boolean; }
				}
			}
		}`),
		// Compound-gated augment (ze_bfd && ze_bgp on ze_bgp) via uses grouping:
		// must emit only ["ze_bfd"] at bgp/peer/connection/bfd.
		"internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang": []byte(`module ze-bfd-bgp-conf {
			namespace "urn:ze:test:bfd:bgp:conf";
			prefix bfdbgp;
			import ze-bgp-conf { prefix bgp; }
			grouping bgp-bfd-config {
				container bfd {
					leaf profile { type string; }
				}
			}
			augment "/bgp:bgp/bgp:peer/bgp:connection" {
				uses bgp-bfd-config;
			}
		}`),
		// Always-on static host with choice/case wrapper around next/hop.
		"internal/plugins/static/yang/ze-static-conf.yang": []byte(`module ze-static-conf {
			namespace "urn:ze:test:static:conf";
			prefix st;
			container static {
				list table {
					key "name";
					leaf name { type string; }
					list route {
						key "prefix";
						leaf prefix { type string; }
						choice action {
							case forward {
								container next {
									list hop {
										key "address";
										leaf address { type string; }
									}
								}
							}
						}
					}
				}
			}
		}`),
		// Gated augment (ze_bfd on always-on static) targeting through choice/case:
		// must strip action/forward and emit static/table/route/next/hop/bfd -> [["ze_bfd"]].
		"internal/component/bfd/client/static/yang/ze-bfd-static-conf.yang": []byte(`module ze-bfd-static-conf {
			namespace "urn:ze:test:bfd:static:conf";
			prefix bfdst;
			import ze-static-conf { prefix st; }
			augment "/st:static/st:table/st:route/st:action/st:forward/st:next/st:hop" {
				container bfd {
					leaf profile { type string; }
				}
			}
		}`),
		// OSPF host (ze_ospf) augmented by LDP client (ze_ldp && ze_ospf):
		// must emit only ["ze_ldp"] at ospf/interfaces/interface/ldp-sync.
		"internal/plugins/ospf/yang/ze-ospf-conf.yang": []byte(`module ze-ospf-conf {
			namespace "urn:ze:test:ospf:conf";
			prefix ospf;
			container ospf {
				container interfaces {
					list interface {
						key "name";
						leaf name { type string; }
					}
				}
			}
		}`),
		"internal/plugins/ldp/client/ospf/yang/ze-ldp-ospf-conf.yang": []byte(`module ze-ldp-ospf-conf {
			namespace "urn:ze:test:ldp:ospf:conf";
			prefix ldpospf;
			import ze-ospf-conf { prefix ospf; }
			augment "/ospf:ospf/ospf:interfaces/ospf:interface" {
				container ldp-sync {
					leaf enabled { type boolean; }
				}
			}
		}`),
		// Command module (config false, non -conf root): must emit nothing.
		"internal/component/cmd/show/yang/ze-cli-show-cmd.yang": []byte(`module ze-cli-show-cmd {
			namespace "urn:ze:test:show:cmd";
			prefix showcmd;
			container show {
				config false;
			}
		}`),
		"internal/component/bfd/yang/ze-bfd-cmd.yang": []byte(`module ze-bfd-cmd {
			namespace "urn:ze:test:bfd:cmd";
			prefix bfdcmd;
			import ze-cli-show-cmd { prefix showcmd; }
			augment "/showcmd:show" {
				container bfd {
					config false;
				}
			}
		}`),
	}

	got, err := addedNodesFromSources(gates, sources)
	if err != nil {
		t.Fatal(err)
	}

	want := []AddedNode{
		{Path: "bgp/peer/connection/bfd", Tags: [][]string{{"ze_bfd"}}},
		{Path: "ospf/interfaces/interface/ldp-sync", Tags: [][]string{{"ze_ldp"}}},
		{Path: "static/table/route/next/hop/bfd", Tags: [][]string{{"ze_bfd"}}},
	}
	if len(got) != len(want) {
		t.Fatalf("addedNodesFromSources = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].Path != want[i].Path {
			t.Errorf("added[%d].Path = %q, want %q", i, got[i].Path, want[i].Path)
		}
		if len(got[i].Tags) != len(want[i].Tags) {
			t.Errorf("added[%d].Tags = %v, want %v", i, got[i].Tags, want[i].Tags)
			continue
		}
		for j := range want[i].Tags {
			if !slices.Equal(got[i].Tags[j], want[i].Tags[j]) {
				t.Errorf("added[%d].Tags[%d] = %v, want %v", i, j, got[i].Tags[j], want[i].Tags[j])
			}
		}
	}

	rendered, err := render(nil, got)
	if err != nil {
		t.Fatal(err)
	}
	source := string(rendered)
	for _, needle := range []string{
		"var gatedAddedNodes = map[string][][]string{",
		`"bgp/peer/connection/bfd":`,
		`"ospf/interfaces/interface/ldp-sync":`,
		`"static/table/route/next/hop/bfd":`,
	} {
		if !strings.Contains(source, needle) {
			t.Errorf("rendered table missing %s\ngot:\n%s", needle, source)
		}
	}

	// Verify derivation against the real committed checkout too: a known
	// cross-gate augment (vrrp on always-on interface) is derived, while a
	// same-tag BGP augment (graceful-restart) is not.
	committed, err := DeriveAddedNodes(repositoryRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	vrrpIdx := slices.IndexFunc(committed, func(n AddedNode) bool {
		return n.Path == "interface/ethernet/unit/ipv4/vrrp"
	})
	if vrrpIdx < 0 {
		t.Fatalf("committed checkout missing interface/ethernet/unit/ipv4/vrrp in %d added nodes", len(committed))
	}
	if len(committed[vrrpIdx].Tags) != 1 || !slices.Equal(committed[vrrpIdx].Tags[0], []string{"ze_vrrp"}) {
		t.Errorf("committed vrrp tags = %v, want [[ze_vrrp]]", committed[vrrpIdx].Tags)
	}
	if slices.ContainsFunc(committed, func(n AddedNode) bool {
		return strings.HasSuffix(n.Path, "/graceful-restart")
	}) {
		t.Error("same-tag BGP augment graceful-restart unexpectedly appeared in committed added nodes")
	}
}
