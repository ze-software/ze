// Design: docs/guide/mcp/overview.md -- AI help reference generator

package help

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/component/aihelp"
	cli "github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// answerAIHelp answers `help ai`: registry-derived listings with authored guidance.
// Listings read the binary's registrations and schemas. Recipes and explanatory
// text are maintained here and must change when the commands they describe do.
//
// Sections are selected positionally:
//
//	ze help ai           Summary / table of contents
//	ze help ai cli       CLI subcommands (ze bgp, ze config, ...)
//	ze help ai api       Daemon API commands (YANG RPCs)
//	ze help ai mcp       MCP tools with parameters
//	ze help ai all       Everything
//
// The legacy flag form (ze help --ai --api) is accepted as a hidden alias, so
// section detection matches both "api" and "--api". --json stays a format flag.
//
// The Markdown reference is a document, so it is rendered into a buffer and
// returned as a command.Blob, its diagnostics in the answer's Diagnostic. The
// local `--json` form is the reference as DATA (referenceAnswer), which the
// local renderer prints indented. The handler writes nothing either way, and a
// failed write (`ze help ai | head` closing the pipe) is the printing route's
// to report as a non-zero exit (render), never swallowed.
func answerAIHelp(validated command.ValidatedArgs) command.LocalAnswer {
	return aiHelpAnswer(validated.Tokens())
}

// referenceAnswer is the answer of `help ai --json`. The assembly lives in
// internal/component/aihelp so the MCP ze_reference tool returns identical data.
type referenceAnswer struct {
	Reference aihelp.Reference `json:"reference"`
}

// aiHelpAnswer builds the `help ai` answer from the tokens. Only the local
// flag `--json` selects the data form: a bare `json` names no section, so it
// keeps meaning what it always meant, the summary.
func aiHelpAnswer(args []string) command.LocalAnswer {
	var diag bytes.Buffer
	if slices.Contains(args, flagJSON) {
		ref, err := aihelp.Build()
		if err != nil {
			return command.LocalAnswer{Code: reportAIHelpError(&diag, err), Diagnostic: diag.String()}
		}
		return command.LocalAnswer{Payload: referenceAnswer{Reference: ref}}
	}
	var out bytes.Buffer
	code := renderAIHelpDocument(&out, &diag, args)
	return command.LocalAnswer{Payload: command.Blob(out.Bytes()), Code: code, Diagnostic: diag.String()}
}

// renderAIHelpDocument writes the Markdown reference to w, its diagnostics to
// diag, and returns the exit code.
func renderAIHelpDocument(w, diag io.Writer, args []string) int {
	showCLI := hasSection(args, "cli")
	showAPI := hasSection(args, "api")
	showMCP := hasSection(args, "mcp")
	showDispatch := hasSection(args, "dispatch")
	showAll := hasSection(args, "all")

	if showAll {
		showCLI = true
		showAPI = true
		showMCP = true
		showDispatch = true
	}

	summaryOnly := !showCLI && !showAPI && !showMCP && !showDispatch

	rw := helpfmt.NewRenderWriter(w)
	rw.Line("# Ze AI Reference")
	rw.Line("# Registry-derived listings with hand-written recipes and guidance.")
	rw.Line("")

	if summaryOnly {
		if err := printSummary(rw); err != nil {
			return reportAIHelpError(diag, err)
		}
		return rw.ExitCode()
	}

	if showCLI {
		if err := printCLICommands(rw); err != nil {
			return reportAIHelpError(diag, err)
		}
	}
	if showAPI {
		if err := printAPICommands(rw); err != nil {
			return reportAIHelpError(diag, err)
		}
		printUpdateSyntax(rw)
		printFamilies(rw)
		printAIPlugins(rw)
		printPeerSelectors(rw)
		printFamilyAttributes(rw)
		printRIBPipeline(rw)
	}
	if showDispatch {
		if err := printDispatchKeys(rw); err != nil {
			return reportAIHelpError(diag, err)
		}
	}
	if showMCP {
		printMCPTools(rw)
	}

	// Recipes and errors are useful in any detailed view.
	if showCLI || showAPI || showMCP {
		if err := printServices(rw); err != nil {
			return reportAIHelpError(diag, err)
		}
		printRecipes(rw)
		printCommonErrors(rw)
	}
	if showCLI || showMCP {
		printMinimalConfig(rw)
	}
	return rw.ExitCode()
}

