// RFC: standards/rfc/short/rfc5881.md -- addressing and first packets of a single-hop session
// Design: docs/architecture/bfd.md -- one session per neighbor, whatever asks for it
// Related: shared_session.go -- settleClientsLocked, which computes what this file reads
// Related: loop.go -- sendLocked and handleInbound, the callers

package engine

import (
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
)

// sourceChoices answers the local addresses a session's Control packets may
// leave from, best first, from the clients that hold it now:
//
//   - the address a client pinned. The clients of one session pin one address
//     at most (sharesSession);
//   - the address Canonical derived for a client that named none, the newest
//     where an address change between two requests gave two;
//   - none, the invalid address, where a client named none: the kernel chooses.
//
// An address that only a client gone since named, or was given, is never one of
// them. A session whose every client pinned an address has that one choice: from
// another, the peer could take its packets for another session's. RFC 5883
// Section 4.1: "Multiple sessions between the same pair of systems must have at
// least one endpoint address distinct from one another."
//
// RFC 5880 Section 6.3: "Once the remote end echoes back the local
// discriminator, all further received packets are demultiplexed based on the
// Your Discriminator field only (which means that, among other things, the
// source address field can change or the interface over which the packets are
// received can change, but the packets will still be associated with the proper
// session)." The choice can therefore change while the session is Up.
func sourceChoices(clients []*sessionClient) []netip.Addr {
	var pinned, derived netip.Addr
	unnamed := false
	for _, client := range clients {
		if client.req.LocalDerived {
			derived, unnamed = client.req.Local, true
			continue
		}
		if !client.req.Local.IsValid() {
			unnamed = true
			continue
		}
		if !pinned.IsValid() {
			pinned = client.req.Local
		}
	}
	choices := make([]netip.Addr, 0, 3)
	if pinned.IsValid() {
		choices = append(choices, pinned)
	}
	if derived.IsValid() {
		choices = append(choices, derived)
	}
	if unnamed {
		choices = append(choices, netip.Addr{})
	}
	return choices
}

// transmitLocked hands out to the transport from the first of entry's local
// addresses (sourceChoices) it accepts: a pinned address can be a typing error,
// or a VRRP address another router holds, and the clients that did not pin it
// keep their session. A packet that left from another address than the best one
// is reported under sendKindSource, which the first packet to leave from the
// best one clears. It answers the last refusal when every choice was refused.
// The caller MUST hold l.mu.
func (l *Loop) transmitLocked(entry *sessionEntry, out transport.Outbound) error {
	var refused, err error
	for at, local := range entry.sources {
		out.Local = local
		if err = l.transport.Send(out); err != nil {
			if at == 0 {
				refused = err
			}
			continue
		}
		entry.sourceAt = at
		if at == 0 {
			clearSendWarning(entry, sendKindSource)
			return nil
		}
		// The best address can stay refused for as long as the session runs, a
		// VRRP address on a backup for one, so the text that names it is built
		// for the refusal that is logged and not for every packet.
		if entry.sends[sendKindSource].warnDue(l.clk.Now()) {
			refused = fmt.Errorf("local address %s: %w", entry.sources[0], refused)
		}
		l.warnSendFailedLocked(entry, sendKindSource, refused)
		return nil
	}
	return err
}

// localInUse answers the local address the session's last packet left from,
// or the one its next leaves from when none has been sent since its clients
// changed. It is invalid where the kernel chooses. The caller MUST hold l.mu: a
// client that joins or leaves rewrites both fields from its own goroutine.
func (e *sessionEntry) localInUse() netip.Addr {
	if e.sourceAt >= len(e.sources) {
		return netip.Addr{}
	}
	return e.sources[e.sourceAt]
}

// firstPacketIndexes answers the first-packet keys that select the session
// named names while clients hold it: one per local address a client pinned, and
// one with no local address while a client named none, whoever created the
// session.
//
// RFC 5881 Section 3: "any BFD packet from the remote machine with a zero value
// of Your Discriminator MUST be associated with the session bound to the remote
// system, interface, and protocol." The neighbor of a client that named no
// address can send to any address of the link.
func firstPacketIndexes(named api.Key, clients []*sessionClient) []firstPacketKey {
	var indexes []firstPacketKey
	for _, client := range clients {
		key := named
		key.Local = client.req.NamedKey().Local
		if index := firstPacketIndex(key); !slices.Contains(indexes, index) {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// reindexLocked rebuilds the first-packet index from the indexes of every
// session. Where two sessions answer to one key, a live one comes before a
// released one and the older before the newer; the other takes the key over
// once the first is gone. It runs when a client joins, leaves or edits its
// request, and once in a tick that removed released sessions, never per packet.
// The caller MUST hold l.mu.
func (l *Loop) reindexLocked() {
	clear(l.byKey)
	for _, released := range []bool{false, true} {
		for _, entry := range l.entries {
			if entry.released != released {
				continue
			}
			for _, index := range entry.indexes {
				if _, taken := l.byKey[index]; !taken {
					l.byKey[index] = entry
				}
			}
		}
	}
}

// fromAnotherRemoteSession reports whether a packet with Your Discriminator
// zero, sent to local under the discriminator remoteDiscr, comes from another
// session of the neighbor than the one entry is Up with. FRR and BIRD run one
// session per address of ours they are configured with, while the clients that
// named those addresses, or none, share one session here (RFC 5882 Section
// 4.4). The neighbor's other sessions then stay Down and say so for as long as
// they run, and each such packet would take the Up session Down.
//
// RFC 5880 Section 6.8.6: "If the Your Discriminator field is zero, the session
// MUST be selected based on some combination of other fields, possibly
// including source addressing information, the My Discriminator field, and the
// interface over which the packet was received."
//
// Dropping the packet departs from the single-hop rule, RFC 5881 Section 3:
// "any BFD packet from the remote machine with a zero value of Your
// Discriminator MUST be associated with the session bound to the remote system,
// interface, and protocol." That rule stands on the sentence before it, "there
// will be only a single BFD session between two systems over a given interface",
// and a neighbor with a session per address of ours breaks it. Followed there,
// the rule takes a working session Down at every packet of the neighbor's other
// session, about once a second for as long as that one runs.
//
// Both fields have to differ, which keeps the departure to that neighbor. One
// that restarted has a new discriminator and sends to the address it did
// before, and its packet takes the session Down. The cost falls on one that
// restarted and also moved to another address of ours: it is heard once the
// Detection Time, which a dropped packet does not extend, has taken the session
// Down. The caller MUST hold l.mu.
func (e *sessionEntry) fromAnotherRemoteSession(local netip.Addr, remoteDiscr uint32) bool {
	if e.machine.State() != packet.StateUp {
		return false
	}
	if remoteDiscr == e.machine.RemoteDiscriminator() {
		return false
	}
	// A transport that reports no local address cannot tell the two apart.
	if !local.IsValid() {
		return false
	}
	if !e.remoteSendsTo.IsValid() {
		return false
	}
	return local != e.remoteSendsTo
}
