// Design: docs/features/interfaces.md -- interface rate show + monitor handlers
// Related: rate.go -- the tracker this command reads
// Related: cmd/interface_rate.go -- the daemon handlers that forward here
//
// The rate tracker lives in the iface plugin's own process: runEngine starts
// it, and a plugin run external holds it in the subprocess. A daemon handler
// that read the tracker directly would read the daemon's own, never-started
// copy and answer "rate tracker not running" forever (ai/doors/system.md, "A
// plugin can run in another process"). So the plugin serves its rates as a
// command of its own, and every daemon surface forwards to it through the
// dispatcher, which reaches the plugin in either process.

package iface

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// RateCommand is the plugin command the iface plugin answers with its rate
// tracker's current rates. With no pipe operation it answers every interface
// as a list sorted by name; narrowed by `| limit name <name>` it answers that
// interface. It takes no argument: the narrowing arrives as the declared pipe
// operation, never as a word (rateNarrowing).
//
// The name is the YANG path of `show interface rate`, so the dispatcher judges
// a forwarded call against the same leaves as the operator's own command, and
// turns a forwarded word into the command's default selector stage.
const RateCommand = "show interface rate"

// rateLimitOperation and rateLimitKey spell the one pipe operation RateCommand
// computes with: `| limit name <name>`.
const (
	rateLimitOperation = "limit"
	rateLimitKey       = "name"
)

// errRateTrackerNotRunning is the refusal of a rate command that reaches a
// process where no tracker was started. runEngine starts the tracker before
// it serves any command, so only a call outside the plugin can meet it.
var errRateTrackerNotRunning = errors.New("rate tracker not running: the interface plugin has not started its rate sampling")

// ErrRatePluginAbsent is the refusal of a rate call that finds no process
// serving RateCommand: the iface plugin, which owns the tracker, is not
// running. The engine starts the plugin only for a configuration that holds
// its root section, so the refusal names that section and the commands that
// add it. It is built here, beside the root it names, so the hint cannot
// drift from the section that actually starts the plugin.
var ErrRatePluginAbsent = errors.New("the interface plugin, which measures interface rates, is not running. " +
	"Ze starts it only when the configuration holds an " + configRootInterface + " section. " +
	"To start it, add the section and commit: set " + configRootInterface + " backend kernel")

// commandDecls names the commands the iface plugin serves.
//
// It has two readers and MUST stay one function: init() puts it on the
// registry.Registration, which anything linking the composition root reads,
// and runEngine sends it in the Stage 1 registration a running daemon reads
// (docs/architecture/plugin/plugin-system.md, "The process boundary").
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:      RateCommand,
			ShortHelp: "Show per-second traffic rates on your interfaces.",
		},
		{
			Name:      PPPoEClientCommand,
			ShortHelp: "Show each PPPoE client: session, addresses, learned DNS servers and delegated prefixes.",
		},
		{
			Name:      DelegatedPrefixCommand,
			ShortHelp: "Show the /64 each LAN unit takes from a delegated prefix, and its source.",
		},
		{
			Name:      FleetSourceCommand,
			ShortHelp: "Return local physical interface metric readings for fleet sampling.",
			Hidden:    true,
		},
	}
}

// executeCommand answers a command the dispatcher routed to this plugin, with
// the declared pipe operations the request carried beside its arguments.
func executeCommand(command string, args []string, pipe []sdk.PipeOperation) (string, any, error) {
	switch {
	case strings.EqualFold(command, PPPoEClientCommand):
		statuses, err := pppoeClientAnswer(globalPPPoEClients.Load())
		if err != nil {
			return rpc.StatusError, nil, err
		}
		return rpc.StatusDone, statuses, nil
	case strings.EqualFold(command, DelegatedPrefixCommand):
		rows, err := delegatedPrefixAnswer(globalDelegatedUnits.Load(), time.Now())
		if err != nil {
			return rpc.StatusError, nil, err
		}
		return rpc.StatusDone, rows, nil
	case strings.EqualFold(command, FleetSourceCommand):
		snap, err := fleetSampleAnswer(globalTracker.Load(), defaultFleetSampler)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		return rpc.StatusDone, snap, nil
	case strings.EqualFold(command, RateCommand):
		// No word reaches here: the model declares no leaf for the command,
		// and the dispatcher turns a word into its `| limit name` stage. A
		// word that arrived anyway is refused, never ignored.
		if len(args) > 0 {
			return rpc.StatusError, nil, opererr.New(
				"show interface rate: the interface plugin received the word "+args[0]+" as an argument",
				"the command takes no argument; it narrows to one interface through | limit name",
				"show interface rate | limit name "+args[0])
		}
		data, err := rateAnswer(globalTracker.Load(), pipe)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		return rpc.StatusDone, data, nil
	default:
		var tb textbuf.Buffer
		return rpc.StatusError, nil, errors.New(tb.Str("interface plugin serves no command ").Quoted(command).String())
	}
}