// reportAIHelpError writes a reference that could not be assembled to stderr
// and returns the exit code: a partial reference printed as if whole would
// read as the binary's real surface.
func reportAIHelpError(diag io.Writer, err error) int {
	var tb textbuf.Buffer
	tb.Str("error: ").Err(err).Byte('\n')
	diag.Write(tb.Bytes()) //nolint:errcheck // a best-effort diagnostic
	return 1
}

func printSummary(rw *helpfmt.RenderWriter) error {
	rw.Line("## Sections (use 'ze help ai <section>' for details)")
	rw.Line("")
	rw.Line("  cli       Registered CLI commands and their descriptions")
	rw.Line("  api       Registered daemon RPCs, update syntax, families, plugins")
	rw.Line("  mcp       MCP tools: ze_execute, ze_reference and generated command groups")
	rw.Line("  dispatch  Dispatch keys for daemon commands")
	rw.Line("  all       Everything")
	rw.Line("")

	regs := registry.All()
	var familyCount int
	seen := make(map[string]bool)
	for _, r := range regs {
		for _, f := range r.Families {
			if !seen[f] {
				seen[f] = true
				familyCount++
			}
		}
	}

	schemaReg, err := aihelp.SchemaRegistry()
	if err != nil {
		return err
	}
	rpcCount := len(schemaReg.ListRPCs(""))
	builtinCount := len(pluginserver.AllBuiltinRPCs())

	var tb textbuf.Buffer
	rw.Line(tb.Reset().Str("  ").Int(int64(len(regs))).Str(" plugins, ").Int(int64(familyCount)).Str(" address families").String())
	rw.Line(tb.Reset().Str("  ").Int(int64(rpcCount)).Str(" YANG RPCs, ").Int(int64(builtinCount)).Str(" builtin RPCs").String())
	rw.Line("  MCP tools: ze_execute, ze_reference + generated command groups; typed inputs where metadata supplies them")
	rw.Line("")
	rw.Line("## Quick Start")
	rw.Line("")
	rw.Line("  Daemon:  ze start config.conf --mcp 9718")
	rw.Line("  Stored:  ze start --mcp 9718 (after ze init and configuration)")
	rw.Line("  CLI:     ze cli")
	rw.Line("  Show:    ze cli -c \"show bgp\"")
	rw.Line("  Help:    ze help ai all")
	return nil
}

func printCLICommands(rw *helpfmt.RenderWriter) error {
	rw.Line("## CLI Subcommands")
	rw.Line("")
	rw.Line("  ze [global-flags] <command> [options]")
	rw.Line("")
	rw.Line("  Modes: [offline] no daemon needed  [daemon] requires running daemon  [setup] one-time setup")
	rw.Line("")
	rw.Line("  Global flags:")
	rw.Line("    -d, --debug            Enable debug logging")
	rw.Line("    -f <file>              Use filesystem directly, bypass blob store")
	rw.Line("    --plugin <name>        Load plugin before starting (repeatable)")
	rw.Line("    --mcp <port>           Start MCP server on 127.0.0.1:<port>")
	rw.Line("    --web <port>           Start web server on 0.0.0.0:<port>")
	rw.Line("    --web-only             Web UI only, no daemon (config editing only)")
	rw.Line("    --insecure-web         Disable web auth (forces 127.0.0.1)")
	rw.Line("    --pprof <addr:port>    Start pprof HTTP server")
	rw.Line("    -V, --version          Show version")
	rw.Line("")

	// CLI tree. The subcommand list is static text that matches the dispatcher
	// in cmd/ze/main.go. It changes rarely and is verified by functional tests.
	cmds, err := aihelp.CLISubcommands()
	if err != nil {
		return err
	}
	for _, c := range cmds {
		var tb textbuf.Buffer
		tb.Str("  ze ").PadRight(c.Name, 14).Str(" [").PadRight(c.Mode, 7).Str("] ").Str(c.ShortHelp)
		rw.Line(tb.Slice())
		if c.Subs != "" {
			tb.Reset()
			tb.Str("    ").Str(c.Subs)
			rw.Line(tb.Slice())
		}
	}
	rw.Line("")
	return nil
}

