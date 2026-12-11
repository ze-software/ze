//go:build ze_core

// The operator's per-command help page: the invocation form comes from the
// model, and a command that also has subcommands shows both.

package main

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// VALIDATES: AC-5 -- a command node that also has children prints its generated
// usage line, then its child listing.
// PREVENTS: the operator of a nested command reading only "<command> [options]",
// which names no argument the command actually takes.
func TestHelpPrintsUsageForNodeWithChildren(t *testing.T) {
	node := &command.Node{
		Name:       "name",
		WireMethod: "ze-iface:interface-create-dummy",
		ShortHelp:  "Create a dummy interface.",
		ArgDefs:    []command.ArgDef{commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))},
		Children: map[string]*command.Node{
			"unit":    {Name: "unit", ShortHelp: "Add a VLAN sub-interface."},
			"address": {Name: "address", ShortHelp: "Add an IP address."},
		},
	}
	page := commandHelpPage([]string{"create", "interface", "dummy", "name"}, node)

	if len(page.Usage) == 0 {
		t.Fatal("the page states no usage")
	}
	if page.Usage[0] != "ze create interface dummy name <name>" {
		t.Errorf("the first usage line reads %q", page.Usage[0])
	}
	if len(page.Usage) != 2 || !strings.HasSuffix(page.Usage[1], "<command> [options]") {
		t.Errorf("the page does not keep the navigation line: %v", page.Usage)
	}
	if len(page.Sections) != 1 || len(page.Sections[0].Entries) != 2 {
		t.Fatalf("the page lists %v", page.Sections)
	}
	if page.ShortHelp != node.ShortHelp {
		t.Errorf("the page states the summary %q", page.ShortHelp)
	}
}

// VALIDATES: a command with no children states only the form it accepts.
// PREVENTS: `ze show system sockets <command> [options]`, which offers
// subcommands that do not exist and names none of the three filters.
func TestHelpPrintsOneUsageForALeafCommand(t *testing.T) {
	node := &command.Node{
		Name:       "sockets",
		WireMethod: "ze-cmd:show-system-sockets",
		ShortHelp:  "Show open sockets.",
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewEnumArg("protocol", []string{"tcp", "udp"}, command.ArgOptions{})),
			commandtest.Must(command.NewUintArg("port", 32, nil, command.ArgOptions{})),
		},
	}
	page := commandHelpPage([]string{"show", "system", "sockets"}, node)

	want := "ze show system sockets [protocol <tcp|udp>] [port <port>]"
	if len(page.Usage) != 1 || page.Usage[0] != want {
		t.Errorf("the page states the usage %v, want [%q]", page.Usage, want)
	}
}

// VALIDATES: a grouping node keeps the navigation line, because it runs no
// command and has no invocation form.
// PREVENTS: a usage line for a path an operator cannot execute.
func TestHelpKeepsTheNavigationLineForAGroupingNode(t *testing.T) {
	node := &command.Node{
		Name:     "interface",
		Children: map[string]*command.Node{"dummy": {Name: "dummy"}},
	}
	page := commandHelpPage([]string{"create", "interface"}, node)

	if len(page.Usage) != 1 || !strings.HasSuffix(page.Usage[0], "<command> [options]") {
		t.Errorf("a grouping node states the usage %v", page.Usage)
	}
}

// VALIDATES: an unknown path still produces a page rather than a panic.
// PREVENTS: a mistyped command taking the daemon's help path down with it.
func TestHelpPageForAnUnknownPath(t *testing.T) {
	page := commandHelpPage([]string{"show", "nonesuch"}, nil)
	if page.Command != "ze show nonesuch" || len(page.Usage) != 1 {
		t.Errorf("an unknown path produced %+v", page)
	}
}

