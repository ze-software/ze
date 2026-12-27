# Spec: sdwan-4-internet-breakout

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Child of `spec-sdwan-0-umbrella.md`; same release reason. |
| RFC gaps | - |
| Depends | `spec-sdwan-3-policy-and-paths.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

## Task

Let an SD-WAN profile send Internet traffic out a local breakout underlay or
through a remote breakout site, while keeping overlay criteria active for
site-bound traffic of the same profile (MEF 70.2 R52-R55), preventing withdrawn
private prefixes from leaking onto the Internet (`zedrop-privdrop`), and
enforcing inbound Internet blocking (R56), closed non-breakout underlays
(R178), and stateful multi-WAN NAT affinity via the reserved `ze_sdwan` nftables
table (which also holds the `(mark, oif)` drop counters for the 5 `zedrop-*`
dummy sinks from C-5a).

Ledger rows owned: R25, the breakout part of R35, R52 to R57, R116 to R118, and
R178 of `docs/research/sdwan-mef-70.2-ledger.md`.

## Scope

| Item | Meaning |
|------|---------|
| Single-profile overlay + breakout (R52-R55) | A profile with `internet-breakout enabled` still applies its overlay criteria (`encryption`, `transport`, `backup`, `billing`) to site-bound destinations, and applies local breakout (honoring only `billing`, `bandwidth`, and ingress security) to Internet destinations. Adding `overlay disabled` makes a profile breakout-only (such as guest Internet, discarding site prefixes at `zedrop-overlay`). |
| Fail-closed withdrawal guard (`private-prefixes`) | Every profile with `internet-breakout enabled` installs explicit discard routes (pointing to `zedrop-privdrop`) for all configured `sdwan { private-prefixes ...; }` prefixes not currently reachable at a site. A withdrawn or flapping corporate route therefore never leaks onto a breakout WAN link. Commit refuses `internet-breakout enabled` without `private-prefixes` (unless explicitly confirmed `none`). |
| Local breakout | Internet traffic leaves via an underlay with `breakout enabled` that matches the profile's `billing` (and `backup`) criteria. |
| Remote breakout | Internet traffic goes to a site offering Internet reachability over a tunnel that satisfies the profile's full overlay criteria. |
| Reserved `ze_sdwan` nftables guard | Contributed through `p.FirewallTablesReplace` (never relying on fragile static analysis of arbitrary operator firewall chains) to deterministically enforce: (1) `(mark, oif)` packet/byte counters on the 5 `zedrop-*` dummy sinks (C-5a); (2) R56 — drop unsolicited inbound packets from Internet/breakout links toward access ports with no breakout enabled; (3) R178 — block non-tunnel, non-router-control traffic from egressing any underlay with `breakout disabled`; (4) stateful `connmark` pinning on multi-WAN breakout links so active NATed TCP sessions stay on their egress link until that link fails. |
| Address translation (R116-R118) | Breakout NAT (`masquerade` + `exclude` exceptions) either enforced by `ze_sdwan` or verified against a strict, exact operator NAT contract (open question 2). |

## Acceptance Criteria (draft)

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A single profile with `encryption required-public-only; internet-breakout enabled;`, receiving HTTPS to a remote site (`10.1.2.3`) and to the Internet (`93.184.216.34`) | Site traffic crosses the allowed encrypted/private overlay tunnel; Internet traffic breaks out locally on `wan0` with NAT, and replies return to the host |
| AC-2 | A profile with `internet-breakout disabled` (default) receives a packet for an Internet address | Dropped at `zedrop-nobreakout` and counted with reason `breakout-disabled` (C-5a) |
| AC-3 | A breakout-only profile (`overlay disabled`) receives a packet for a prefix at a remote site | Dropped at `zedrop-overlay` (`overlay-disabled`), never sent to the Internet or the site |
| AC-4 | `head-office` withdraws `10.1.0.0/16` (inside `private-prefixes`) while a breakout-enabled profile sends traffic to `10.1.2.3` | Dropped at `zedrop-privdrop` (`private-prefix-unreachable`) and never seen on `wan0` |
| AC-5 | A source in the NAT exception list breaks out locally | Leaves untranslated (R118) |
| AC-6 | An unsolicited connection from the Internet arrives for a LAN host on a port with no breakout enabled | Dropped by `ze_sdwan` (R56) |
| AC-7 | An underlay with `breakout disabled` (even if a stale `main` route points out it) | `ze_sdwan` permits only tunnel encapsulation packets and router control traffic on that link (R178) |
| AC-8 | Two breakout links (`wan0`, `wan1`); `wan0` fails, flows move to `wan1`, then `wan0` recovers | New connections use `wan0`; existing NATed TCP connections on `wan1` stay pinned to `wan1` via `connmark` and do not reset |
| AC-9 | Profile sets `billing flat-rate-only` and only the `usage-based` breakout link is up | Dropped at `zedrop-nobreakout` (`no-allowed-breakout`) |

## Open questions for the design phase

1. How a remote site advertises that it offers remote Internet breakout: by
   announcing a default route (`0.0.0.0/0` / `::/0`) over its tunnels, or by
   explicit configuration on the site/tunnel.
2. Breakout NAT ownership (R116-R118): whether `ze_sdwan` installs breakout
   `masquerade`/`exclude` rules directly (with clear ordering against operator
   `firewall` NAT tables), or refuses commits unless an exact operator NAT rule
   matches the breakout interface.
3. IPv6 breakout: NAT66 is not standard; how multi-homed IPv6 breakout handles
   provider-assigned prefixes (integration with
   `plan/post-release/features/spec-nat-prefix-translation.md` or source-based
   breakout selection).
4. Dynamic WAN addresses from DHCP or PPPoE: ensuring `masquerade` and breakout
   next-hops update cleanly on lease renewal or IP change.
5. Exact packet-allowlist for R178 on non-breakout underlays (ESP, IKE UDP
   500/4500, GRE proto 47, WireGuard UDP, VXLAN, BFD, BGP/OSPF/IS-IS, ICMP
   path-MTU/probes) so legitimate underlay control traffic is never blocked.

## Mechanisms to start from

- `docs/architecture/firewall/README.md` and
  `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` for
  reserved `ze_*` tables (`p.FirewallTablesReplace`), NAT, and `connmark`
- `plan/post-release/features/spec-nat-prefix-translation.md` for IPv6 NPTv6
- `docs/guide/policy-routing.md` for routes waiting on dynamic WAN addresses
