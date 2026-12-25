// Design: docs/guide/mcp/overview.md -- AI help reference generator

package help

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aihelp"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The section words of `help ai`, the leaves ze-help-cmd.yang declares on
// `show command reference`.
const (
	sectionCLI      = "cli"
	sectionAPI      = "api"
	sectionMCP      = "mcp"
	sectionDispatch = "dispatch"
	sectionAll      = "all"
)

// aiSections is every section `all` selects, in the order the page draws them.
var aiSections = []string{sectionCLI, sectionAPI, sectionDispatch, sectionMCP}

// errEmptyReference refuses a reference that holds nothing the page draws: a
// drawing of it would read as a binary with no command, rpc or service.
var errEmptyReference = errors.New("the reference holds no command, rpc or service to draw")

// answerAIHelp answers `help ai`: the reference this binary builds from its
// own registries and schemas (aihelp.Build), as DATA, so `| json` prints it and
// MCP's ze_reference returns the same reference. The Markdown page is the text
// drawing of that data (drawReference): its listings come from the answer
// alone, and its recipes and explanatory text are authored here and must
// change when the commands they describe do.
//
// Section words narrow the reference to the fields their part of the page
// draws, and the page draws those sections:
//
//	ze help ai           the whole reference, drawn as a summary with counts
//	ze help ai cli       CLI subcommands (ze bgp, ze config, ...)
//	ze help ai api       Daemon API commands (YANG RPCs), families, plugins
//	ze help ai dispatch  Dispatch keys of the builtin commands
//	ze help ai mcp       MCP tools with parameters
//	ze help ai all       Everything
//
// The handler writes nothing, and a failed write (`ze help ai | head` closing
// the pipe) is the printing route's to report as a non-zero exit (render),
// never swallowed.
func answerAIHelp(validated command.ValidatedArgs) command.LocalAnswer {
	return aiHelpAnswer(validated.Tokens())
}

// referenceAnswer is the answer of `help ai`, under the envelope key its text
// drawing is registered on (keyReference).
type referenceAnswer struct {
	Reference referenceView `json:"command-reference"`
}

// referenceView is the reference narrowed to Sections. No section is the
// whole reference, which the page draws as the summary.
type referenceView struct {
	Sections []string `json:"sections,omitempty"`
	aihelp.Reference
}

// aiHelpAnswer builds the `help ai` answer from the tokens. No flag is read
// (rendering is the pipe's): the local route has refused every flag by name
// before this runs (command.RefuseUndeclaredFlags), the retired `--json` with
// the fix `help ai | json`. A bare `json` names no section, so it answers the
// whole reference.
func aiHelpAnswer(args []string) command.LocalAnswer {
	ref, err := aihelp.Build()
	if err != nil {
		var diag bytes.Buffer
		return command.LocalAnswer{Code: reportAIHelpError(&diag, err), Diagnostic: diag.String()}
	}
	sections := selectSections(args)
	return command.LocalAnswer{Payload: referenceAnswer{Reference: referenceView{
		Sections:  sections,
		Reference: narrowReference(&ref, sections),
	}}}
}

// selectSections answers the sections the words name, in page order; `all`
// names every one. No section answers nil.
func selectSections(args []string) []string {
	all := slices.Contains(args, sectionAll)
	var sections []string
	for _, name := range aiSections {
		if all || slices.Contains(args, name) {
			sections = append(sections, name)
		}
	}
	return sections
}

// narrowReference keeps the fields of ref the page draws for sections: the
// whole reference when no section is named.
func narrowReference(ref *aihelp.Reference, sections []string) aihelp.Reference {
	if len(sections) == 0 {
		return *ref
	}
	showCLI := slices.Contains(sections, sectionCLI)
	showAPI := slices.Contains(sections, sectionAPI)
	showMCP := slices.Contains(sections, sectionMCP)
	var narrowed aihelp.Reference
	if showCLI {
		narrowed.Commands = ref.Commands
	}
	if showAPI {
		narrowed.Notifications = ref.Notifications
		narrowed.Plugins = ref.Plugins
		narrowed.Families = ref.Families
		narrowed.BuiltinFamilies = ref.BuiltinFamilies
	}
	if showAPI || slices.Contains(sections, sectionDispatch) {
		narrowed.RPCs = ref.RPCs
		narrowed.DispatchKeys = ref.DispatchKeys
	}
	if showCLI || showAPI || showMCP {
		narrowed.Services = ref.Services
	}
	return narrowed
}