// VALIDATES: AC-4 -- the operator's per-command page carries the node's two
// declared help texts, the summary on the header line and the long explanation
// in the body, and the child rows carry their own summaries.
// PREVENTS: the long explanation reaching the one-line header, which is what
// shipped while the whole description was assigned to Page.Summary.
func TestHelpPageCarriesBothDeclaredHelpTexts(t *testing.T) {
	node := &command.Node{
		Name:        "bgp",
		ShortHelp:   "Inspect the BGP protocol engine.",
		Description: "One subtree per session.\nEach answers over the negotiated families.",
		Children: map[string]*command.Node{
			"rib":  {Name: "rib", ShortHelp: "Show the BGP RIB."},
			"peer": {Name: "peer", ShortHelp: "Show the configured peers."},
		},
	}
	page := commandHelpPage([]string{"show", "bgp"}, node)

	if page.ShortHelp != "Inspect the BGP protocol engine." {
		t.Errorf("the header summary is %q", page.ShortHelp)
	}
	if page.Description != "One subtree per session.\nEach answers over the negotiated families." {
		t.Errorf("the body help is %q", page.Description)
	}
	if strings.Contains(page.ShortHelp, "\n") {
		t.Errorf("the one-line header carries a newline: %q", page.ShortHelp)
	}

	var rendered strings.Builder
	page.WriteTo(&rendered, false)
	for _, want := range []string{
		"Inspect the BGP protocol engine.",
		"  One subtree per session.",
		"  Each answers over the negotiated families.",
		"Show the BGP RIB.",
		"Show the configured peers.",
	} {
		if !strings.Contains(rendered.String(), want) {
			t.Errorf("the rendered page is missing %q:\n%s", want, rendered.String())
		}
	}

	// The order is the summary, then the long explanation, then the children.
	// A parent that printed only its children left its own authored text
	// unreachable to the operator who asked about that exact path.
	out := rendered.String()
	summary := strings.Index(out, "Inspect the BGP protocol engine.")
	long := strings.Index(out, "One subtree per session.")
	children := strings.Index(out, "Show the configured peers.")
	if summary > long {
		t.Errorf("the long help came before the summary (summary=%d help=%d)\n%s", summary, long, out)
	}
	if long > children {
		t.Errorf("a child summary came before the node's own help (help=%d children=%d)\n%s", long, children, out)
	}
}

// TestCommandHelpPageRendersDeclaredFailures verifies that commandHelpPage
// populates Page.Failures from command.DeclaredForCommand for commands that
// declare failures and omits the Failures section for undeclared commands and
// child paths.
//
// VALIDATES: AC-1, AC-3 -- offline CLI help renders exact-path declared failures.
// PREVENTS: declared failures being dropped or inherited onto child commands.
func TestCommandHelpPageRendersDeclaredFailures(t *testing.T) {
	t.Cleanup(command.EmptyFailuresForTest())

	command.RegisterFailures(
		[]string{"clear demo rib out-excluding-owner"},
		command.CommandFailure{
			Message: "an ordinary destination has no deciding refresh worker",
			Fix:     "ze show bgp rib | status",
		},
		command.CommandFailure{
			Message: "selected output dispatcher failed fatally",
			Why:     "The dispatcher stopped deciding output for every destination.",
			Fix:     "ze request plugin restart bgp-rib",
		},
	)

	node := &command.Node{
		Name:       "out-excluding-owner",
		WireMethod: "ze-demo:clear-rib-out-excluding-owner",
		ShortHelp:  "Resend Adj-RIB-Out excluding one owner.",
	}
	page := commandHelpPage([]string{"clear", "demo", "rib", "out-excluding-owner"}, node)
	if len(page.Failures) != 2 {
		t.Fatalf("expected 2 failures on page, got %d: %+v", len(page.Failures), page.Failures)
	}

	var rendered strings.Builder
	page.WriteTo(&rendered, false)
	out := rendered.String()
	for _, want := range []string{
		"\nFailures:\n",
		"  an ordinary destination has no deciding refresh worker\n",
		"    fix: ze show bgp rib | status\n",
		"  selected output dispatcher failed fatally\n",
		"    The dispatcher stopped deciding output for every destination.\n",
		"    fix: ze request plugin restart bgp-rib\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered help page missing %q:\n%s", want, out)
		}
	}

	// Undeclared command omits Failures completely.
	undeclaredNode := &command.Node{
		Name:       "clean",
		WireMethod: "ze-demo:show-clean",
		ShortHelp:  "Show clean status.",
	}
	undeclaredPage := commandHelpPage([]string{"show", "demo", "clean"}, undeclaredNode)
	if undeclaredPage.Failures != nil {
		t.Errorf("undeclared command page.Failures = %+v, want nil", undeclaredPage.Failures)
	}
	var undeclaredOut strings.Builder
	undeclaredPage.WriteTo(&undeclaredOut, false)
	if strings.Contains(undeclaredOut.String(), "Failures:") {
		t.Errorf("undeclared command rendered Failures section:\n%s", undeclaredOut.String())
	}

	// Child command must never inherit parent's failures.
	childPage := commandHelpPage([]string{"clear", "demo", "rib", "out-excluding-owner", "child"}, undeclaredNode)
	if childPage.Failures != nil {
		t.Errorf("child command inherited parent failures: %+v", childPage.Failures)
	}
}
