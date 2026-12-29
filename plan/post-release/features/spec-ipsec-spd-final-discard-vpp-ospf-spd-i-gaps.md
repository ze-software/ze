# Spec: ipsec-spd-final-discard-vpp-ospf-spd-i-gaps

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | `spec-ipsec-spd-final-discard-vpp-ospf` (`696a90b448`) closed `RFC4301-4.4.1-3` whole across Linux XFRM, VPP bound-WAN SPD, and OSPFv3 RFC 4552 manual-key SPDs and closed both VPP and OSPFv3 gaps in `RFC4301-5.2-1` and `RFC4301-5.2-9`. Both `RFC4301-5.2-1` and `RFC4301-5.2-9` retain two narrowed operational `{gap}` windows governed by prior owner rulings (`unmatched bypass` and startup ruling 5c refusal window), which belong after the first release alongside IPsec's post-release conformance work. |
| RFC gaps | RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-28 |

## Task

Track and decide the remaining operational `{gap}` windows on `RFC4301-5.2-1` and `RFC4301-5.2-9` left open after `spec-ipsec-spd-final-discard-vpp-ospf` closed the VPP bound-WAN SPD and OSPFv3 RFC 4552 manual-key gaps:

1. **Explicit `unmatched bypass` configuration: settled 2026-12-29, not a gap.** Under `vpn ipsec unmatched bypass` Ze installs a final BYPASS entry, so every inbound packet meets an SPD-I entry and the MUST has nothing left to discard (RULINGS R28; owner decision of 2026-10-20, `efea677e61`). `696a90b448` recorded it as an open gap, and no owner decision says so. `standards/rfc/corrections/rfc4301.md`, "Correction 2026-12-29", carries the record.
2. **Open: startup catch-all refusal window (owner ruling 5c, 2026-11-20):** During daemon startup (`assertUnmatched` / `installUnmatchedAtStart` / `recordInterfaceCatchAllAtStart`), if the dataplane refuses catch-all installation, startup logs `doctor-ipsec-spd-catch-all-missing` and stays running with `ze signal restart` recovery until restart or reload, leaving an operational window where an unmatched inbound packet can be delivered.

3. **Open: VPP binds the WAN interface before the final entry is in** (found by the independent audit of 2026-12-29, read, not run). `SetPolicyInterface` binds the SPD holding the IKE BYPASS entries alone, and `assertUnmatched` installs the catch-all after it, so an inbound packet can cross in between. When `retryPolicyInterface` has the catch-all refused, it logs and the window stays open. No decision is owed: the final entry goes into the SPD before the bind, and a refused one leaves the interface unbound or is retried.
4. **Open: a VPP restart under a running Ze** (same audit, read, not run). The committed IKE engine replays no SPD, so the new VPP holds no entry. The replay is being written under win9's spec (`vpp_restored.go`, uncommitted on 2026-12-29). It binds before it replays the catch-all, so it owes the order of item 3, and a failed replay owes a doctor finding.

Items 3 and 4 are code in `internal/component/ike/dataplane` and `internal/component/ike/engine`. Item 2 needs a decision first.

The startup window is a real gap in a MUST, so both rows keep their `{gap}`. Ruling 5c says a start never refuses the IPsec block, so closing it needs Thomas's decision:

| Option | What an operator sees when the kernel refuses the final entry at boot | Does the MUST hold? |
|--------|------------------------------------------------------------------------|---------------------|
| Keep 5c as it is | Tunnels come up, clear traffic passes until a restart, `ze doctor` says so | No, disclosed gap |
| Keep 5c and retry (proposed) | As above, and Ze tries again on a timer, so the window ends without a restart once the cause is gone | No, but the window is shorter |
| Reverse 5c | The IPsec block is refused: no tunnels, and clear traffic still passes, because no entry was installed | No |
| Block by another mechanism | Traffic is dropped until the entry is in, the router's own SSH and BGP included | Yes |

**Decided 2026-12-29 (coordinator message, marked as authorized): keep 5c and retry on a timer.** The design:

- The worker that already follows interface addresses under the apply lock (`addressWorker`, `dynamic_wan.go`) owns the retry, so no second goroutine reaches the SPD and a retry never runs beside an apply.
- While the start's record says the node-wide final entry, or a bound XFRM interface's own, is refused, the worker tries again every 10 seconds. With nothing refused the timer is not armed.
- A retry keeps the start's rules: each entry the dataplane accepts stays in, and a refusal stops nothing else.
- When the last refused entry goes in, the discard is recorded in force, `ze doctor` stops reporting it, and one log line says so. The operator entries the start had refused are tried after it, never before.
- A repeated refusal with the same cause is logged once. A changed cause is logged again.
- The log line and the doctor finding say that Ze tries again by itself, beside the cause to remove. They stop naming a restart as the only way out.
- A commit that changes `vpn ipsec` behaves as today: it refuses itself when the entry cannot go in.

| AC | Input | Expected |
|----|-------|----------|
| AC-1 | Start with a dataplane that refuses the final entry, then accepts it | With no commit, event or restart, the entry is installed, the discard is in force and the doctor finding is gone |
| AC-2 | The dataplane keeps refusing with one cause | One Error line, the finding stays, tunnels stay up |
| AC-3 | A bound XFRM interface's final entry is refused at start, then accepted | Same as AC-1 for that interface, its exemptions placed after its final entry |
| AC-4 | A commit or the engine's stop while a retry is due | No retry runs beside the apply or after the stop |
| AC-5 | A start with every entry accepted | No retry runs |

Both rows keep `{gap}` after this: the window is shorter, not closed.

Done means the retry is built and tested, items 3 and 4 are closed, and both rows and their audit verdicts say what the code then does. The code is in `internal/component/ike/engine`.
