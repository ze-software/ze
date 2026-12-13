// Design: docs/architecture/l2tp/README.md -- l2tp offline and daemon CLI
//
// Package l2tp provides the `ze l2tp` subcommand. Phase 1 scope is the
// offline `decode` verb: reads a hex-encoded L2TPv2 control message from
// stdin, prints a JSON representation to stdout.
package cli

import (
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/core/helpfmt"
)

// Run executes the l2tp subcommand. Returns exit code.
func Run(args []string) int {
	if len(args) < 1 {
		usage()
		return 1
	}

	subcmd := args[0]
	subArgs := args[1:]

	if subcmd == "help" || subcmd == "-h" || subcmd == "--help" { //nolint:goconst // consistent pattern across cmd files
		usage()
		return 0
	}

	switch subcmd {
	case "decode":
		return cmdDecode(subArgs)
	case "show":
		return cmdShow(subArgs)
	case "tunnel":
		return cmdTunnelTeardown(subArgs)
	case "session":
		return cmdSessionTeardown(subArgs)
	default:
		fmt.Fprintf(os.Stderr, "error: unknown l2tp subcommand: %s\n", subcmd)
		usage()
		return 1
	}
}

// usage prints the help page of `ze l2tp`. The tunnel and session entries copy
// the `clear l2tp tunnel` and `clear l2tp session` children of
// internal/component/l2tp/cmd/yang/ze-l2tp-cmd.yang, as the Subs of register.go
// do and for the same reason.
func usage() {
	p := helpfmt.Page{
		Command:   "ze " + commandL2TP,
		ShortHelp: shortHelp,
		Usage:     []string{"ze l2tp <command> [--user <name>] [args]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Offline Commands (no daemon needed)", Entries: []helpfmt.HelpEntry{
				{Name: "decode", Desc: "Decode a hex L2TPv2 control message from stdin to JSON"},
				{Name: "help", Desc: "Show this message"},
			}},
			{Title: "Daemon Commands (forwarded over SSH)", Entries: []helpfmt.HelpEntry{
				{Name: "show [tunnel|session|...]", Desc: "Query the running daemon, as show l2tp does; a quoted '|' passes a pipe"},
				{Name: "tunnel id <id>", Desc: "Send StopCCN to one tunnel"},
				{Name: "tunnel all", Desc: "Send StopCCN to every tunnel"},
				{Name: "session id <id>", Desc: "Send CDN to one session"},
				{Name: "session user <subscriber-name>", Desc: "Send CDN to the session of one subscriber"},
				{Name: "session address <ipv4>", Desc: "Send CDN to the session assigned one IPv4 address"},
				{Name: "session all", Desc: "Send CDN to every session"},
			}},
			{Title: "Options (show, tunnel and session; before the subcommand arguments)", Entries: []helpfmt.HelpEntry{
				{Name: "--user <name>, -u <name>", Desc: "SSH login username (overrides zefs super-admin)"},
			}},
		},
		Examples: []string{
			"ze l2tp show --user alice tunnel",
			"ze l2tp show tunnel '|' limit id 5",
			"ze l2tp session id 7",
		},
	}
	p.WriteErr()
}
