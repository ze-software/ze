// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "Rules that no IPsec of this ze uses"
// Related: register_hold_remove.go -- the registration
// Related: show_dataplane.go -- the names of directions and actions, and the row keys
//
// `ze ipsec hold remove` takes the rules of Ze's IPsec out of the Linux kernel when no engine
// uses them. It runs in its own process and needs no daemon and no configuration, because it
// serves a host whose Ze was killed.

package cmd

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	holdRemovePath  = "ipsec hold remove"
	holdRemoveUsage = "sudo ze " + holdRemovePath
	holdRemoveHelp  = "Take the IPsec rules of Ze out of the Linux kernel when no Ze uses them"

	// The exit codes. The last two are those of every command that renders through pipes.
	holdRemoveDone       = 0
	holdRemoveFailed     = 1
	holdRemovePipeFailed = 2
	holdRemoveSaveFailed = 3

	holdKindPolicy = "policy"
	holdKindSA     = "sa"

	forwardingAccept    = "accept"
	forwardingUnchanged = "unchanged"
)

// holdRemoveWords are the fixed words after `ze ipsec`, and holdRemoveHelpWords those that ask
// for the help page at any place.
var (
	holdRemoveWords     = []string{"hold", "remove"}
	holdRemoveHelpWords = []string{"help", "-h", "--help"}
)

// RemovedRow is one rule that `ze ipsec hold remove` took out of the kernel.
type RemovedRow struct {
	// Kind is "policy" or "sa". An SA has an spi, and a policy has an action.
	Kind      string `json:"kind"`
	Direction string `json:"direction"`
	Action    string `json:"action,omitempty"`
	Src       string `json:"src"`
	Dst       string `json:"dst"`
	TunnelSrc string `json:"tunnel-src,omitempty"`
	TunnelDst string `json:"tunnel-dst,omitempty"`
	SPI       uint32 `json:"spi,omitempty"`
}

// RemovedAnswer is the answer of `ze ipsec hold remove`.
type RemovedAnswer struct {
	plugin.DataMarker
	Removed []RemovedRow `json:"removed"`
	// ForwardingDefault is "accept" when the command set the kernel to forward what no policy
	// names, and "unchanged" when it did not touch that.
	ForwardingDefault string `json:"forwarding-default"`
}

var _ plugin.ResponseData = RemovedAnswer{}

// removeRulesFunc is dataplane.RemoveKernelRules. It calls waits before it watches for an engine.
type removeRulesFunc func(waits func()) (dataplane.RemovedRules, error)

// runHoldRemove judges the whole line before remove changes anything.
func runHoldRemove(args []string, stdout, stderr io.Writer, remove removeRulesFunc) int {
	words, pipes := args, []string(nil)
	if at := slices.Index(args, "|"); at >= 0 {
		words, pipes = args[:at], args[at+1:]
	}
	for i, word := range words {
		if slices.Contains(holdRemoveHelpWords, word) {
			writeHoldRemoveUsage(stdout)
			return holdRemoveDone
		}
		if i < len(holdRemoveWords) && word == holdRemoveWords[i] {
			continue
		}
		writeRefusal(stderr, opererr.New(
			"ze ipsec does not know "+strconv.Quote(word),
			"The only command here is `ze "+holdRemovePath+"`, and it takes no argument. Nothing was changed.",
			holdRemoveUsage))
		return holdRemoveFailed
	}
	if len(words) < len(holdRemoveWords) {
		writeHoldRemoveUsage(stderr)
		return holdRemoveFailed
	}
	typed := holdRemovePath
	if len(pipes) > 0 {
		var tb textbuf.Buffer
		typed = tb.Str(holdRemovePath).Str(" | ").Join(pipes, " ").String()
	}
	line, problem := command.ReadLocalLine(typed, "")
	if problem != "" {
		writeRefusal(stderr, opererr.New("the pipe cannot be used: "+problem,
			"Nothing was changed.", holdRemoveUsage+" '|' json"))
		return holdRemoveFailed
	}

	removed, err := remove(func() {
		var tb textbuf.Buffer
		writeTextLine(stderr, tb.Str("The kernel holds IPsec rules of Ze. Ze now watches for ").
			Int(int64(dataplane.RulesWatch/time.Second)).
			Str(" seconds whether an IPsec engine uses them, and removes them if none does.").String())
	})
	answer := removedAnswer(&removed)
	if err != nil {
		if answer.changed() {
			writeRemovedText(stdout, &answer)
		}
		writeRefusal(stderr, holdRemoveRefusal(err, answer.changed()))
		return holdRemoveFailed
	}
	if len(pipes) == 0 && env.Get("ze.cli.format") == "" {
		writeRemovedText(stdout, &answer)
		return holdRemoveDone
	}
	return renderRemoved(answer, &line, stdout, stderr)
}