func printAPICommands(rw *helpfmt.RenderWriter) error {
	rw.Line("## Daemon API Commands (YANG RPCs)")
	rw.Line("")
	rw.Line("Format: wire-method (dispatch-key) description")
	rw.Line("")

	wireToPath, err := cli.WireToPath()
	if err != nil {
		return err
	}
	schemaReg, err := aihelp.SchemaRegistry()
	if err != nil {
		return err
	}

	rpcs := schemaReg.ListRPCs("")
	sort.Slice(rpcs, func(i, j int) bool {
		return rpcs[i].WireMethod < rpcs[j].WireMethod
	})

	var tb textbuf.Buffer
	for _, rpc := range rpcs {
		// The RPC description is the declared one-line summary, printed whole.
		desc := rpc.ShortHelp
		if desc == "" {
			desc = "(no description)"
		}

		ro := ""
		if cliPath := wireToPath[rpc.WireMethod]; cliPath != "" && pluginserver.IsReadOnlyPath(cliPath) {
			ro = " [read-only]"
		}

		dispatch := wireToPath[rpc.WireMethod]
		if dispatch == "" {
			rw.Line(tb.Reset().Str("  ").PadRight(rpc.WireMethod, 44).Byte(' ').PadRight("", 32).Byte(' ').Str(desc).Str(ro).String())
		} else {
			rw.Line(tb.Reset().Str("  ").PadRight(rpc.WireMethod, 44).Str(" (").PadRight(dispatch, 30).Str(") ").Str(desc).Str(ro).String())
		}
		for _, leaf := range rpc.Input {
			req := ""
			if leaf.Mandatory {
				req = " (REQUIRED)"
			}
			leafDesc := leaf.ShortHelp
			if leafDesc == "" {
				leafDesc = leaf.Type
			}
			rw.Line(tb.Reset().Str("    ").PadRight(leaf.Name, 24).Byte(' ').Str(leafDesc).Str(req).String())
		}
	}

	// Builtin RPCs without YANG metadata.
	shown := make(map[string]bool, len(rpcs))
	for _, rpc := range rpcs {
		shown[rpc.WireMethod] = true
	}

	builtins := pluginserver.AllBuiltinRPCs()
	sort.Slice(builtins, func(i, j int) bool {
		return builtins[i].WireMethod < builtins[j].WireMethod
	})

	for _, bi := range builtins {
		if shown[bi.WireMethod] {
			continue
		}
		help := bi.WireMethod
		ro := ""
		dispatch := wireToPath[bi.WireMethod]
		if dispatch == "" {
			rw.Line(tb.Reset().Str("  ").PadRight(bi.WireMethod, 44).Byte(' ').PadRight("", 32).Byte(' ').Str(help).Str(ro).String())
		} else {
			if pluginserver.IsReadOnlyPath(dispatch) {
				ro = " [read-only]"
			}
			rw.Line(tb.Reset().Str("  ").PadRight(bi.WireMethod, 44).Str(" (").PadRight(dispatch, 30).Str(") ").Str(help).Str(ro).String())
		}
	}
	rw.Line("")
	return nil
}