// drawReference is the text drawing of a `help ai` answer, registered under
// keyReference: it draws the Markdown page from the answer's JSON alone, so
// every route that renders the answer as text prints the page the local
// `ze help ai` prints.
func drawReference(answer json.RawMessage) (string, error) {
	var view referenceView
	if err := json.Unmarshal(answer, &view); err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := drawReferencePage(helpfmt.NewRenderWriter(&out), &view); err != nil {
		return "", err
	}
	return out.String(), nil
}

// drawReferencePage writes the Markdown page of view to rw. A failed write is
// rw's to report (ExitCode); the error is a reference with nothing to draw.
func drawReferencePage(rw *helpfmt.RenderWriter, view *referenceView) error {
	if len(view.Commands) == 0 && len(view.RPCs) == 0 && len(view.Services) == 0 {
		return errEmptyReference
	}
	rw.Line("# Ze AI Reference")
	rw.Line("# Registry-derived listings with hand-written recipes and guidance.")
	rw.Line("")

	if len(view.Sections) == 0 {
		drawSummary(rw, &view.Reference)
		return nil
	}
	showCLI := slices.Contains(view.Sections, sectionCLI)
	showAPI := slices.Contains(view.Sections, sectionAPI)
	showMCP := slices.Contains(view.Sections, sectionMCP)

	if showCLI {
		drawCLICommands(rw, view.Commands)
	}
	if showAPI {
		drawAPICommands(rw, &view.Reference)
		printUpdateSyntax(rw)
		drawFamilies(rw, &view.Reference)
		drawPlugins(rw, view.Plugins)
		printPeerSelectors(rw)
		printFamilyAttributes(rw)
		printRIBPipeline(rw)
	}
	if slices.Contains(view.Sections, sectionDispatch) {
		drawDispatchKeys(rw, &view.Reference)
	}
	if showMCP {
		printMCPTools(rw)
	}

	// Recipes and errors are useful in any detailed view.
	if showCLI || showAPI || showMCP {
		drawServices(rw, view.Services)
		printRecipes(rw)
		printCommonErrors(rw)
	}
	if showCLI || showMCP {
		printMinimalConfig(rw)
	}
	return nil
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

// drawSummary draws the page of the whole reference: the sections, the counts
// of what this binary carries, and a quick start.
func drawSummary(rw *helpfmt.RenderWriter, ref *aihelp.Reference) {
	rw.Line("## Sections (use 'ze help ai <section>' for details)")
	rw.Line("")
	rw.Line("  cli       Registered CLI commands and their descriptions")
	rw.Line("  api       Registered daemon RPCs, update syntax, families, plugins")
	rw.Line("  mcp       MCP tools: ze_execute, ze_reference and generated command groups")
	rw.Line("  dispatch  Dispatch keys for daemon commands")
	rw.Line("  all       Everything")
	rw.Line("")

	var modeled, builtin int64
	for i := range ref.RPCs {
		if ref.RPCs[i].Modeled {
			modeled++
		}
		if ref.RPCs[i].Builtin {
			builtin++
		}
	}

	var tb textbuf.Buffer
	rw.Line(tb.Reset().Str("  ").Int(int64(len(ref.Plugins))).Str(" plugins, ").Int(int64(len(ref.Families))).Str(" address families").String())
	rw.Line(tb.Reset().Str("  ").Int(modeled).Str(" YANG RPCs, ").Int(builtin).Str(" builtin RPCs").String())
	rw.Line("  MCP tools: ze_execute, ze_reference + generated command groups; typed inputs where metadata supplies them")
	rw.Line("")
	rw.Line("## Quick Start")
	rw.Line("")
	rw.Line("  Daemon:  ze start config.conf --mcp 9718 --mcp-secret <secret>")
	rw.Line("  Stored:  ze start --mcp 9718 --mcp-secret <secret> (after ze init and configuration)")
	rw.Line("  CLI:     ze cli")
	rw.Line("  Show:    ze cli -c \"show bgp\"")
	rw.Line("  Help:    ze help ai all")
}

func drawCLICommands(rw *helpfmt.RenderWriter, cmds []aihelp.CLICommand) {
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
	rw.Line("    --mcp <port>           Start MCP server on 127.0.0.1:<port> (requires a credential)")
	rw.Line("    --mcp-secret <secret>  Shared secret every MCP client must send")
	rw.Line("    --web <port>           Start web server on 0.0.0.0:<port>")
	rw.Line("    --web-only             Web UI only, no daemon (config editing only)")
	rw.Line("    --insecure-web         Disable web auth (forces 127.0.0.1)")
	rw.Line("    --pprof <addr:port>    Start pprof HTTP server")
	rw.Line("    -V, --version          Show version")
	rw.Line("")

	// The CLI tree is the reference's commands (aihelp.CLISubcommands): the
	// YANG verbs and the registered `ze <name>` roots.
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
}

// drawAPICommands lists the rpcs a YANG module declares, then the builtin
// methods no module documents, each in wire-method order (the reference's).
func drawAPICommands(rw *helpfmt.RenderWriter, ref *aihelp.Reference) {
	rw.Line("## Daemon API Commands (YANG RPCs)")
	rw.Line("")
	rw.Line("Format: wire-method (dispatch-key) description")
	rw.Line("")

	var tb textbuf.Buffer
	for i := range ref.RPCs {
		rpc := &ref.RPCs[i]
		if !rpc.Modeled {
			continue
		}
		// The RPC description is the declared one-line summary, printed whole.
		desc := rpc.ShortHelp
		if desc == "" {
			desc = "(no description)"
		}
		drawRPCLine(rw, &tb, rpc, ref.DispatchKeys[rpc.WireMethod], desc)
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

	// Builtin RPCs without YANG metadata: the method is their only text.
	for i := range ref.RPCs {
		rpc := &ref.RPCs[i]
		if rpc.Modeled {
			continue
		}
		drawRPCLine(rw, &tb, rpc, ref.DispatchKeys[rpc.WireMethod], rpc.WireMethod)
	}
	rw.Line("")
}

// drawRPCLine draws one rpc row: its method, its dispatch key when it has
// one, its description and its read-only mark.
func drawRPCLine(rw *helpfmt.RenderWriter, tb *textbuf.Buffer, rpc *aihelp.RPC, dispatch, desc string) {
	ro := ""
	if rpc.ReadOnly {
		ro = " [read-only]"
	}
	tb.Reset().Str("  ").PadRight(rpc.WireMethod, 44)
	if dispatch == "" {
		tb.Byte(' ').PadRight("", 32).Byte(' ')
	} else {
		tb.Str(" (").PadRight(dispatch, 30).Str(") ")
	}
	rw.Line(tb.Str(desc).Str(ro).String())
}

// drawDispatchKeys lists the dispatch key of every builtin method that has
// one, in key order.
func drawDispatchKeys(rw *helpfmt.RenderWriter, ref *aihelp.Reference) {
	rw.Line("## Dispatch Keys (what you type)")
	rw.Line("")
	rw.Line("These are the strings accepted by the daemon dispatcher.")
	rw.Line("Use with: ze cli -c \"<dispatch-key>\"")
	rw.Line("")

	type entry struct {
		dispatch   string
		wireMethod string
	}

	var entries []entry
	for i := range ref.RPCs {
		if !ref.RPCs[i].Builtin {
			continue
		}
		method := ref.RPCs[i].WireMethod
		path := ref.DispatchKeys[method]
		if path == "" {
			continue
		}
		entries = append(entries, entry{dispatch: path, wireMethod: method})
	}

	slices.SortFunc(entries, func(a, b entry) int {
		if order := strings.Compare(a.dispatch, b.dispatch); order != 0 {
			return order
		}
		return strings.Compare(a.wireMethod, b.wireMethod)
	})

	var tb textbuf.Buffer
	rw.Line(tb.Reset().Str("  ").PadRight("DISPATCH KEY", 40).Byte(' ').Str("WIRE METHOD").String())
	for _, e := range entries {
		rw.Line(tb.Reset().Str("  ").PadRight(e.dispatch, 40).Byte(' ').Str(e.wireMethod).String())
	}
	rw.Line("")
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

// drawFamilies lists every address family with the plugins that handle it,
// or `builtin` for one only the engine registers.
func drawFamilies(rw *helpfmt.RenderWriter, ref *aihelp.Reference) {
	rw.Line("## Address Families")
	rw.Line("")

	families := make(map[string][]string)
	for i := range ref.Plugins {
		for _, fam := range ref.Plugins[i].Families {
			families[fam] = append(families[fam], ref.Plugins[i].Name)
		}
	}

	// Builtin families (engine, not registered by plugins).
	for _, fam := range ref.BuiltinFamilies {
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

// drawPlugins lists every plugin in name order with its RFCs and families.
func drawPlugins(rw *helpfmt.RenderWriter, plugins []aihelp.Plugin) {
	rw.Line("## Plugins")
	rw.Line("")

	regs := slices.Clone(plugins)
	slices.SortStableFunc(regs, func(a, b aihelp.Plugin) int {
		return strings.Compare(a.Name, b.Name)
	})

	var tb textbuf.Buffer
	for i := range regs {
		reg := &regs[i]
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
	rw.Line("  Start: ze start --mcp <port> --mcp-secret <secret> <config>  or  ze --mcp <port> --mcp-secret <secret> -")
	rw.Line("  Credential: --mcp-secret, ZE_MCP_SECRET or environment mcp in the config.")
	rw.Line("  Without one, Ze opens no MCP listener, on 127.0.0.1 either.")
	rw.Line("  Connect: POST http://127.0.0.1:<port>/mcp with a JSON-RPC body")
	rw.Line("")
	rw.Line("  Protocol revision 2026-07-28 (the only one accepted). Stateless: every")
	rw.Line("  message is its own POST, with no initialize handshake and no session.")
	rw.Line("")
	rw.Line("  Required on every POST:")
	rw.Line("    Authorization: Bearer <token>      header, a request without it gets HTTP 401")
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
	rw.Line("  ze_reference        Full AI reference for this daemon (the one 'ze help ai | json' prints)")
	rw.Line("")
	rw.Line("  Call server/discover first to learn the supported versions and capabilities,")
	rw.Line("  then tools/list against a live daemon for the full tool inventory.")
	rw.Line("")
	rw.Line("  JSON-RPC Example (headers shown above are required and not repeated here):")
	rw.Line(`    {"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ze_execute",`)
	rw.Line(`     "arguments":{"command":"show bgp peer"},`)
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
	rw.Line("  show rib bgp [| limit <key> <value> ...] [| scope] [| reduction]")
	rw.Line("  show rib bgp [| limit <key> <value> ...] | best [| reduction]")
	rw.Line("  show rib bmp [| limit <key> <value> ...] [| reduction]")
	rw.Line("")
	rw.Line("  show rib <protocol> is show rib | limit protocol <protocol>: that protocol's own table.")
	rw.Line("  Every choice is a pipe operation, typed after a pipe, never an argument.")
	rw.Line("  Every | limit comes before the views: a | limit typed after a view is refused.")
	rw.Line("  `show command help <command>` lists the operations each command takes.")
	rw.Line("")
	rw.Line("  Scopes (one, after every | limit):")
	rw.Line("    | received                  Adj-RIB-In only (default)")
	rw.Line("    | advertised                Adj-RIB-Out only")
	rw.Line("    | sent-received             Both")
	rw.Line("    | adj-rib-in, | pre-policy  Pre-policy Adj-RIB-In")
	rw.Line("    | best                      Best paths only")
	rw.Line("")
	rw.Line("  Filters (chainable):")
	rw.Line("    | limit peer <selector>     Routes of the matching peers")
	rw.Line("    | limit asn <asn>           Routes learned from the peers of that remote AS")
	rw.Line("    | limit family <afi/safi>   Address family (e.g. ipv4/unicast)")
	rw.Line("    | limit origin <origin>     ORIGIN attribute: igp, egp or incomplete")
	rw.Line("    | limit rpki <state>        RPKI validation state: valid, invalid or not-found")
	rw.Line("    | limit stale <level>       Stale paths: gr or llgr")
	rw.Line("    | limit prefix <pattern>    Prefix text match (e.g. 192.168); also matches longer prefixes")
	rw.Line("    | limit longest-match <ip>  Received paths of the most specific prefix containing the address, best marked")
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
	rw.Line("    | reason                    Why each best path won (show rib bgp | best only)")
	rw.Line("")
	rw.Line("  Examples:")
	rw.Line("    show rib bgp | limit family ipv4/unicast | received")
	rw.Line("    show rib bgp | limit peer 192.0.2.1 | received | count")
	rw.Line("    show rib bgp | limit prefix 10.0 | advertised | count")
	rw.Line("    show rib bgp | limit covering 192.0.2.1 | received")
	rw.Line("    show rib bgp | limit exact 192.0.2.0/24 | received")
	rw.Line("    show rib bgp | limit community 65000:100 | limit path ^64501 | received")
	rw.Line("    show rib bgp | limit peer 192.0.2.1 | adj-rib-in")
	rw.Line("    show rib bgp | limit family ipv4/unicast | best | json")
	rw.Line("    show rib bmp | limit family ipv4/unicast")
	rw.Line("    show rib rpf family ipv4/unicast address 192.0.2.1")
	rw.Line("")
}

// drawServices draws the Services section from the reference's services: the
// YANG environment containers with their leaves, types, defaults and env vars
// (aihelp.Services).
func drawServices(rw *helpfmt.RenderWriter, services []aihelp.Service) {
	rw.Line("## Services (from YANG environment containers)")
	rw.Line("")
	rw.Line("  Optional services started alongside the BGP daemon.")
	rw.Line("  Enable via config block or CLI flag. Web UI requires ze init (blob storage).")
	rw.Line("")

	if len(services) == 0 {
		rw.Line("  (no services found)")
		rw.Line("")
		return
	}

	// CLI flag mapping: service name -> flag syntax. The flags are parsed by
	// `ze start` in cmd/ze (ze_core_start.go, helpMCPPortOption), a package
	// this one cannot import, so the spelling is copied from there.
	cliFlags := map[string]string{
		"web": "--web <port>  --web-only  --insecure-web",
		"mcp": "--mcp <port>  --mcp-secret <secret>",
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
}

func printRecipes(rw *helpfmt.RenderWriter) {
	rw.Line("## Recipes")
	rw.Line("")
	rw.Line("  First start from a new persistent store (init prompts for credentials):")
	rw.Line("    ze init && ze start --mcp 9718 --mcp-secret <secret>")
	rw.Line("")
	rw.Line("  Start with a config file:")
	rw.Line("    ze config validate example.conf && ze start example.conf --mcp 9718 --mcp-secret <secret>")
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
	rw.Line("    ze cli -c \"show bgp peer\"")
	rw.Line("    ze cli -c \"show bgp peer | limit name test-peer\"")
	rw.Line("")
	rw.Line("  Show RIB:")
	rw.Line("    ze cli -c \"show rib bgp | limit family ipv4/unicast | received\"")
	rw.Line("    ze cli -c \"show rib bgp | best\"")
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
	rw.Line("    ze cli -c \"show rib bgp | limit family ipv4/unicast | received\"")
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

// printReferencePage draws the page of a `help ai` answer on w, the local
// route's rendering, and returns the exit code: 1 when a write to w fails, so
// `ze help ai | head` closing the pipe never reads as a whole page.
func printReferencePage(w, diag io.Writer, answer *referenceAnswer) int {
	rw := helpfmt.NewRenderWriter(w)
	if err := drawReferencePage(rw, &answer.Reference); err != nil {
		return reportAIHelpError(diag, err)
	}
	return rw.ExitCode()
}
