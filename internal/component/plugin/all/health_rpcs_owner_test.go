// Design: ai/rules/plugins.md -- a plugin owns its whole surface, its rpcs included
// Related: ../../../../cmd/ze/hub/build_tag_health_rpcs_absent_test.go -- the same rpcs with neither owner
//
//go:build ze_l2tp && ze_bgp

package all

import (
	"strings"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// healthRPCOwner names where one health rpc lives and how the command that
// reaches it is spelled on the wire. The wire method and the rpc name stay as
// they were before the rpc moved, so no CLI path and no wire method changes.
type healthRPCOwner struct {
	method      string
	module      string
	rpc         string
	help        string
	description string // a prefix of the rpc's description
}

var healthRPCOwners = []healthRPCOwner{
	{
		method:      "ze-l2tp:show-health",
		module:      "ze-l2tp-api",
		rpc:         "l2tp-health",
		help:        "Show L2TP session health sorted by echo loss.",
		description: "The rows are sorted by average round-trip time, highest first.",
	},
}

// retiredHealthRPC names a health rpc that was retired with its command, so
// neither the rpc nor its wire method may be published by any module.
type retiredHealthRPC struct {
	method string
	rpc    string
}

// retiredHealthRPCs: show bgp health and its rpc bgp-health were retired into
// `show bgp | status` (ze-bgp-api revision 2026-12-08, ze-peer-cmd revision
// 2026-12-08, commit 2cb19200b4).
var retiredHealthRPCs = []retiredHealthRPC{
	{method: "ze-bgp:show-health", rpc: "bgp-health"},
}

// TestHealthRPCsPublishedOnlyWithOwner proves each health rpc is declared by
// the API module of the component that answers it, and is published under the
// owner's wire method, and that a retired health rpc is published by no module.
//
// VALIDATES: with ze_l2tp and ze_bgp linked, PublishedRPCs.Commands holds
// ze-l2tp:show-health pointing at ze-l2tp-api:l2tp-health, with its help and
// description text; no rpc in Commands, Protocol or Unnamed is bgp-health or
// is published as ze-bgp:show-health; ze-cli-show-api declares none of them.
// PREVENTS: an always-linked module declaring an rpc only a gated component
// answers, which a build without that component publishes under Unnamed, and
// the retired bgp-health rpc coming back beside `show bgp | status`.
func TestHealthRPCsPublishedOnlyWithOwner(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	pub, err := configyang.PublishedRPCs(schema)
	if err != nil {
		t.Fatalf("PublishedRPCs: %v", err)
	}

	commands := make(map[string]configyang.RPCMeta, len(pub.Commands))
	for _, meta := range pub.Commands {
		commands[meta.WireMethod] = meta
	}
	for _, owner := range healthRPCOwners {
		meta, ok := commands[owner.method]
		if !ok {
			t.Errorf("%s is not published as a command", owner.method)
			continue
		}
		if meta.Module != owner.module || meta.Name != owner.rpc {
			t.Errorf("%s points at %s:%s, want %s:%s", owner.method, meta.Module, meta.Name, owner.module, owner.rpc)
		}
		if meta.ShortHelp != owner.help {
			t.Errorf("%s help = %q, want %q", owner.method, meta.ShortHelp, owner.help)
		}
		if !strings.HasPrefix(meta.Description, owner.description) {
			t.Errorf("%s description = %q, want it to start %q", owner.method, meta.Description, owner.description)
		}
	}

	for set, metas := range map[string][]configyang.RPCMeta{
		"Commands": pub.Commands,
		"Protocol": pub.Protocol,
		"Unnamed":  pub.Unnamed,
	} {
		for _, meta := range metas {
			for _, retired := range retiredHealthRPCs {
				if meta.Name == retired.rpc {
					t.Errorf("%s:%s is published under %s; it was retired into show bgp | status", meta.Module, meta.Name, set)
				}
				if meta.WireMethod == retired.method {
					t.Errorf("%s is published under %s by %s:%s; it was retired into show bgp | status", retired.method, set, meta.Module, meta.Name)
				}
			}
		}
	}

	for _, meta := range configyang.ExtractRPCs(schema, "ze-cli-show-api") {
		for _, owner := range healthRPCOwners {
			if meta.Name == owner.rpc {
				t.Errorf("ze-cli-show-api declares %s, which %s owns", owner.rpc, owner.module)
			}
		}
		for _, retired := range retiredHealthRPCs {
			if meta.Name == retired.rpc {
				t.Errorf("ze-cli-show-api declares %s, which was retired", retired.rpc)
			}
		}
	}
}
