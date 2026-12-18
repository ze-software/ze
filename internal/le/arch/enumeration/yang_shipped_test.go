// Design: docs/architecture/config/yang-config-design.md -- the mapped production vocabularies agree with the model

package archenumeration

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"testing"
)

// VALIDATES: every declaration whose per-package agreement test was retired,
// and every newly mapped parser, reports a change to its own schema leaf.
// PREVENTS: removing a directive or moving it to a different switch or table
// while the synthetic mapping fixtures continue to pass.
func TestShippedYANGMappingsDetectSchemaDrift(t *testing.T) {
	const reactor = "internal/component/bgp/reactor"
	const slog = "internal/core/slogutil"
	const diag = "internal/plugins/diag/cmd"
	const session = "ze-bgp-conf/bgp/group/peer/session/"
	const backend = "ze-hub-conf/environment/log/backend"
	const capture = "ze-diag-cmd/show/capture/"
	const show = "internal/component/cmd/show"
	const config = "internal/component/config"
	const firewall = "internal/component/firewall"
	const ifaceCmd = "internal/component/iface/cmd"
	const dataplane = "internal/component/ike/dataplane"
	const policy = "internal/component/policy"
	const trace = "ze-firewall-cmd/show/firewall/trace/"
	const rule = "ze-policy-conf/policy/statement/rule/"
	sites := []struct {
		file, symbol, leaf string
		shape              token.Token
		// A switch must dispatch on this identifier. The remaining sites are
		// top-level declarations and their names identify one concrete unit.
		switchTag string
	}{
		{reactor + "/config.go", "valEnable", session + "capability/add-path/family/mode", token.CONST, ""},
		{reactor + "/config_as_set.go", "asSetPolicyWithdraw", session + "as-set", token.CONST, ""},
		{reactor + "/config_capabilities.go", "parseAddPathDirection", session + "capability/add-path/direction", token.SWITCH, "dir"},
		{reactor + "/peer_forward_facts.go", "sendCommunitySuppression", session + "community/send", token.SWITCH, "v"},
		{reactor + "/peer_settings.go", "prefixReconnectNames", session + "family/prefix/reconnect", token.LBRACK, ""},
		{slog + "/slogutil.go", "backendStdout", backend, token.CONST, ""},
		{slog + "/slogutil.go", "validBackends", backend, token.MAP, ""},
		{diag + "/capture_common.go", "captureRawProtocols", capture + "raw/protocol", token.MAP, ""},
		{diag + "/capture_common.go", "captureProtocols", capture + "protocol", token.MAP, ""},
		{diag + "/capture_raw.go", "captureRawActionStart", capture + "raw/action", token.CONST, ""},
		{show + "/profile.go", "profileTypeCPU", "ze-cli-show-cmd/show/system/profile/type", token.CONST, ""},
		{config + "/lg_transport.go", "LGAuthModeOpen", "ze-hub-conf/environment/looking-glass/auth-mode", token.CONST, ""},
		{config + "/loader_extract.go", "GNMIAuthModeUser", "ze-hub-conf/environment/gnmi/auth-mode", token.CONST, ""},
		{config + "/storage/cli/encode.go", "dataEncode", "ze-storage-cli-cmd/show/data/encode/part", token.SWITCH, "value"},
		{firewall + "/cmd_trace.go", "traceProtoTCP", trace + "protocol", token.CONST, ""},
		{firewall + "/config.go", "connStateMap", trace + "connection-state", token.MAP, ""},
		{firewall + "/protocol.go", "ianaProtocolNumbers", "ze-firewall-conf/firewall/table/chain/term/when/protocol", token.MAP, ""},
		{ifaceCmd + "/monitor_netlink.go", "netlinkGroupRoute", "ze-iface-monitor-cmd/monitor/system/netlink/group/group", token.CONST, ""},
		{dataplane + "/outer_header.go", "dfWordCopy", "ze-ipsec-conf/vpn/ipsec/site-to-site/peer/df-bit", token.CONST, ""},
		{policy + "/match_route.go", "routeTypeNames", rule + "when/route-type", token.MAP, ""},
		{policy + "/match_route.go", "ParseRPKIValidationStates", rule + "when/rpki-validation-state", token.SWITCH, "v"},
		{policy + "/statement.go", "statementActionNameAccept", rule + "action", token.CONST, ""},
	}
	model := yangCorpus(t)
	const added = "absent-from-every-shipped-go-vocabulary"
	for _, site := range sites {
		keys, ok := model.EnumLeaves[site.leaf]
		if !ok {
			t.Fatalf("schema has no enumeration at %s", site.leaf)
		}
		if !slices.Contains(keys, added) {
			model.EnumLeaves[site.leaf] = append(slices.Clone(keys), added)
		}
	}
	root := checkoutRoot(t)
	roots := []string{reactor, slog, diag, show, config, firewall, ifaceCmd, dataplane, policy}
	found, err := Check(root, roots, []Corpus{model}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, site := range sites {
		t.Run(site.symbol, func(t *testing.T) {
			line := shippedVocabularyLine(t, filepath.Join(root, site.file), site.symbol, site.shape, site.switchTag)
			for _, row := range found {
				if row.File != site.file || row.Symbol != site.symbol || row.Line != line || row.Mapping == nil {
					continue
				}
				if row.Kind == KindLiteral && row.Mapping.Path == site.leaf && !row.Mapping.Unresolved &&
					slices.Equal(row.Mapping.Missing, []string{added}) && len(row.Mapping.Extra) == 0 {
					return
				}
				t.Fatalf("unexpected drift at %s:%d: %s", site.file, line, row.Detail)
			}
			t.Fatalf("no schema drift reported at %s:%d for %s", site.file, line, site.leaf)
		})
	}
}

// shippedVocabularyLine locates the required declaration without consulting
// its comments. Check independently binds the directive and supplies the line
// actually judged, so a comment moved to a neighboring unit cannot testify for it.
func shippedVocabularyLine(t *testing.T, path, symbol string, shape token.Token, switchTag string) int {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		if declSymbol(decl) != symbol {
			continue
		}
		if shape == token.SWITCH {
			var locations []int
			ast.Inspect(decl, func(node ast.Node) bool {
				if stmt, ok := node.(*ast.SwitchStmt); ok {
					if tag, named := stmt.Tag.(*ast.Ident); named && tag.Name == switchTag {
						locations = append(locations, fset.Position(stmt.Pos()).Line)
					}
				}
				return true
			})
			if len(locations) != 1 {
				t.Fatalf("%s has %d switches on %s", symbol, len(locations), switchTag)
			}
			return locations[0]
		}
		group, ok := decl.(*ast.GenDecl)
		if !ok {
			t.Fatalf("%s is not a declaration group", symbol)
		}
		if shape == token.CONST {
			if group.Tok != token.CONST {
				t.Fatalf("%s is a %s declaration, want const", symbol, group.Tok)
			}
			return fset.Position(group.Pos()).Line
		}
		spec, ok := group.Specs[0].(*ast.ValueSpec)
		if !ok || len(spec.Values) != 1 {
			t.Fatalf("%s has no single initializer", symbol)
		}
		literal, ok := spec.Values[0].(*ast.CompositeLit)
		if !ok {
			t.Fatalf("%s has no composite initializer", symbol)
		}
		if _, isMap := literal.Type.(*ast.MapType); shape == token.MAP && !isMap {
			t.Fatalf("%s has no map initializer", symbol)
		}
		if _, isArray := literal.Type.(*ast.ArrayType); shape == token.LBRACK && !isArray {
			t.Fatalf("%s has no array initializer", symbol)
		}
		return fset.Position(literal.Pos()).Line
	}
	t.Fatalf("no declaration of %s in %s", symbol, path)
	return 0
}
