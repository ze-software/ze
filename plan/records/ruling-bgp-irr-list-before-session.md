# Ruling: a peer filtered by IRR does not start before its list is stored

- **Date:** 2026-12-22
- **Owner:** Thomas Mangin
- **Context:** Ze brings up a session whose IRR list is not stored yet, rejects and holds the announced prefixes, and asks for them again by ROUTE-REFRESH once the list arrives. The functional test `filter-irr-dynamic-member` failed in CI while waiting for that refresh, and the main session asked what should happen when a new peer's first routes arrive before its list.

## Decision

Thomas's words, as voice-transcribed:

> "It must be impossible because you cannot have it started without having downloaded the IRR. So if it's not downloaded, the peer doesn't start"

The main session then asked about a listen range, where the AS number is known only from the peer's OPEN. His answer, voice-transcribed:

> "Well, what you do is in that case until the IRR is loaded, you are effectively refusing To reply to the open until you have what you need. In case of long delay, figure out what you should do to ensure the Peer will retry to connect"

The main session presented the design, including the case where the IRR server is down and nothing is stored. He answered "Look good to me", then added, voice-transcribed:

> "You should obviously update those IR on the frequency given. That's not the but a failure to update should keep the old one and only raise a warning in the interface for doctor and obviously the monitoring prometheus, stuff like that"

## The main session's reading

These points are the agent's reading, not his words:

1. A list stored before a restart counts as downloaded, so a reboot does not wait for the IRR server.
2. For a listen range, Ze accepts the TCP connection, reads the peer's OPEN, and sends no OPEN of its own until the list of that AS number is stored.
3. A list that changes while a session runs keeps the present behavior: Ze asks the peer for the newly admitted prefixes by ROUTE-REFRESH.
4. Lists refresh at the configured interval (`system irr refresh-interval`). A refresh that fails keeps the stored list, whatever its age: no session waits, stops or loses routes because of it, and a peer whose list is stored still starts. The failure is a warning in `ze doctor` and is visible in Prometheus. Only a peer with no stored list at all waits.

## The long delay he left to the agent

The proposal, to be settled by the spec's design:

- Ze waits for a bounded time, shorter than the hold time the peer's OPEN states, then closes the TCP connection and sends no NOTIFICATION. The fetch carries on, so the peer's next attempt finds the list.
- RFC 4271 Section 8.2.2, OpenSent, on a failed TCP connection (Event 18): "restarts the ConnectRetryTimer" and "changes its state to Active". The peer tries again by itself.
- Waiting until the peer's Hold Timer expires is worse: the same section sends that peer to Idle, increments its ConnectRetryCounter and allows peer oscillation damping.
- A Cease with subcode "Connection Rejected" is worse too: RFC 4486 Section 4 recommends that the peer damp its retries after it, and that it bound the number of consecutive ones.
- FRR (`bgpd/bgp_fsm.c`, the FSM table) moves from OpenSent to Active when the connection closes, and to Idle on a hold timer expiry. BIRD (`proto/bgp/bgp.c`, `bgp_sock_err`, `bgp_decision`) schedules a new connection after its connect delay, without the longer delay it applies after an error.

## State

Implemented on 2026-12-23, by spec-bgp-peer-waits-for-filter-data. The wait lasts half the hold time of the peer's OPEN, at most 30 seconds, and then closes the connection with no NOTIFICATION. `docs/architecture/bgp/filter-irr.md` describes what the filter does, and `docs/architecture/behavior/peer-lifecycle.md` how a peer waits.
