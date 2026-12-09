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
	}, renderDecode)
	command.MustRegisterLocalData("show bgp encode", dataEncode, registry.Meta{
		ShortHelp: "Turn a route announcement into wire-format hex.",
		Mode:      bgpModeOffline,
	}, command.RenderLocalAnswer)
}