func printDispatchKeys(rw *helpfmt.RenderWriter) error {
	rw.Line("## Dispatch Keys (what you type)")
	rw.Line("")
	rw.Line("These are the strings accepted by the daemon dispatcher.")
	rw.Line("Use with: ze cli -c \"<dispatch-key>\"")
	rw.Line("")

	wireToPath, err := cli.WireToPath()
	if err != nil {
		return err
	}
	builtins := pluginserver.AllBuiltinRPCs()

	type entry struct {
		dispatch   string
		wireMethod string
	}

	var entries []entry
	for _, b := range builtins {
		path := wireToPath[b.WireMethod]
		if path == "" {
			continue
		}
		entries = append(entries, entry{dispatch: path, wireMethod: b.WireMethod})
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].dispatch < entries[j].dispatch
	})

	var tb textbuf.Buffer
	rw.Line(tb.Reset().Str("  ").PadRight("DISPATCH KEY", 40).Byte(' ').Str("WIRE METHOD").String())
	for _, e := range entries {
		rw.Line(tb.Reset().Str("  ").PadRight(e.dispatch, 40).Byte(' ').Str(e.wireMethod).String())
	}
	rw.Line("")
	return nil
}

func printUpdateSyntax(rw *helpfmt.RenderWriter) {
	rw.Line("## Update Text Syntax")
	rw.Line("")
	rw.Line("  send bgp <selector> update text [attributes] nlri <action> <prefix>...           (IPv4 unicast)")
	rw.Line("  send bgp <selector> update text [attributes] mp <family> <action> <nlri>...    (MP_REACH/MP_UNREACH)")
	rw.Line("")
	rw.Line("  Selectors:  * (all), <ip-address>, <peer-name>")
	rw.Line("  Actions:    add <prefix>, del <prefix>, eor")
	rw.Line("")
	rw.Line("  Attributes (common):")
	rw.Line("    origin <igp|egp|incomplete>")
	rw.Line("    next-hop <ip-address>             (alias: nhop)")
	rw.Line("    local-preference <N>")
	rw.Line("    med <N>")
	rw.Line("    as-path [<asn> ...]")
	rw.Line("    community <value>                 (e.g. 65000:100, no-export)")
	rw.Line("    large-community <value>           (e.g. 65000:100:200)")
	rw.Line("    extended-community <value>")
	rw.Line("")
	rw.Line("  Attributes (family-specific):")
	rw.Line("    path-id <N>                       (ADD-PATH path identifier)")
	rw.Line("    rd <value>                        (Route Distinguisher for VPN)")
	rw.Line("    label <N>                         (MPLS label for labeled/VPN)")
	rw.Line("")
	rw.Line("  Example:")
	rw.Line("    send bgp * update text origin igp next-hop 1.1.1.1 local-preference 100 nlri add 10.0.0.0/24")
	rw.Line("")
}

func printFamilies(rw *helpfmt.RenderWriter) {
	rw.Line("## Address Families")
	rw.Line("")

	families := make(map[string][]string)
	for _, reg := range registry.All() {
		for _, fam := range reg.Families {
			families[fam] = append(families[fam], reg.Name)
		}
	}

	// Builtin families (engine, not registered by plugins).
	for _, fam := range family.RegisteredFamilyNames() {
		if _, ok := families[fam]; !ok {
			families[fam] = []string{"builtin"}
		}
	}

	sorted := make([]string, 0, len(families))
	for f := range families {
		sorted = append(sorted, f)
	}
	slices.Sort(sorted)

	var tb textbuf.Buffer
	for _, fam := range sorted {
		plugins := families[fam]
		rw.Line(tb.Reset().Str("  ").PadRight(fam, 24).Str(" (").Str(textbuf.Join(plugins, ", ")).Byte(')').String())
	}
	rw.Line("")
}

func printAIPlugins(rw *helpfmt.RenderWriter) {
	rw.Line("## Plugins")
	rw.Line("")

	regs := registry.All()
	sort.Slice(regs, func(i, j int) bool {
		return regs[i].Name < regs[j].Name
	})

	var tb textbuf.Buffer
	for _, reg := range regs {
		rw.Line(tb.Reset().Str("  ").PadRight(reg.Name, 24).Byte(' ').Str(reg.Description).String())
		if len(reg.RFCs) > 0 {
			rw.Line(tb.Reset().Str("    RFCs: ").Str(textbuf.Join(reg.RFCs, ", ")).String())
		}
		if len(reg.Families) > 0 {
			rw.Line(tb.Reset().Str("    Families: ").Str(textbuf.Join(reg.Families, ", ")).String())
		}
	}
	rw.Line("")
}

