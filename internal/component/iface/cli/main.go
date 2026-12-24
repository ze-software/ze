// Design: docs/architecture/iface/management.md -- Interface CLI commands
//
// Package iface provides the ze interface subcommand for managing
// OS network interfaces (dummy, veth, VLAN units, addresses).
package cli

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Subcommand names. ifaceCommands below and the Run dispatch each list the
// whole set, and both read from here so neither can grow a name the other
// does not have.
//
// show, create, delete and clear are the canonical CLI verbs, so their spelling
// comes from the verb registry: create and delete on a live kernel interface
// are the runtime-resource sense internal/component/command/verbs.go names this
// CLI for. The rest are nouns this tool owns.
const (
	subcmdShow      = command.VerbShow
	subcmdScan      = "scan"
	subcmdCreate    = command.VerbCreate
	subcmdDelete    = command.VerbDelete
	subcmdUnit      = "unit"
	subcmdAddr      = "addr"
	subcmdUp        = "up"
	subcmdDown      = "down"
	subcmdMTU       = "mtu"
	subcmdMAC       = "mac"
	subcmdNeighbors = "neighbors"
	subcmdRoutes    = "routes"
	subcmdClear     = command.VerbClear
	subcmdHelp      = "help"
)

// Help tokens every interface subcommand accepts.
const (
	flagHelpShort = "-h"
	flagHelpLong  = "--help"
)

// Help page vocabulary shared by the subcommands that take options.
const helpSectionOptions = "Options"

// refuseUndefinedFlag refuses, by name, the first flag of args that fs does
// not define, before fs.Parse can answer it with the flag package's bare
// "flag provided but not defined". The refusal is the one the command registry
// gives for the CLI command that answers the same question as data
// (showPath: `show interface`, `show neighbor`, `show route`), so the retired
// rendering flag `--json` is fixed with the pipe that renders it
// (`show interface | json`) and any other with that command's help. A help
// request is the one option every command answers (ai/rules/cli.md), so it is
// left to fs. It answers true when it refused.
func refuseUndefinedFlag(fs *flag.FlagSet, showPath string, args []string) bool {
	for _, word := range args {
		if !command.FlagShaped(word) {
			continue
		}
		if slices.Contains([]string{flagHelpShort, flagHelpLong}, word) {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimLeft(word, "-"), "=")
		if fs.Lookup(name) != nil {
			continue
		}
		refusal := command.RefuseUndeclaredFlags(showPath, []string{word})
		if refusal == nil {
			continue
		}
		fmt.Fprintln(os.Stderr, "error: "+refusal.Error())
		return true
	}
	return false
}

// Full command paths. Each is spelled in this page's Examples and again in the
// subcommand's own flag set and help page.
const (
	cmdPathShow      = "ze interface show"
	cmdPathNeighbors = "ze interface neighbors"
	cmdPathRoutes    = "ze interface routes"
)

// cmdPathShowInterfaceScan is the command path the scan prints under, which the
// renderer reads the declared column order and the default format from. The
// daemon serves the same path (internal/component/iface/cmd/show_interface.go,
// handleShowInterfaceScan), so the two spellings answer under one name.
const cmdPathShowInterfaceScan = "show interface scan"

// backendKernel is the interface backend every subcommand here runs against.
const backendKernel = "kernel"

// ifaceCommands lists the user-facing subcommand names, kept in sync
// with the switch cases in Run below. Used by the known-subcommand gate,
// suggestion hints, and Meta.Subs in register.go.
var ifaceCommands = []string{
	subcmdShow, subcmdScan, subcmdCreate, subcmdDelete, subcmdUnit, subcmdAddr,
	subcmdUp, subcmdDown, subcmdMTU, subcmdMAC, subcmdNeighbors, subcmdRoutes, subcmdClear,
}

// Run executes the interface subcommand with the given arguments.
// Returns exit code.
//
// Help and unknown-subcommand rejection run BEFORE the backend is loaded.
// Loading+closing the backend for a bogus subcommand perturbs global
// backend state in ways that race with unit tests calling individual
// cmdXxx handlers in parallel (they depend on the backend loaded in
// init()). Gating the backend load on a known-subcommand check keeps
// the perturbation window closed to the actual command dispatch path.
func Run(args []string) int {
	if len(args) < 1 {
		usage()
		return 1
	}

	// `ze interface network instance <name> <subcommand>` is the instance form of a
	// command, with this root in the place of the verb.
	words, instance := command.SplitInstance(append([]string{"interface"}, args...))
	subcmd := words[1]
	subArgs := words[2:]

	if subcmd == subcmdHelp || subcmd == flagHelpShort || subcmd == flagHelpLong {
		usage()
		return 0
	}

	// Validate subcommand BEFORE touching the backend. Otherwise a bogus
	// subcommand triggers LoadBackend + defer CloseBackend, mutating
	// package-global state that parallel unit tests rely on.
	if !slices.Contains(ifaceCommands, subcmd) {
		fmt.Fprintf(os.Stderr, "error: unknown interface subcommand: %s\n", subcmd)
		if s := suggest.Command(subcmd, append(ifaceCommands, subcmdHelp)); s != "" {
			fmt.Fprintf(os.Stderr, "hint: did you mean '%s'?\n", s)
		}
		usage()
		return 1
	}
	if instance != "" && subcmd != subcmdRoutes {
		return refuseInstanceSubcommand(instance, subcmd)
	}

	release, loaded := openKernelBackend()
	if !loaded {
		return 1
	}
	defer release()

	if instance != "" {
		return cmdInstanceRoutes(instance, subArgs)
	}
	switch subcmd {
	case subcmdShow:
		return cmdShow(subArgs)
	case subcmdScan:
		return cmdScan(subArgs)
	case subcmdCreate:
		return cmdCreate(subArgs)
	case subcmdDelete:
		return cmdDelete(subArgs)
	case subcmdUnit:
		return cmdUnit(subArgs)
	case subcmdAddr:
		return cmdAddr(subArgs)
	case subcmdUp:
		return cmdUp(subArgs)
	case subcmdDown:
		return cmdDown(subArgs)
	case subcmdMTU:
		return cmdMTU(subArgs)
	case subcmdMAC:
		return cmdMAC(subArgs)
	case subcmdNeighbors:
		return cmdNeighbors(subArgs)
	case subcmdRoutes:
		return cmdRoutes(subArgs)
	case subcmdClear:
		return cmdClear(subArgs)
	}
	// Unreachable: known-subcommand gate above.
	return 1
}