// rateNamesListedMax bounds how many interface names an unknown-interface
// refusal lists, so a host with thousands of interfaces gives a readable one.
const rateNamesListedMax = 32

// unknownRateInterface refuses a rate asked for an interface the tracker
// holds no rate for, listing the ones it holds: the `name` key's owner refuses
// a name it does not hold, so an unknown interface never answers no rows.
// The tracker lives in this process only, so only this process can list them.
func unknownRateInterface(name string, rates map[string]InterfaceRate) error {
	names := make([]string, 0, len(rates))
	for held := range rates {
		names = append(names, held)
	}
	slices.Sort(names)
	problem := "interface not found: " + name
	if len(names) == 0 {
		return opererr.New(problem, "the rate tracker holds no interface yet; it samples every interface once a second",
			"show interface rate")
	}
	var why textbuf.Buffer
	why.Str("the interfaces with a rate are ").Join(names[:min(len(names), rateNamesListedMax)], ", ")
	if len(names) > rateNamesListedMax {
		why.Str(" and ").Int(int64(len(names) - rateNamesListedMax)).Str(" more")
	}
	return opererr.New(problem, why.String(), "show interface rate | limit name "+names[0])
}

// rateNarrowing reads the interface RateCommand narrows to from pipe, the
// declared operations the request carried: named is false when pipe holds
// none. It refuses an operation other than `| limit name <name>`, an empty
// name and a second name, because the answer is one interface or all of
// them, so any of those would otherwise be dropped unseen.
func rateNarrowing(pipe []sdk.PipeOperation) (name string, named bool, err error) {
	for _, operation := range pipe {
		if !strings.EqualFold(operation.Name, rateLimitOperation) {
			return "", false, opererr.New(
				"show interface rate: the interface plugin does not run | "+operation.Name,
				"the only operation it computes with is | limit name <name>; the dispatcher runs every other one over the answer",
				"show interface rate | limit name <name>")
		}
		if len(operation.Args) != 2 {
			return "", false, opererr.New(
				"show interface rate: | limit needs a key and a value",
				"the command narrows by | limit name <name>",
				"show interface rate | limit name <name>")
		}
		if !strings.EqualFold(operation.Args[0], rateLimitKey) {
			return "", false, opererr.New(
				"show interface rate: unknown limit key "+operation.Args[0],
				"the command narrows by interface name only",
				"show interface rate | limit name <name>")
		}
		if operation.Args[1] == "" {
			return "", false, opererr.New(
				"show interface rate: the interface plugin received an empty | limit name value",
				"the name kind the key declares refuses an empty word, so the dispatcher and this plugin disagree",
				"ze show doctor")
		}
		if named {
			return "", false, opererr.New(
				"show interface rate: multiple limit name filters are not supported",
				"show interface rate narrows to one interface name at a time",
				"show interface rate | limit name "+name)
		}
		name, named = operation.Args[1], true
	}
	return name, named, nil
}

// rateAnswer is the answer of RateCommand over tracker: one interface when
// pipe narrows to one (rateNarrowing), otherwise every interface sorted by
// name.
func rateAnswer(tracker *rateTracker, pipe []sdk.PipeOperation) (any, error) {
	if tracker == nil {
		return nil, errRateTrackerNotRunning
	}
	name, named, err := rateNarrowing(pipe)
	if err != nil {
		return nil, err
	}
	if named {
		rate, ok := tracker.get(name)
		if !ok {
			return nil, unknownRateInterface(name, tracker.snapshot())
		}
		return rate, nil
	}
	rates := tracker.snapshot()
	result := make([]InterfaceRate, 0, len(rates))
	for _, r := range rates {
		result = append(result, r)
	}
	slices.SortFunc(result, func(a, b InterfaceRate) int { return strings.Compare(a.Name, b.Name) })
	return result, nil
}