func printMCPTools(rw *helpfmt.RenderWriter) {
	rw.Line("## MCP Tools (via --mcp <port>)")
	rw.Line("")
	rw.Line("  Start: ze start --mcp <port> <config>  or  ze --mcp <port> -")
	rw.Line("  Connect: POST http://127.0.0.1:<port>/mcp with a JSON-RPC body")
	rw.Line("")
	rw.Line("  Protocol revision 2026-07-28 (the only one accepted). Stateless: every")
	rw.Line("  message is its own POST, with no initialize handshake and no session.")
	rw.Line("")
	rw.Line("  Required on every POST:")
	rw.Line("    MCP-Protocol-Version: 2026-07-28   header, must match the _meta version")
	rw.Line("    Mcp-Method: <method>               header, must match the body's method")
	rw.Line("    Mcp-Name: <params.name>            header, tools/call + prompts/get")
	rw.Line("    Mcp-Name: <params.uri>             header, resources/read")
	rw.Line(`    params._meta["io.modelcontextprotocol/protocolVersion"]    (required)`)
	rw.Line(`    params._meta["io.modelcontextprotocol/clientCapabilities"] (required, {} is valid)`)
	rw.Line("")
	rw.Line("  Generated tools read the live daemon command list at tools/list time.")
	rw.Line("  Groups with named actions expose an action enum. YANG RPC input metadata")
	rw.Line("  supplies typed parameters; groups without typed inputs use an arguments string.")
	rw.Line("")
	rw.Line("  Handcrafted tools:")
	rw.Line("  ze_execute          Dispatch a daemon command within the caller's permissions")
	rw.Line("    command           Daemon command string; required unless form-mode elicitation is declared")
	rw.Line("")
	rw.Line("  ze_reference        Full AI reference for this daemon (same as 'ze help ai --json')")
	rw.Line("")
	rw.Line("  Call server/discover first to learn the supported versions and capabilities,")
	rw.Line("  then tools/list against a live daemon for the full tool inventory.")
	rw.Line("")
	rw.Line("  JSON-RPC Example (headers shown above are required and not repeated here):")
	rw.Line(`    {"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ze_execute",`)
	rw.Line(`     "arguments":{"command":"show bgp"},`)
	rw.Line(`     "_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",`)
	rw.Line(`              "io.modelcontextprotocol/clientCapabilities":{}}}}`)
	rw.Line("")
	rw.Line("  Every successful result carries resultType:\"complete\" and")
	rw.Line(`  _meta["io.modelcontextprotocol/serverInfo"].`)
	rw.Line("")
}

func printPeerSelectors(rw *helpfmt.RenderWriter) {
	rw.Line("## Peer Selectors")
	rw.Line("")
	rw.Line("  Most commands accept a peer selector to target specific peers.")
	rw.Line("  The reactor resolves selectors in priority order:")
	rw.Line("")
	rw.Line("  *                All peers (default when omitted)")
	rw.Line("  192.168.1.1      Exact IP address")
	rw.Line("  my-peer          Peer name (from config, takes priority over IP)")
	rw.Line("  as65001          All peers with remote AS 65001 (case-insensitive)")
	rw.Line("  10.0.0.*         IP glob pattern (per-octet wildcard)")
	rw.Line("  !192.168.1.1     Exclusion: all peers except this one")
	rw.Line("  10.0.0.1,10.0.0.2  Comma-separated list (RIB commands only)")
	rw.Line("")
}

func printFamilyAttributes(rw *helpfmt.RenderWriter) {
	rw.Line("## Family-Specific Attributes")
	rw.Line("")
	rw.Line("  Some update text attributes only apply to specific address families:")
	rw.Line("")
	rw.Line("  path-id <N>        ADD-PATH peers only (any family, requires ADD-PATH capability)")
	rw.Line("  rd <value>         VPN families: ipv4/mpls-vpn, ipv6/mpls-vpn, l2vpn/evpn, l2vpn/vpls")
	rw.Line("  label <N>          Labeled/VPN: ipv4/mpls-label, ipv6/mpls-label, */vpn")
	rw.Line("")
}