// openKernelBackend loads the kernel interface backend every command of this
// process reads, Run's subcommands and `ze show interface` alike. loaded is
// false when it could not be loaded: the refusal is then already on stderr.
// When loaded, the caller MUST call release once its command is answered.
func openKernelBackend() (release func(), loaded bool) {
	closeBackend, refusal := loadKernelBackend()
	if refusal != nil {
		os.Stderr.WriteString("error: " + refusal.Error() + "\n") //nolint:errcheck // CLI stderr output
		return nil, false
	}
	return func() {
		var warning *opererr.Error = closeBackend() //nolint:staticcheck // the declared type lets the message checker see the operator error
		if warning != nil {
			os.Stderr.WriteString(warning.Error() + "\n") //nolint:errcheck // CLI stderr output
		}
	}, true
}

// loadKernelBackend loads the kernel interface backend and answers the
// function that closes it, or the operator error naming why it could not be
// loaded. The caller MUST call closeBackend once its command is answered; it
// answers the operator warning naming a close that failed, nil otherwise.
// It writes nothing, so a data handler can carry both in its answer.
func loadKernelBackend() (closeBackend func() *opererr.Error, refusal *opererr.Error) {
	if err := ifacepkg.LoadBackend(backendKernel); err != nil {
		return nil, opererr.New("load kernel interface backend: "+err.Error(),
			"The kernel interface backend could not be loaded on this host.",
			"ze doctor")
	}
	return func() *opererr.Error {
		if err := ifacepkg.CloseBackend(); err != nil {
			return opererr.New("warning: close kernel interface backend: "+err.Error(),
				"The kernel interface backend handles may not have been released cleanly.",
				"ze doctor")
		}
		return nil
	}, nil
}

func usage() {
	p := helpfmt.Page{
		Command:   "ze interface",
		ShortHelp: "manage OS network interfaces",
		Usage:     []string{"ze interface <command> [options]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Commands", Entries: []helpfmt.HelpEntry{
				{Name: "show [name]", Desc: "List interfaces or show one"},
				{Name: "scan [--config] [--managed]", Desc: "Scan OS for interfaces and classify by Ze type"},
				{Name: "create dummy <name>", Desc: "Create a dummy interface"},
				{Name: "create veth <name> <peer>", Desc: "Create a veth pair"},
				{Name: "create bridge <name>", Desc: "Create a Linux bridge"},
				{Name: "delete <name>", Desc: "Delete an interface"},
				{Name: "up <name>", Desc: "Bring an interface administratively up"},
				{Name: "down <name>", Desc: "Bring an interface administratively down"},
				{Name: "mtu <name> <mtu>", Desc: "Set the MTU on an interface (68..65535)"},
				{Name: "mac <name> <mac>", Desc: "Set the MAC address on an interface"},
				{Name: "neighbors [" + textbuf.Join(ifacepkg.NeighborFamilyTokens(), "|") + "]", Desc: "List kernel neighbor table (ARP + ND)"},
				{Name: "routes [cidr] [--limit N]", Desc: "List kernel routing table entries"},
				{Name: "clear counters all|<name>", Desc: "Clear RX/TX counters on every interface (all), or on one"},
				{Name: "unit add <name> <id> [vlan-id <vid>]", Desc: "Add a logical unit (VLAN subinterface)"},
				{Name: "unit del <name> <id>", Desc: "Delete a logical unit"},
				{Name: "addr add <name> unit <id> <cidr>", Desc: "Add an IP address to a unit"},
				{Name: "addr del <name> unit <id> <cidr>", Desc: "Remove an IP address from a unit"},
				{Name: subcmdHelp, Desc: "Show this help"},
			}},
		},
		Examples: []string{
			cmdPathShow,
			"ze interface show eth0",
			"ze interface create dummy lo1",
			"ze interface create veth ze0 ze1",
			"ze interface create bridge br0",
			"ze interface delete lo1",
			"ze interface up eth0",
			"ze interface down eth0",
			"ze interface mtu eth0 9000",
			"ze interface mac eth0 02:00:00:00:00:01",
			cmdPathNeighbors,
			"ze interface neighbors ipv6",
			cmdPathRoutes,
			"ze interface routes 10.0.0.0/8",
			"ze interface clear counters all",
			"ze interface clear counters eth0",
			"ze interface unit add eth0 100 vlan-id 100",
			"ze interface unit del eth0 100",
			"ze interface addr add eth0 unit 0 10.0.0.1/24",
			"ze interface addr del eth0 unit 100 192.168.1.1/24",
		},
	}
	p.WriteErr()
}
