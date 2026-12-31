// Design: docs/architecture/config/yang-config-design.md -- schema walks covering every outbound source-address leaf
// Related: interface_use_coverage_test.go -- sister schema walk for network-instance registrations

package infra_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
)

var sharedSourceTypeNames = []string{
	"source-address-value",
	"ipv4-source-address-value",
	"listener-source-address-value",
	"ipv4-listener-source-address-value",
}

// sourceLeafHit describes one leaf using a shared outbound source-address typedef.
type sourceLeafHit struct {
	schemaPath string
	node       *model.Node
	// samplePath is the concrete tree path with "[k]" for each enclosing list.
	samplePath string
	// isListEntry is true when the immediate parent is a list node.
	isListEntry bool
	// listenerAware is true when the leaf uses a listener-aware typedef.
	listenerAware bool
}

func walkSourceAddressLeaves(t *testing.T) []sourceLeafHit {
	t.Helper()
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)

	var hits []sourceLeafHit
	var walk func(parent yang.Cursor, schemaParts, sampleParts []string, parentIsList bool)
	walk = func(parent yang.Cursor, schemaParts, sampleParts []string, parentIsList bool) {
		for child := range parent.DataChildren() {
			n := child.Node()
			if n.ReadOnly() {
				continue
			}
			nextSchema := slices.Concat(schemaParts, []string{n.Name})
			childSample := n.Name
			if n.IsList() {
				childSample += "[k]"
			}
			nextSample := slices.Concat(sampleParts, []string{childSample})
			if n.IsLeaf() && n.Name == "source-address" && derivesFromZeType(n.Type, sharedSourceTypeNames...) {
				hits = append(hits, sourceLeafHit{
					schemaPath:    strings.Join(nextSchema, "/"),
					node:          n,
					samplePath:    strings.Join(nextSample, "/"),
					isListEntry:   parentIsList,
					listenerAware: derivesFromZeType(n.Type, "listener-source-address-value", "ipv4-listener-source-address-value"),
				})
				continue
			}
			if !n.IsLeaf() && !n.IsLeafList() {
				walk(child, nextSchema, nextSample, n.IsList())
			}
		}
	}
	for _, name := range resolved.ConfModuleNames() {
		walk(resolved.ModuleRoot(name), nil, nil, false)
	}

	// Feature-tag control: ensure gated plugins (rpki, bmp, ntp, mcp, etc.) are linked.
	var hasRPKI bool
	var hasNTP bool
	for _, h := range hits {
		if h.schemaPath == "bgp/rpki/cache-server/source-address" {
			hasRPKI = true
		}
		if h.schemaPath == "environment/ntp/server/source-address" {
			hasNTP = true
		}
	}
	require.True(t, hasRPKI && hasNTP,
		"source-address schema walk found %d leaves without bgp/rpki and environment/ntp; run with feature tags (./le test unit)", len(hits))
	return hits
}

func registeredSourcePaths() map[string]config.SourceAddressRegistration {
	out := make(map[string]config.SourceAddressRegistration)
	regs := config.RegisteredSourceAddresses()
	for i := range regs {
		reg := &regs[i]
		leaf := reg.Leaf
		if leaf == "" {
			leaf = "source-address"
		}
		norm := strings.TrimLeft(reg.Path, "/")
		norm = strings.ReplaceAll(norm, "[*]", "")
		out[norm+"/"+leaf] = *reg
	}
	return out
}

// VALIDATES: Phase 6 schema walk -- every outbound source-address leaf is
// either mandatory true or refined with a registered owner check.
// PREVENTS: a new service forgetting to make source-address required.
func TestSourceAddressMandatoryInEveryServerEntry(t *testing.T) {
	useLinuxSchema(t)
	leaves := walkSourceAddressLeaves(t)
	regs := registeredSourcePaths()

	for _, h := range leaves {
		if h.node.Mandatory == model.True {
			continue
		}
		_, hasReg := regs[h.schemaPath]
		assert.Truef(t, hasReg,
			"source-address leaf %s is not mandatory true and has no config.RegisterSourceAddress check", h.schemaPath)
	}
}

// VALIDATES: Phase 6 schema walk -- every outbound source-address leaf is
// closed at start or lies inside a whole excluded service block.
// PREVENTS: a new service leaf losing its entry or failing startup on a bad source.
func TestEverySourceLeafIsClosedAtStart(t *testing.T) {
	useLinuxSchema(t)
	leaves := walkSourceAddressLeaves(t)

	for _, h := range leaves {
		_, _, matched := config.MatchServiceBlock(h.samplePath)
		assert.Truef(t, matched,
			"source-address leaf %s (sample %s) has neither a closed leaf nor an enclosing service block", h.schemaPath, h.samplePath)
	}
}