//nolint:dupl // authored text, one rw.Line per line; printCommonErrors has the same shape and different text
func printRIBPipeline(rw *helpfmt.RenderWriter) {
	rw.Line("## RIB Show Pipeline")
	rw.Line("")
	rw.Line("  show bgp rib [| scope] [| limit <key> <value> ...] [| reduction]")
	rw.Line("  show bgp rib | best [| limit <key> <value> ...] [| reduction]")
	rw.Line("  show bgp rib | limit protocol <protocol> [| limit <key> <value> ...] [| reduction]")
	rw.Line("")
	rw.Line("  Every choice is a pipe operation, typed after a pipe, never an argument.")
	rw.Line("  `show command help <command>` lists the operations each command takes.")
	rw.Line("")
	rw.Line("  Scopes (one, at any position):")
	rw.Line("    | received                  Adj-RIB-In only")
	rw.Line("    | sent, | advertised        Adj-RIB-Out only")
	rw.Line("    | sent-received             Both (default)")
	rw.Line("    | adj-rib-in, | pre-policy  Pre-policy Adj-RIB-In")
	rw.Line("    | best                      Best paths only")
	rw.Line("")
	rw.Line("  Filters (chainable):")
	rw.Line("    | limit peer <selector>     Routes of the matching peers")
	rw.Line("    | limit family <afi/safi>   Address family (e.g. ipv4/unicast)")
	rw.Line("    | limit protocol <protocol> Protocol source (e.g. bmp)")
	rw.Line("    | limit prefix <pattern>    Prefix text match (e.g. 192.168); also matches longer prefixes")
	rw.Line("    | limit covering <address>  Received routes whose prefix contains the address, most specific first")
	rw.Line("    | limit exact <prefix>      Received routes of exactly that prefix (e.g. 10.0.0.0/8)")
	rw.Line("    | limit path <pattern>      AS-path: 64501 (anywhere), ^64501 (anchored), 64501,64502 (contiguous)")
	rw.Line("    | limit community <value>   Exact community match (e.g. 65000:100)")
	rw.Line("    | match <text>              Case-insensitive substring across all fields")
	rw.Line("")
	rw.Line("  Reductions:")
	rw.Line("    | count                     Return {\"count\": N} instead of routes")
	rw.Line("    | first N, | last N         Keep N routes")
	rw.Line("    | histogram                 Routes by family and prefix length")
	rw.Line("    | graph                     AS-path topology")
	rw.Line("    | reason                    Why each best path won (show bgp rib | best only)")
	rw.Line("")
	rw.Line("  Examples:")
	rw.Line("    show bgp rib | received | limit family ipv4/unicast")
	rw.Line("    show bgp rib | limit peer 192.0.2.1 | received | count")
	rw.Line("    show bgp rib | sent | limit prefix 10.0 | count")
	rw.Line("    show bgp rib | received | limit covering 192.0.2.1")
	rw.Line("    show bgp rib | received | limit exact 192.0.2.0/24")
	rw.Line("    show bgp rib | received | limit community 65000:100 | limit path ^64501")
	rw.Line("    show bgp rib | adj-rib-in | limit peer 192.0.2.1")
	rw.Line("    show bgp rib | best | limit family ipv4/unicast | json")
	rw.Line("")
}

