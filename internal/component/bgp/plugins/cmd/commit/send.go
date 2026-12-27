// Design: docs/architecture/api/commands.md -- the send bgp commands a named commit stands for
// Overview: commit.go -- the commit actions
// Related: announce.go -- the announcements a commit holds and releases
// Related: retry.go -- the commands offered for what a commit did not carry

package commit

import (
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// heldSend is one `send bgp <peers> update text <text>` that a commit stands for.
type heldSend struct {
	peers    string
	text     string
	families []family.Family
}

func announcementSend(line *transaction.Announcement) heldSend {
	send := heldSend{peers: line.Selector, text: line.Text}
	for i := range line.Groups {
		send.families = append(send.families, line.Groups[i].Family)
	}
	return send
}

// withdrawalSendRoutesMax bounds the routes of one withdrawal line. A TACACS+
// authorization request carries each word of a command as an argument and counts
// them in one octet, so a server is never asked about more than 255 words.
const withdrawalSendRoutesMax = 64

// withdrawalSends answers the sends of withdrawals, which are in family order:
// each names routes of one family, and at most withdrawalSendRoutesMax.
func withdrawalSends(peers string, withdrawals []nlri.NLRI) []heldSend {
	var sends []heldSend
	for start := 0; start < len(withdrawals); {
		fam := withdrawals[start].Family()
		var text textbuf.Buffer
		text.Str(sectionOf(fam)).Str(" del")
		end := min(start+withdrawalSendRoutesMax, len(withdrawals))
		for start < end && withdrawals[start].Family() == fam {
			text.Byte(' ').Str(withdrawals[start].String())
			start++
		}
		sends = append(sends, heldSend{peers: peers, text: text.String(), families: []family.Family{fam}})
	}
	return sends
}

// sectionOf is the start of the update text section of fam.
func sectionOf(fam family.Family) string {
	if fam == family.IPv4Unicast {
		return "nlri"
	}
	return "mp " + fam.String()
}

// heldSends answers every send the commit stands for, in the order end sends them.
func heldSends(tx *transaction.Transaction, lines []transaction.Announcement, withdrawals []nlri.NLRI) []heldSend {
	sends := withdrawalSends(tx.PeerSelector(), withdrawals)
	for i := range lines {
		sends = append(sends, announcementSend(&lines[i]))
	}
	return sends
}

// line is the command line of the send, spelled as the dispatcher spells one
// it reads.
func (send heldSend) line() string {
	var line textbuf.Buffer
	line.Str("send bgp ")
	command.WriteInvocationValue(&line, send.peers)
	line.Str(" update text")
	for word := range strings.FieldsSeq(send.text) {
		line.Byte(' ')
		command.WriteInvocationValue(&line, word)
	}
	return line.String()
}

// judgeSends refuses what its caller could not send now with
// `send bgp <selector> update text`: the caller's authorization profile denies
// that command, or no peer a selector names is configured for the family and
// open to the caller. fix is the command that answers a refused selector.
func judgeSends(ctx *plugindispatch.CommandContext, bgpReactor bgptypes.BGPReactor, sends []heldSend, fix string) *opererr.Error {
	if refusal := authorizeSends(ctx, sends); refusal != nil {
		return refusal
	}
	type carried struct {
		peers string
		fam   family.Family
	}
	asked := make(map[carried]struct{})
	for _, send := range sends {
		for _, fam := range send.families {
			if _, done := asked[carried{send.peers, fam}]; done {
				continue
			}
			asked[carried{send.peers, fam}] = struct{}{}
			var err error
			if inst := effectiveInstance(ctx); inst == "" {
				err = bgpReactor.SelectedPeersCarry(selector.ParseDefault(send.peers), uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender)
			} else if ir, ok := bgpReactor.(interface {
				SelectedPeersCarryInInstance(string, *selector.Selector, uint16, uint8, plugin.Sender) error
			}); ok {
				err = ir.SelectedPeersCarryInInstance(inst, selector.ParseDefault(send.peers), uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender)
			} else {
				err = bgpReactor.SelectedPeersCarry(selector.ParseDefault(send.peers), uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender)
			}
			if err != nil {
				var problem textbuf.Buffer
				problem.Str("no route of ").Str(fam.String()).Str(" can go to ").Quoted(send.peers).Str(": ").Err(err)
				return opererr.Wrap(err, problem.String(),
					"the selector needs a configured peer that carries the family and takes routes from this caller", fix)
			}
		}
	}
	return nil
}

// authorizeSends refuses the first send the caller's authorization profile
// denies.
func authorizeSends(ctx *plugindispatch.CommandContext, sends []heldSend) *opererr.Error {
	for _, send := range sends {
		if maySend(ctx, send) {
			continue
		}
		var problem textbuf.Buffer
		problem.Str("you are not authorized to send bgp routes to ").Quoted(send.peers)
		return opererr.Wrap(plugindispatch.ErrUnauthorized, problem.String(),
			"a commit sends its routes as send bgp <selector> update text would, so holding, sending or discarding them needs the authorization that command needs",
			"ask the administrator to allow the command send bgp in your authorization profile")
	}
	return nil
}

// maySend asks the caller's authorizer about the command line of send. A
// context with no dispatcher has nobody to ask, and is refused.
func maySend(ctx *plugindispatch.CommandContext, send heldSend) bool {
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return false
	}
	return dispatcher.IsAuthorized(ctx, send.line(), false)
}

// judgeHeld judges every held withdrawal and announcement for the caller that
// ends the commit. One refusal keeps the whole commit open and unsent.
func judgeHeld(ctx *plugindispatch.CommandContext, bgpReactor bgptypes.BGPReactor, tx *transaction.Transaction, lines []transaction.Announcement, withdrawals []nlri.NLRI) *opererr.Error {
	var fix textbuf.Buffer
	fix.Str("request commit rollback ")
	command.WriteInvocationValue(&fix, tx.Name())
	return judgeSends(ctx, bgpReactor, heldSends(tx, lines, withdrawals), fix.String())
}
