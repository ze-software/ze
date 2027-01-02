// Design: docs/architecture/firewall/README.md -- Firewall CLI entry point

// Package firewall provides the ze firewall subcommand for viewing
// nftables firewall state (tables, chains, rules, counters).
package cli

import (
	"fmt"
	"os"

	fwpkg "github.com/ze-software/ze/internal/component/firewall"
	fwcmd "github.com/ze-software/ze/internal/component/firewall/cmd"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Run executes the firewall subcommand. Returns exit code.
func Run(args []string) int {
	if len(args) < 1 {
		usage()
		return 1
	}

	subcmd := args[0]

	if subcmd == "help" || subcmd == "-h" || subcmd == "--help" { //nolint:goconst // consistent pattern
		usage()
		return 0
	}

	if err := fwpkg.LoadBackend("kernel"); err != nil {
		msg := opererr.New("load kernel firewall backend: "+err.Error(),
			"The kernel firewall backend could not be loaded on this host.",
			"ze doctor")
		os.Stderr.WriteString("error: " + msg.Error() + "\n") //nolint:errcheck // CLI stderr output
		return 1
	}
	defer func() {
		if err := fwpkg.CloseBackend(); err != nil {
			msg := opererr.New("close kernel firewall backend: "+err.Error(),
				"The kernel firewall backend handles may not have been released cleanly.",
				"ze doctor")
			os.Stderr.WriteString("warning: " + msg.Error() + "\n") //nolint:errcheck // CLI stderr output
		}
	}()

	b := fwpkg.GetBackend()
	if b == nil {
		fmt.Fprintln(os.Stderr, "error: no firewall backend loaded")
		return 1
	}

	switch subcmd {
	case "show":
		return cmdShow(b, args[1:])
	case "counters":
		return cmdCounters(b, args[1:])
	}

	fmt.Fprintf(os.Stderr, "unknown command: ze firewall %s\n", subcmd)
	usage()
	return 1
}

func cmdShow(b fwpkg.Backend, args []string) int {
	tables, err := b.ListTables()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if len(args) > 0 && args[0] == "table" && len(args) > 1 {
		// Filter to single table.
		name := "ze_" + args[1]
		for _, t := range tables {
			if t.Name == name {
				fmt.Print(fwcmd.FormatTables([]fwpkg.Table{t}))
				return 0
			}
		}
		fmt.Fprintf(os.Stderr, "error: table %q not found\n", args[1])
		return 1
	}

	fmt.Print(fwcmd.FormatTables(tables))
	return 0
}

func cmdCounters(b fwpkg.Backend, args []string) int {
	tableName := ""
	if len(args) > 0 {
		tableName = "ze_" + args[0]
	}
	if tableName == "" {
		// Show counters for all tables.
		tables, err := b.ListTables()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		for _, t := range tables {
			counters, err := b.GetCounters(t.Name)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return 1
			}
			fmt.Printf("table %s:\n%s", fwcmd.StripPrefix(t.Name), fwcmd.FormatCounters(counters))
		}
		return 0
	}

	counters, err := b.GetCounters(tableName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Print(fwcmd.FormatCounters(counters))
	return 0
}

func usage() {
	p := helpfmt.Page{
		Command:   "ze firewall",
		ShortHelp: "Firewall table visibility",
		Usage:     []string{"ze firewall <command> [options]"},
		Sections: []helpfmt.HelpSection{{
			Title: "Commands",
			Entries: []helpfmt.HelpEntry{
				{Name: "show", Desc: "Show all ze_* firewall tables, with the system's interface names"},
				{Name: "show table <name>", Desc: "Show a single table, with the system's interface names"},
				{Name: "counters", Desc: "Show packet/byte counters"},
				{Name: "counters <table>", Desc: "Show counters for a specific table"},
			},
		}},
	}
	p.WriteErr()
}