// printServices generates the Services section from YANG conf modules.
// It walks all registered YANG modules looking for environment containers,
// extracts leaves with their types and defaults, and matches env vars.
func printServices(rw *helpfmt.RenderWriter) error {
	rw.Line("## Services (from YANG environment containers)")
	rw.Line("")
	rw.Line("  Optional services started alongside the BGP daemon.")
	rw.Line("  Enable via config block or CLI flag. Web UI requires ze init (blob storage).")
	rw.Line("")

	services, err := aihelp.Services()
	if err != nil {
		return err
	}
	if len(services) == 0 {
		rw.Line("  (no services found)")
		rw.Line("")
		return nil
	}

	// CLI flag mapping: service name -> flag syntax. The flags are parsed by
	// `ze start` in cmd/ze (ze_core_start.go, helpMCPPortOption), a package
	// this one cannot import, so the spelling is copied from there.
	cliFlags := map[string]string{
		"web": "--web <port>  --web-only  --insecure-web",
		"mcp": "--mcp <port>",
	}

	for _, svc := range services {
		desc := svc.ShortHelp
		if desc == "" {
			desc = svc.Name
		}
		var tb textbuf.Buffer
		tb.Str("  ").Str(svc.Name).Str(": ").Str(desc)
		rw.Line(tb.Slice())

		if flag, ok := cliFlags[svc.Name]; ok {
			tb.Reset()
			tb.Str("    CLI flag:  ").Str(flag)
			rw.Line(tb.Slice())
		}

		// Config syntax from leaves.
		tb.Reset()
		tb.Str("    Config:    environment { ").Str(svc.Name).Str(" {")
		for _, leaf := range svc.Leaves {
			if leaf.Default != "" {
				tb.Byte(' ').Str(leaf.Name).Byte(' ').Str(leaf.Default).Byte(';')
			}
		}
		tb.Str(" } }")
		rw.Line(tb.Slice())

		// Leaf details.
		for _, leaf := range svc.Leaves {
			def := ""
			if leaf.Default != "" {
				var dtb textbuf.Buffer
				def = dtb.Str(" (default: ").Str(leaf.Default).Byte(')').String()
			}
			desc := leaf.ShortHelp
			if desc == "" {
				desc = leaf.Type
			}
			tb.Reset()
			tb.Str("    ").PadRight(leaf.Name, 20).Byte(' ').Str(desc).Str(def)
			rw.Line(tb.Slice())
		}

		// Env vars.
		if len(svc.EnvVars) > 0 {
			tb.Reset()
			tb.Str("    Env vars:  ").Str(textbuf.Join(svc.EnvVars, ", "))
			rw.Line(tb.Slice())
		}

		rw.Line("")
	}
	return nil
}

func printRecipes(rw *helpfmt.RenderWriter) {
	rw.Line("## Recipes")
	rw.Line("")
	rw.Line("  First start from a new persistent store (init prompts for credentials):")
	rw.Line("    ze init && ze start --mcp 9718")
	rw.Line("")
	rw.Line("  Start with a config file:")
	rw.Line("    ze config validate example.conf && ze start example.conf --mcp 9718")
	rw.Line("")
	rw.Line("  Announce a route (CLI):")
	rw.Line("    ze cli -c \"send bgp * update text origin igp next-hop 1.1.1.1 nlri add 10.0.0.0/24\"")
	rw.Line("")
	rw.Line("  Announce a route (MCP; POST to /mcp with the headers from the MCP Tools section):")
	rw.Line("    {\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"ze_execute\",")
	rw.Line("     \"arguments\":{\"command\":\"send bgp * update text origin igp next-hop 1.1.1.1 nlri add 10.0.0.0/24\"},")
	rw.Line("     \"_meta\":{\"io.modelcontextprotocol/protocolVersion\":\"2026-07-28\",")
	rw.Line("              \"io.modelcontextprotocol/clientCapabilities\":{}}}}")
	rw.Line("")
	rw.Line("  Check peer state:")
	rw.Line("    ze cli -c \"show bgp\"")
	rw.Line("    ze cli -c \"show bgp | extensive\"")
	rw.Line("    ze cli -c \"show bgp | limit peer test-peer | extensive\"")
	rw.Line("")
	rw.Line("  Show RIB:")
	rw.Line("    ze cli -c \"show bgp rib | received | limit family ipv4/unicast\"")
	rw.Line("    ze cli -c \"show bgp rib | best\"")
	rw.Line("")
	rw.Line("  Monitor the live peer dashboard (interactive CLI):")
	rw.Line("    ze cli")
	rw.Line("    monitor bgp")
	rw.Line("")
	rw.Line("  Flush queued updates, then reset one peer session (Cease subcode 4):")
	rw.Line("    ze cli -c \"request peer 10.0.0.1 flush\"")
	rw.Line("    ze cli -c \"request peer 10.0.0.1 teardown 4\"")
	rw.Line("")
	rw.Line("  Test without a real peer:")
	rw.Line("    le test peer --mode sink --port 1179 --asn 65001")
	rw.Line("")
}