func removedAnswer(removed *dataplane.RemovedRules) RemovedAnswer {
	rows := make([]RemovedRow, 0, len(removed.Policies)+len(removed.SAs))
	for i := range removed.Policies {
		p := &removed.Policies[i]
		row := RemovedRow{
			Kind: holdKindPolicy, Direction: policyDirName(p.Dir), Action: policyActionName(p.Action),
			Src: prefixOrRangeString(p.Src, p.SrcRange), Dst: prefixOrRangeString(p.Dst, p.DstRange),
		}
		if p.Action == dataplane.SPActionProtect {
			row.TunnelSrc, row.TunnelDst = ipString(p.TunnelSrc), ipString(p.TunnelDst)
		}
		rows = append(rows, row)
	}
	for i := range removed.SAs {
		s := &removed.SAs[i]
		rows = append(rows, RemovedRow{
			Kind: holdKindSA, Direction: policyDirName(s.Dir),
			Src: ipString(s.Src), Dst: ipString(s.Dst), SPI: s.SPI,
		})
	}
	answer := RemovedAnswer{Removed: rows, ForwardingDefault: forwardingUnchanged}
	if removed.ForwardingAccepted {
		answer.ForwardingDefault = forwardingAccept
	}
	return answer
}

// changed reports whether the command changed anything in the kernel.
func (a *RemovedAnswer) changed() bool {
	return len(a.Removed) > 0 || a.ForwardingDefault == forwardingAccept
}

// holdRemoveRefusal says why the rules are still there, or some of them. changed says that the
// kernel did a part of the work before err, which the answer above the refusal lists.
func holdRemoveRefusal(err error, changed bool) *opererr.Error {
	if inUse, ok := errors.AsType[*dataplane.RulesInUseError](err); ok {
		holder := inUse.Holder
		if holder.Trusted {
			return opererr.New("the IPsec rules stay in the kernel, because "+holder.String()+" uses them",
				"Its IPsec engine runs in this network namespace, and without the rules the traffic of its tunnels would leave without protection. "+
					"Nothing was changed. If you want no IPsec any more, delete it in the configuration of that Ze. Ze then removes the rules itself.",
				"delete vpn ipsec\ncommit")
		}
		fix := "sudo ss -xlp"
		if holder.PID != 0 {
			fix = "ps -fp " + strconv.Itoa(holder.PID)
		}
		return opererr.New("the IPsec rules stay in the kernel, because Ze cannot tell whether "+holder.String()+" uses them",
			"An IPsec engine of Ze takes a name on this host to say that it uses the rules. That process has the name, and runs neither as root nor as the user of Ze. "+
				"Nothing was changed. Find out what it is. If it is a Ze, delete `vpn ipsec` there and commit. If it is not, stop it and try again.",
			fix)
	}
	if errors.Is(err, dataplane.ErrNotSupported) {
		return opererr.Wrap(err, "there are no IPsec rules to remove on this system",
			"Ze puts IPsec rules into the Linux kernel only. Nothing was changed. Run the command on the Linux router", holdRemoveUsage)
	}
	if changed {
		return opererr.Wrap(err, "the removal of the IPsec rules stopped half way",
			"Ze could not finish it. What is listed above is done. The rules that are left still drop the traffic that they name, and the same command goes on with them",
			holdRemoveUsage)
	}
	if errors.Is(err, syscall.EPERM) {
		return opererr.Wrap(err, "Ze may not change the IPsec rules of the kernel",
			"The kernel lets only root, or a process with CAP_NET_ADMIN, read and change them. Nothing was changed", holdRemoveUsage)
	}
	return opererr.Wrap(err, "the IPsec rules are still in the kernel",
		"Ze could not remove them, and nothing was changed. The rules still drop the traffic that they name. Read what the kernel says about it, then try again",
		"sudo dmesg --level=err,warn")
}

