// Design: docs/architecture/doctor-and-health-checks.md -- BGP engine log classes.
package archdoctorcoverage

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
)

// checkBGPLogClasses keeps a site from being "covered" by an unrelated
// registered diagnosis. Duplicate messages appear once per distinct log site.
func checkBGPLogClasses(t *testing.T, sites []Site) {
	t.Helper()
	groups := map[string][]string{
		"doctor-internal-defect": {
			"bufmux: invalid buffer index in put",
			"bufmux: double return detected",
			"bufmux: return to deleted block",
			"overflowblock: invalid slice index",
			"overflowblock: double return on slice",
			"mixedbuf: return to unknown block",
			"mixedbuf: return to non-active block",
			"peer pool return: index out of range",
			"peer pool double return",
			"weight tracker: invalid peer address, dropping entry",
			"announce rejected: attribute size query disagreed with the write",
			"attribute size query disagreed with the write, suppressing route",
			"rebuilt body size disagreed with the size query, suppressing route",
			"attribute size mismatch: the sizers disagree with the writers",
			"BUG: failed to register BGP redistribute source",
			"register bgp operation decomposer",
			"register bgp settlement rule",
			"SetPluginServerAny: expected *pluginserver.Server, got a different type; api left unset",
			"BUG: duplicate RegisterConsumer — plugin registered twice without unregister",
			"BUG: forward refused: unresolved source facts reached forwardUpdateCore",
			"BUG: ForwardUpdatesDirect: invalid destinations",
			"iface: listener key is not an address and port, its listener is left running",
			"cannot observe outbound BGP: invalid frame length",
			"OnPeerBound: invalid neg type, negotiated event not delivered",
			"OnPeerNegotiated: invalid neg type",
			"bgp redistribute bridge: unmapped best-change action, skipping entry",
			"as-notation not recorded from the running config",
			"peer router-id not an IPv4 address",
			"forward worker panic",
			"listener cancel goroutine panic recovered",
			"sendInitialRoutes panic recovered",
			"monitor panic recovered",
			"gap scan panic recovered",
			"signal handler panic recovered",
			"the read-panic trigger file exists but cannot be removed, so no panic is injected",
		},
		"doctor-bgp-route-not-sent": {"announce rejected: base attribute block does not index"},
		"doctor-bgp-session-dropped": {
			"raw diagnostic bytes sent; retiring session with unaccountable outbound ownership",
			"FSM event failed",
			"FSM event failed",
			"end-of-rib send failed",
			"end-of-rib send failed",
			"forward refused: source peer is not an established peer",
			"forward-cached refused: source peer is not an established peer",
			"relay-stored-route: source peer not established, route not relayed",
			"shutdown notification did not finish within its budget",
		},
		"doctor-plugin-request-refused": {
			"forward-cached: destination list exceeds cap",
			"forward-cached: empty destination list, refusing to broadcast",
			"relay-stored-route: unparseable source peer",
		},
		"doctor-plugin-stop-cleanup-late":      {"bgp reactor cleanup failed", "bgp reactor detachment failed"},
		"doctor-bgp-md5":                       {"Ze cannot give the kernel the TCP MD5 password of this neighbor: on FreeBSD the kernel takes the key from setkey(8) and not from Ze, and on every other platform except Linux the dial and the listen fail"},
		"doctor-bgp-bfd-strict-without-engine": {"peers ask for BFD strict mode and no BFD engine is configured, so they will never establish"},
	}
	for code, messages := range groups {
		remaining := make(map[string]int)
		for _, message := range messages {
			remaining[message]++
		}
		for i := range sites {
			site := &sites[i]
			if site.Kind != KindLogWarn && site.Kind != KindLogError {
				continue
			}
			if _, known := remaining[site.Message]; !known {
				continue
			}
			if site.Code != code {
				t.Errorf("%s:%d: %q has code %q, want %q", site.File, site.Line, site.Message, site.Code, code)
			}
			remaining[site.Message]--
		}
		for message, missing := range remaining {
			if missing > 0 {
				t.Errorf("missing %d BGP log site(s) for %q", missing, message)
			}
		}
	}
}

// checkBGPRequestedOutput includes the Info calls left out of the coverage
// scan. The operator still gets each explanation requested by show policy
// test or the status signal, while a warning log no longer counts it as a
// fault. Reading AST calls also catches raising or deleting one of the six.
func checkBGPRequestedOutput(t *testing.T, root string) {
	t.Helper()
	want := map[string]bool{
		"policy dry run: AS path reconstruction skipped, attribute index unreadable":            true,
		"policy dry run: AS path reconstruction skipped, AS_PATH parsed to an unexpected type":  true,
		"policy dry run: malformed AS4_PATH discarded, the encoded AS_PATH is shown":            true,
		"policy dry run: AS path reconstruction skipped, AS4_PATH parsed to an unexpected type": true,
		"filterUnnamedAttrPhrase": true,
		"status dump":             true,
	}
	for _, path := range []string{"filter_format.go", "reactor.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, "internal", "component", "bgp", "reactor", path), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			var message string
			switch expr := call.Args[0].(type) {
			case *ast.BasicLit:
				if expr.Kind == token.STRING {
					message, _ = strconv.Unquote(expr.Value)
				}
			case *ast.Ident:
				message = expr.Name
			}
			if !want[message] {
				return true
			}
			if selector.Sel.Name != "Info" {
				t.Errorf("%s: %q logged by %s, want Info", path, message, selector.Sel.Name)
			}
			delete(want, message)
			return true
		})
	}
	for message := range want {
		t.Errorf("BGP requested output %q has no log call", message)
	}
}