//nolint:dupl // authored text, one rw.Line per line; printRIBPipeline has the same shape and different text
func printCommonErrors(rw *helpfmt.RenderWriter) {
	rw.Line("## Common Errors")
	rw.Line("")
	rw.Line("  Family filter ipv4-unicast matches no routes because family names use afi/safi. Write:")
	rw.Line("    ze cli -c \"show bgp rib | received | limit family ipv4/unicast\"")
	rw.Line("")
	rw.Line("  Peer not found: the selector matches no configured peer. Find the address or name:")
	rw.Line("    ze cli -c \"show bgp\"")
	rw.Line("")
	rw.Line("  Database already exists: init refuses to replace an existing store. Start from it:")
	rw.Line("    ze start")
	rw.Line("  If replacement is intended, this moves the old store to .replaced-<date> and prompts:")
	rw.Line("    ze init --force")
	rw.Line("")
	rw.Line("  SSH connection refused: no listener accepted the connection at the selected address.")
	rw.Line("  Check the CLI address and port; if the daemon is stopped, start it:")
	rw.Line("    ze start")
	rw.Line("")
	rw.Line("  Empty route section: an add or del operation needs a prefix. For an IPv4 announcement:")
	rw.Line("    ze cli -c \"send bgp * update text origin igp next-hop 1.1.1.1 nlri add 10.0.0.0/24\"")
	rw.Line("")
	rw.Line("  Unknown command: the supplied path is not registered. Read this binary's command catalog:")
	rw.Line("    ze help command")
	rw.Line("")
	rw.Line("  Web server disabled because its persistent store is unavailable: web credentials need that store.")
	rw.Line("  Initialize a new store, then start the web listener:")
	rw.Line("    ze init && ze start --web 3443")
	rw.Line("")
}

func printMinimalConfig(rw *helpfmt.RenderWriter) {
	rw.Line("## Minimal Config")
	rw.Line("")
	rw.Line("  bgp {")
	rw.Line("      router-id 10.0.0.1")
	rw.Line("      local {")
	rw.Line("          as 65000")
	rw.Line("      }")
	rw.Line("      peer test-peer {")
	rw.Line("          remote {")
	rw.Line("              ip 10.0.0.2")
	rw.Line("              as 65001")
	rw.Line("          }")
	rw.Line("          local {")
	rw.Line("              ip 10.0.0.1")
	rw.Line("          }")
	rw.Line("          family {")
	rw.Line("              ipv4/unicast")
	rw.Line("          }")
	rw.Line("      }")
	rw.Line("  }")
	rw.Line("")
	rw.Line("  Validate: ze config validate <file>")
	rw.Line("  Start:    ze <file>  or  ze start (from database)")
	rw.Line("")
}

// printReference writes the reference as indented JSON to w and returns the
// exit code. Writes route through a RenderWriter so a broken pipe yields a
// non-zero exit.
func printReference(w, diag io.Writer, answer *referenceAnswer) int {
	rw := helpfmt.NewRenderWriter(w)
	enc := json.NewEncoder(rw)
	enc.SetIndent("", "  ")
	if err := enc.Encode(answer.Reference); err != nil {
		return reportAIHelpError(diag, err)
	}
	return rw.ExitCode()
}

// hasSection reports whether an AI-help section was requested. It accepts both
// the canonical positional form ("api", from "ze help ai api") and the legacy
// flag form ("--api", from "ze help --ai --api").
func hasSection(args []string, name string) bool {
	for _, a := range args {
		if strings.TrimLeft(a, "-") == name {
			return true
		}
	}
	return false
}