func writeRemovedText(w io.Writer, answer *RemovedAnswer) {
	var tb textbuf.Buffer
	rows := answer.Removed
	if !answer.changed() {
		tb.Str("The kernel holds no IPsec rules of Ze. Nothing was changed.\n")
		io.WriteString(w, tb.String()) //nolint:errcheck // CLI output
		return
	}
	for i := range rows {
		row := &rows[i]
		tb.Str("removed ").Str(row.Kind).Byte(' ').Str(row.Direction)
		if row.Action != "" {
			tb.Byte(' ').Str(row.Action)
		}
		tb.Byte(' ').Str(row.Src).Str(" -> ").Str(row.Dst)
		if row.TunnelDst != "" {
			tb.Str(" through ").Str(row.TunnelSrc).Str(" -> ").Str(row.TunnelDst)
		}
		if row.Kind == holdKindSA {
			tb.Str(" spi ").Uint32(row.SPI)
		}
		tb.Byte('\n')
	}
	if answer.ForwardingDefault == forwardingAccept {
		tb.Str("The kernel now forwards what no policy names. Before, it dropped that.\n")
	}
	if len(rows) == 0 {
		io.WriteString(w, tb.String()) //nolint:errcheck // CLI output
		return
	}
	tb.Str("The traffic that these rules named now follows the routes, without protection.\n")
	io.WriteString(w, tb.String()) //nolint:errcheck // CLI output
}

func renderRemoved(answer RemovedAnswer, line *command.LocalLine, stdout, stderr io.Writer) int {
	encoded, err := json.Marshal(answer)
	if err != nil {
		panic("BUG: ike: the answer of `ze " + holdRemovePath + "` has no JSON form: " + err.Error())
	}
	rendered := line.Render(string(encoded))
	if command.IsSaveWriteFailure(rendered) {
		writeTextLine(stderr, rendered)
		return holdRemoveSaveFailed
	}
	if command.IsPipeError(rendered) {
		writeTextLine(stderr, rendered)
		return holdRemovePipeFailed
	}
	writeTextLine(stdout, rendered)
	return holdRemoveDone
}

func writeTextLine(w io.Writer, text string) {
	if text == "" {
		return
	}
	if text[len(text)-1] != '\n' {
		text += "\n"
	}
	io.WriteString(w, text) //nolint:errcheck // CLI output
}

func writeRefusal(w io.Writer, refusal *opererr.Error) {
	var tb textbuf.Buffer
	io.WriteString(w, tb.Str("error: ").Err(refusal).Byte('\n').String()) //nolint:errcheck // CLI stderr diagnostic
}

func writeHoldRemoveUsage(w io.Writer) {
	p := helpfmt.Page{
		Command:   "ze " + holdRemovePath,
		ShortHelp: holdRemoveHelp,
		Usage:     []string{holdRemoveUsage},
		Sections: []helpfmt.HelpSection{
			{Title: "What it does", Entries: []helpfmt.HelpEntry{
				{Name: "removes", Desc: "Every IPsec policy of Ze, and the SAs that one of them names. If it finds any, it also lets the kernel forward by default"},
				{Name: "leaves", Desc: "The policies of OSPFv3, and those of other programs, except one that was written over a rule of Ze"},
				{Name: "first", Desc: "Run it before you start another IPsec program. When that one writes over a rule of Ze, the kernel still marks the policy as Ze's, and this command removes it"},
				{Name: "console", Desc: "With `unmatched discard`, run it from the console. When it stops half way, because the kernel refuses a step or after 4 seconds of work, the entry that lets your session in can be gone while the rest still drops"},
				{Name: "afterwards", Desc: "The traffic of the old tunnels leaves without protection"},
				{Name: "waits", Desc: "When there are rules, it watches for 5 seconds whether an IPsec engine uses them"},
				{Name: "refuses", Desc: "While an IPsec engine uses the rules in this network namespace"},
			}},
			{Title: "Exit codes", Entries: []helpfmt.HelpEntry{
				{Name: "0", Desc: "The rules are gone, or there were none"},
				{Name: "1", Desc: "Rules are still there, or the command line has a mistake"},
				{Name: "2", Desc: "The rules are gone, and a pipe could not show the answer"},
				{Name: "3", Desc: "The rules are gone, and '| save' could not write its file"},
			}},
		},
		Examples: []string{holdRemoveUsage, holdRemoveUsage + " '|' json"},
	}
	p.WriteTo(w, false)
}
