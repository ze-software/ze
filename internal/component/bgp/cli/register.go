// Design: docs/architecture/api/commands.md — bgp command ownership
//
// Register the `bgp` root command and its `show bgp decode` / `show bgp encode`
// offline shortcuts with the importable command registry. This is the owner
// package: the offline BGP tools CLI lives with internal/component/bgp, not
// under cmd/ze.

// codegen:skip -- cmd/ze/dispatch_bgp.go carries the import. The skip was made because
// the harness registered a `bgp` SUITE root of its own and linked plugin/all, so
// a generated blank import put two `bgp` roots in one binary and
// MustRegisterRootHandler panicked at init. Since the harness became
// `le test <name>` (spec-le-subject-first-command-tree, D-8) it registers
// no root, so that collision no longer exists; the skip stands until the
// composition root is regenerated without it.

package cli

import (
	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"

	// init() registers the show bgp decode/encode YANG module (ze-bgp-tools-cmd).
	_ "github.com/ze-software/ze/internal/component/bgp/cli/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Subcommand tokens accepted by Run (main.go). One name for each token, so the
// switch, the suggestion list, and the hint map cannot drift apart.
const (
	bgpCmdDecode = "decode"
	bgpCmdEncode = "encode"
	bgpCmdPlugin = "plugin"
	bgpCmdHelp   = "help"
)

// bgpModeOffline labels commands that do not need a running daemon.
const bgpModeOffline = "offline"

// bgpCommands lists the bare user-facing subcommand names, kept in sync with
// the switch cases in Run (main.go). Used for suggestion matching and as the
// basis for the Subs string.
var bgpCommands = []string{bgpCmdDecode, bgpCmdEncode, bgpCmdPlugin}

// bgpSubHints maps each command to its argument hint for display. Commands with
// no arguments are omitted.
var bgpSubHints = map[string]string{
	bgpCmdDecode: "decode <hex> | decode - | decode pcap <file>",
	bgpCmdEncode: "encode <route>",
}

// subcommands returns the user-facing subcommand list as a comma-separated
// string. Each entry includes its argument hint where applicable.
func subcommands() string {
	display := make([]string, len(bgpCommands))
	for i, cmd := range bgpCommands {
		if hint, ok := bgpSubHints[cmd]; ok {
			display[i] = hint
		} else {
			display[i] = cmd
		}
	}
	return textbuf.Join(display, ", ")
}

func init() {
	// Publish the hex-packet decoder through the leaf registry seam so the web
	// tool page can decode in-process without cmd/ze/hub importing this
	// package (which would pin internal/component/bgp into every binary).
	// The web tool names no plugin, so the registered decoders alone answer.
	pluginreg.SetPacketDecoder(func(hexStr, msgType, family string, outputJSON bool) (string, error) {
		return decodeHexPacket(nil, hexStr, msgType, family, outputJSON)
	})

	registry.MustRegisterRootHandler("bgp", func(_ *registry.RuntimeContext, args []string) int {
		return Run(args)
	}, registry.Meta{
		ShortHelp: "BGP protocol tools",
		Mode:      bgpModeOffline,
		Section:   registry.SectionSystem,
		Subs:      subcommands(),
	})
	// The paths are literals because the YANG contract gate reads them from
	// this source (internal/le/doc/yangcontract); pathDecode and pathEncode
	// spell the same paths for the refusals that name them.
	// Both commands answer DATA, so their answers reach the pipe layer; the
	// drawings give the text route the output these tools always printed.
	command.MustRegisterTextRenderer(keyDecode, drawDecodeText)
	command.MustRegisterTextRenderer(keyEncode, drawEncodeText)
	command.RegisterShape([]string{pathDecode, pathEncode}, command.ShapeDoc)
	command.RegisterAddressFields([]string{pathDecode, pathEncode})
	command.MustRegisterLocalData("show bgp decode", dataDecode, registry.Meta{
		ShortHelp: "Decode a hex-encoded BGP message into readable JSON.",
		Mode:      bgpModeOffline,
	}, command.RenderLocalAnswer)
	command.MustRegisterLocalData("show bgp encode", dataEncode, registry.Meta{
		ShortHelp: "Turn a route announcement into wire-format hex.",
		Mode:      bgpModeOffline,
	}, command.RenderLocalAnswer)

	// Each tool's flags are declared once and keyed by both paths an operator
	// types them after: the local-data path the local routes judge
	// (`ze show bgp decode`) and the root spelling (`ze bgp decode`), so
	// completion offers them on both and a flag neither declares is refused by
	// name (command.RefuseUndeclaredFlags) instead of reaching the flag parser.
	registry.RegisterCommandFlags(pathDecode, decodeFlags)
	registry.RegisterCommandFlags("bgp "+bgpCmdDecode, decodeFlags)
	registry.RegisterCommandFlags(pathEncode, encodeFlags)
	registry.RegisterCommandFlags("bgp "+bgpCmdEncode, encodeFlags)
}

// decodeFlags are the options parseDecode reads. A family names its value
// source; `--plugin` is repeatable and takes a name or a program path.
var decodeFlags = []registry.FlagSpec{
	{Name: "--open", Description: "decode as OPEN message", ValueHint: registry.FlagValueNone},
	{Name: "--update", Description: "decode as UPDATE message", ValueHint: registry.FlagValueNone},
	{Name: "--notification", Description: "decode as NOTIFICATION message", ValueHint: registry.FlagValueNone},
	{Name: "--keepalive", Description: "decode as KEEPALIVE message", ValueHint: registry.FlagValueNone},
	{Name: "--nlri", Description: "decode as NLRI of the given family", ValueHint: registry.FlagValueFamily},
	{Name: "-f", Description: "address family for UPDATE", ValueHint: registry.FlagValueFamily},
	{Name: "--family", Description: "address family for UPDATE (long form of -f)", ValueHint: registry.FlagValueFamily},
	{Name: "--plugin", Description: "plugin that decodes capabilities and NLRI first (repeatable)", ValueHint: registry.FlagValueText},
}

// encodeFlags are the options parseEncode reads. `--asn4` is a boolean the
// operator turns off with `--asn4=false`, so it takes no separate word.
var encodeFlags = []registry.FlagSpec{
	{Name: "-f", Description: "address family", ValueHint: registry.FlagValueFamily},
	{Name: "-a", Description: "local AS number", ValueHint: registry.FlagValueText},
	{Name: "-z", Description: "peer AS number", ValueHint: registry.FlagValueText},
	{Name: "-i", Description: "enable ADD-PATH (include path-id)", ValueHint: registry.FlagValueNone},
	{Name: "-n", Description: "output only NLRI bytes", ValueHint: registry.FlagValueNone},
	{Name: "--no-header", Description: "exclude the 19-byte BGP header", ValueHint: registry.FlagValueNone},
	{Name: "--asn4", Description: "use 4-byte ASN encoding (default true; --asn4=false for 2-byte)", ValueHint: registry.FlagValueNone},
}