// VALIDATES: Phase 6 schema walk -- every outbound source-address leaf refuses
// 0.0.0.0 under strict validation (naming source-address and auto) and is held
// closed or left out whole at start.
// PREVENTS: a new service omitting the shared unspecified-address check.
func TestEverySourceLeafRefusesUnspecified(t *testing.T) {
	useLinuxSchema(t)
	leaves := walkSourceAddressLeaves(t)
	regs := registeredSourcePaths()

	// minimalConfigs supplies valid sibling leaves so source-address is the only error.
	minimalConfigs := map[string]string{
		"bgp/bmp/sender/collector/source-address":            "bgp { router-id 1.2.3.4; session { asn { local 65000; } } bmp { sender { collector c1 { address 192.0.2.40; port 11019; source-address 0.0.0.0; } } } }\n",
		"bgp/rpki/cache-server/source-address":               "bgp { rpki { cache-server 192.0.2.30 { trusted-network true; source-address 0.0.0.0; } } }\n",
		"bus/hub/client/source-address":                      "bus { hub { client c1 { address 192.0.2.60; secret \"abcdefghijklmnopqrstuvwxyz012345\"; source-address 0.0.0.0; } } }\n",
		"container/registry/mirror/source-address":           "container { registry docker.io { source-address auto; mirror { address 127.0.0.1; source-address 0.0.0.0; } } }\n",
		"container/registry/source-address":                  "container { registry docker.io { source-address 0.0.0.0; } }\n",
		"ddos/flowtriq/source-address":                       "ddos { flowtriq { enabled true; api-key \"k\"; node-uuid \"u\"; api-base \"https://flowtriq.example.test/api/v1\"; source-address 0.0.0.0; } }\n",
		"system/log/syslog/host/source-address":              "system { log { syslog { enabled true; host 192.0.2.60 { source-address 0.0.0.0; } } } }\n",
		"environment/mcp/oauth/source-address":               "environment { mcp { enabled true; auth-mode oauth; server main { ip 127.0.0.1; port 9000; } oauth { authorization-server \"https://as.example.net\"; audience \"https://mcp.example.net\"; source-address 0.0.0.0; } } }\n",
		"environment/ntp/server/source-address":              "environment { ntp { enabled true; server t1 { address 192.0.2.123; source-address 0.0.0.0; } } }\n",
		"flow-export/collector/source-address":               "flow-export { collector c1 { address 192.0.2.50; protocol sflow; agent-address 127.0.0.1; source-address 0.0.0.0; } }\n",
		"l2tp/auth/radius/server/source-address":             "l2tp { enabled true; auth { radius { server s1 { address 192.0.2.10; key \"s3cret\"; source-address 0.0.0.0; } } } }\n",
		"policy/address-group/source-address":                "policy { address-group g1 { url \"https://lists.example.net/drop.txt\"; source-address 0.0.0.0; } }\n",
		"service/dns-resolver/forward/server/source-address": "service { dns-resolver { enabled true; listener lan { ip 192.0.2.1; port 53; } allow-from [ 192.0.2.0/24 ]; forward { server 198.51.100.53 { source-address 0.0.0.0; } } } }\n",
		"system/archive/source-address":                      "system { archive a1 { location \"https://backup.example.net/ze\"; source-address 0.0.0.0; } }\n",
		"system/authentication/radius/server/source-address": "system { authentication { radius { server 192.0.2.10 { key \"s3cret\"; source-address 0.0.0.0; } } } }\n",
		"system/authentication/tacacs/server/source-address": "system { authentication { tacacs { server 192.0.2.20 { key \"s3cret\"; source-address 0.0.0.0; } } } }\n",
		"system/irr/source-address":                          "system { irr { server 192.0.2.43; source-address 0.0.0.0; } }\n",
		"system/name-server/source-address":                  "system { name-server 192.0.2.53 { source-address 0.0.0.0; } }\n",
		"system/peeringdb/source-address":                    "system { peeringdb { url \"https://peeringdb.example.net\"; source-address 0.0.0.0; } }\n",
		"system/rir/delegation-source/source-address":        "system { rir { delegation-source ripencc { url \"https://mirror.example.net/delegated-ripencc-extended-latest\"; source-address 0.0.0.0; } } }\n",
		"system/update-check/source-address":                 "system { update-check { url \"https://updates.example.net/ze.json\"; source-address 0.0.0.0; } }\n",
	}

	for _, h := range leaves {
		t.Run(h.schemaPath, func(t *testing.T) {
			_, hasReg := regs[h.schemaPath]
			require.Truef(t, hasReg, "missing config.RegisterSourceAddress for %s", h.schemaPath)
			raw, ok := minimalConfigs[h.schemaPath]
			require.Truef(t, ok, "add a minimal config with 0.0.0.0 for new source-address leaf %s", h.schemaPath)

			_, strictErr := config.LoadConfig(raw, "schema-walk.conf", nil)
			require.Error(t, strictErr, "strict validation must refuse 0.0.0.0 on %s", h.schemaPath)
			assert.Contains(t, strictErr.Error(), "source-address")
			assert.Contains(t, strictErr.Error(), "auto")

			startRes, startErr := config.LoadConfigForStart(raw, "schema-walk.conf", nil)
			require.NoError(t, startErr, "start must survive 0.0.0.0 on %s", h.schemaPath)
			require.NotEmpty(t, startRes.ExcludedBlocks, "start must report 0.0.0.0 on %s", h.schemaPath)
		})
	}
}
