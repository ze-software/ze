# Spec: vpp-subscriber-shaping

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P2 |
| Subsystem | forwarding |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), and subscriber sessions on it need their rate limits |
| RFC gaps | - |
| Depends | spec-pppoe-vpp-dataplane |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

This page holds the analysis and the high-level design. The session that takes the
spec checks both, answers the assumptions, and completes the design.

**Clean room.** Whoever designs further or codes MUST NOT open the source of
osvbng, VyOS or accel-ppp-ng. They use this page, Ze's source, and VPP's own
source and documents. The author of this page had seen a description of osvbng's
plugin. So every choice below rests on a fact in VPP's own source, cited from
VPP v26.06 (`c3200b88dc`), the version Ze builds.

## Task

On VPP, Ze limits a subscriber's download by dropping every packet above the
rate. That hurts TCP: speed swings, and the customer rarely gets the rate they
pay for. On the Linux kernel plane Ze queues the packets for a moment instead.

The goal: with the VPP backend, a subscriber's download is **queued and sent at
the subscriber's rate**. Upload stays policed. The configuration uses the shared
named shaper policy (`policy shaper <name> { mode tbf; download-rate ...; upload-rate ...; }`,
referenced from `pppoe` and `l2tp` per `plan/records/ruling-policy-shaper-subscriber-rates.md`).

Out of scope: `htb`, classes and priorities, rates for a port or a group of
subscribers, and short-queue algorithms (RFC 8289, RFC 8290). The design leaves
room for them.

## Analysis

### What VPP already gives

| Fact | Where in VPP v26.06 | What it means for the design |
|------|---------------------|------------------------------|
| No software shaper exists | search of `src/` | Ze must add one |
| A hardware shaping interface exists (`src/vnet/tm/`), marked `development`. No driver in the tree registers with it | `src/vnet/tm/FEATURE.yaml`, `tm.c` | Not usable now. The rate model must not prevent its use later |
| PPPoE packets do pass the output features: the PPPoE adjacency is a "midchain", and `ip4-midchain` and `ip6-midchain` start the `ip4-output` and `ip6-output` feature arcs (`vnet_feature_arc_start_w_cfg_index`) before dispatching to `"tunnel-output"` (`adj-midchain-tx`) | `src/plugins/pppoe/pppoe.c` (`pppoe_update_adj`, `vnet_pppoe_add_del_session`), `src/vnet/ip/ip4_forward.c` (`ip4_rewrite_inline`), `src/vnet/ip/ip6_forward.c` (`ip6_rewrite_inline`), `src/vnet/adj/adj_midchain_node.c` (`tunnel_output`) | The shaper can be an output feature on `ip4-output` and `ip6-output` (`A-1` validated). This also settles, by reading and trace, the open point of the policer design |
| At that place the packet already has its Ethernet, optional VLAN, and PPPoE/PPP headers (`vnet_buffer(b)->ip.save_rewrite_length` = 22 bytes untagged, 26 bytes with 802.1Q VLAN) | `src/plugins/pppoe/pppoe.c` (`pppoe_build_rewrite`), `src/vnet/ip/ip4_forward.c` (`ip4_rewrite_inline`), `src/plugins/policer/police_inlines.h` (`policer_police`) | Subtract `vnet_buffer(b)->ip.save_rewrite_length` so the shaper counts IP bytes and matches kernel `pppN` `tbf` (`A-6` validated); without subtracting it, `policer-output` charges 70 B for a 48 B IPv4 packet and 86 B for a 64 B IPv6 packet |
| VPP can hand packets to another worker, and drops them when that worker is behind | `vlib_buffer_enqueue_to_thread`; the policer already does it (`policer_node.h`, `policer_handoff`) | One worker can own a subscriber, with no locks |
| A node can ask to run at a given time, in steps of 10 microseconds, on any worker | `vlib_node_schedule` in `node_funcs.h`; `VLIB_TW_TICKS_PER_SECOND` in `tw_funcs.h` | No work at all when nothing is queued |
| VPP's own delay simulator holds packets and sends them later | `src/plugins/nsim/` | Holding packets outside a node is an accepted pattern |
| Each held packet occupies one buffer of 2048 bytes, whatever its size. Ze's default is 128,000 for each NUMA node | `ze-vpp-conf.yang`, leaf `buffers` | Queues can starve all forwarding. See below |
| **Ending a PPPoE session does not delete its interface.** VPP sets it down under `vlib_worker_thread_barrier_sync`, resets its L3 output node, hides it, and gives its `hw_if_index`/`sw_if_index` to the next customer (`pppoe_ze_retire_interface` detaches Ze-managed features/policers). No "interface deleted" event fires on the normal path | `src/plugins/pppoe/pppoe.c` (`vnet_pppoe_add_del_session`, `free_pppoe_session_hw_if_indices`), `src/vlibapi/api_shared.c` (`msg_handler_internal`), `src/vlib/cli.c`, `src/vlib/main.c` (`vlib_main_or_worker_loop`) | A cleanup that waits for a delete event never runs; the next customer would inherit the queue and the rate. Also, handoff frames enqueued before the worker barrier remain in `vlib_frame_queue_t` and drain after barrier release, so the per-shaper generation counter is mandatory (`A-2` validated with barrier-handoff caveat) |
| A held packet stores the number of its adjacency (`vnet_buffer(b)->ip.adj_index[VLIB_TX]`) and takes no reference. IPv4 and IPv6 hold separate adjacencies, and withdrawing the last IPv6 route/address while the session stays UP frees the IPv6 adjacency under `adj_last_lock_gone` (`vlib_worker_thread_barrier_sync`), allowing another session to reuse that `adj_index` | `src/vnet/adj/adj_midchain_node.c` (`adj_midchain_tx_inline`), `src/vnet/fib/fib_path.c`, `src/vnet/adj/adj.c` (`adj_last_lock_gone`) | Interface `"down"` alone does NOT protect held IPv6 packets when a live dual-stack session drops IPv6 (`A-3` invalidated). The shaper must also purge queued packets when an adjacency is deleted (for example via an `adj_delegate` deleted callback or family teardown flush) |

### How much memory the queues need

A subscriber with a full queue is sending at their full rate. So all full queues
together send no more than the box can send, and:

**buffers needed = output rate x queue time / packet size**

| Output of the box | Queue of 1 second | 100 ms | 50 ms |
|-------------------|-------------------|--------|-------|
| 10 Gbit/s | 833,334 | 83,334 | 41,667 |
| 25 Gbit/s | 2,083,334 | 208,334 | 104,167 |

These are buffers, for packets of 1500 bytes. Packets of 100 bytes need fifteen
times more.

Ze's kernel shaper allows one second of queue
(`internal/plugins/traffic/netlink/translate_linux.go`). On VPP that needs more
than six times the default buffers at 10 Gbit/s. **So the VPP queue cannot copy
the kernel's one second.** It needs a limit in time, a limit in packets, and a
limit for all queues together.

## High-level design

### The path of a download packet

    core side                                            subscriber side
    worker A                       worker B (owns this subscriber)
    +-------------+  hand over   +----------------------------------+
    | IP forward, |------------->| shaper, last output feature      |
    | other output|              |                                  |
    | features    |              |  rate allows, queue empty?       |
    +-------------+              |    yes --> send now              |---> PPPoE
                                 |    no  --> queue                 |     session
                                 |            |                     |
                                 |  timer --> send what is due -----|--->
                                 +----------------------------------+

### The parts

| Part | Design | Why |
|------|--------|-----|
| Place | The last feature of `ip4-output` and `ip6-output`, on shaped sessions only. IPv4 and IPv6 share one queue and one rate | Filters and NAT have already run, so a packet that will be dropped does not use the rate |
| Owner | Each subscriber belongs to one worker for the whole session. Ze spreads subscribers over the workers | One writer for the queue and the rate: no locks, and packets stay in order |
| Fast path | Queue empty and rate available: the packet goes on at once | Most subscribers are below their rate most of the time |
| Queue | One first-in first-out queue for each subscriber | Same as kernel `tbf`. Later work can put several queues in its place |
| Rate | A token bucket that counts bytes of the IP packet (`vlib_buffer_length_in_chain(vm, b) - vnet_buffer(b)->ip.save_rewrite_length`). A packet may take the bucket below zero, and the next one waits longer | Matches kernel `tbf` IP-byte accounting on `pppN` (subtracts the 22 B untagged or 26 B VLAN-tagged PPPoE rewrite already prepended before `ip4-output` / `ip6-output`). A packet larger than the bucket can never block the queue for good |
| Timer | Each worker keeps its waiting subscribers ordered by the time of their next packet, in a VPP timer wheel. One timed node runs at the earliest time, sends what is due up to a fixed number of packets, and asks to run again | Cost follows the number of waiting subscribers, not the number of subscribers |
| Limits | For each subscriber: queue time in milliseconds, and a number of packets. For each worker: a share of VPP's buffers. Beyond any limit the new packet is dropped | Protects forwarding for everyone else |
| Counters | Sent, and dropped for each cause: queue full, share used up, worker behind. Current and highest queue | An operator must see why a customer loses packets |

### The life of a shaped session

| Step | What happens | What it must guarantee |
|------|--------------|------------------------|
| Start | Create the session, install the shaper and the upload policer, then acknowledge the customer | No unshaped packet |
| Rate change (CoA) | Update rate, burst and limits on the owner worker, and compute the next send time again. The queue stays. Download and upload change together or not at all | No gap, no lost packet, and rollback restores both rates |
| End | 1. Switch the feature off. 2. Free the queued packets and cancel the timer. 3. Remove the policer. 4. Delete the session | No held packet outlives its session |
| Packets still between two workers at the end | Each shaper has a number that changes at every start and end. A packet that arrives with an old number is dropped | The next customer on the same interface gets nothing of the last one |
| Ze is not there at the end | The plugin cleans up when the interface goes **down**, which VPP does under worker barrier sync before freeing/hiding the session, AND cleans up queued packets for an adjacency when that adjacency is deleted (e.g. live IPv6 withdrawal while IPv4 stays up via `adj_last_lock_gone` / `adj_delegate` or family flush). It MUST NOT rely on a delete event | Safe when another client deletes the session or withdraws one address family on a live session |
| VPP restarts | The queues are lost. Ze installs the shapers again with the sessions | See `spec-vpp-failure-lifecycle` |

### What Ze's side needs

| Piece | Change |
|-------|--------|
| Rate policy (`internal/component/l2tp/subscriber/rate_policy.go`) | A second controller beside `policerRates`: download on the shaper, upload on the policer, one transaction for both |
| Data plane (`internal/component/l2tp/pppoe/dataplane/vpp/`) | Calls to enable, update, disable and list, each with Ze's ownership token as in patch `ze/0103` |
| Capability check | The VPP provider says that it can do `tbf` for download. `htb` stays refused at commit |
| VPP build (`third_party/vpp-patches-v26.06/`) | The plugin, its bindings and its place in the image |
| Commit check | Refuse, or warn, when the buffers are too few for the queue time and the output rate (the formula above) |
| Show and metrics | The counters for one session in `show`. Totals only in metrics, with no customer labels |

## Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the policer with a larger burst | It still drops instead of queueing |
| Give each packet a departure time and keep one timer wheel of packets | Less code and no queue for each subscriber. But a rate change cannot move packets already placed, and priorities or short queues could not follow. It is the fallback if the chosen design proves too slow |
| Split the rate over the workers | One download on one worker would get only a part of the rate |
| One shared queue with a lock | Every worker would wait for the others |
| A node that polls all the time, as VPP's delay simulator does | It costs time on every loop. It is the fallback if the timed node is not even enough |
| Send downloads through the Linux kernel shaper | It removes the reason to use VPP |
| The hardware interface of VPP | No driver supports it yet |
| Carry another project's plugin | Clean room, Thomas, 2026-12-29 |

## Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Output features run for traffic to a `pppoe_session` interface | Confirmed in `ip4_rewrite_inline` / `ip6_rewrite_inline` (`vnet_feature_arc_start_w_cfg_index`) and `pppoe_update_adj` after 22 B (or 26 B VLAN) rewrite advance | Another place in the path | Lab: `af-packet-input` -> `ip4-midchain`/`ip6-midchain` -> `policer-output` -> `tunnel-output` trace (156 B for 48 B IP4 + 64 B IP6 + 2x22 B) | validated |
| A-2 | At the end of a session VPP signals "down" before it frees the session, while the workers are stopped | Confirmed in `vnet_pppoe_add_del_session`, `is_mp_safe == 0` handlers (`api_shared.c`, `cli.c`), and `vlib_worker_thread_barrier_check` (`main.c`); pre-barrier handoff frames in `vlib_frame_queue_t` still drain after barrier release, requiring the generation counter | Ze's order at the end and the generation counter are the protection | Source read plus 25-cycle 2-worker VPP churn under cross-worker IPv4 load (same PID, zero crash, clean `sw_if_index` reuse) | validated |
| A-3 | The adjacency of a session stays the same while the session lives | **False for per-family withdrawal**: IPv4 and IPv6 use distinct midchain adjacencies, and deleting the last IPv6 route/address while `pppoe_session` stays UP frees the IPv6 `adj_index` (`adj_last_lock_gone`), which can be immediately reused by another session (`[@6]` freed on `pppoe_session0`, reused by `pppoe_session1`, new `[@7]` on re-add) | Empty/purge queued packets for that `adj_index` when the adjacency is deleted (e.g. `adj_delegate` / family teardown), not only on interface `"down"` | `adj.c`, `fib_path.c` plus live `pppoe_session0`/`pppoe_session1` `disable-fib` IPv6 withdrawal and re-add lab | invalidated |
| A-4 | A packet released later can go straight to the last step of the output path | Confirmed: `vnet_pppoe_add_del_session` calls `vnet_set_interface_l3_output_node(..., "tunnel-output")`, so `vnet_feature_get_end_node` returns `tunnel-output` (`adj-midchain-tx`), NOT `interface-output`; `tunnel-output` needs only live `ip.adj_index[VLIB_TX]` after `ip4-midchain`/`ip6-midchain` prepended and fixed up the header | Timed release node must enqueue via `vlib_node_add_next` to `vnet_feature_get_end_node` (`tunnel-output`), verifying session generation and live adjacency first | `interface.c`, `feature.c`, `config.c`, `adj_midchain_node.c` plus live IPv4 and IPv6 `show trace` | validated |
| A-5 | Steps of 10 microseconds, and the time of one worker loop, are even enough | Not measured | Poll, or send small groups | Measurement on a known host | unvalidated |
| A-6 | The kernel `tbf` on a `pppN` interface counts the bytes of the IP packet | Confirmed on `ppp0` (`PPPIOCNEWUNIT`, `addr_len 0`, `translate_linux.go` unpadded `netlink.Tbf`): `tc -s qdisc` counts exact IP packet bytes for IPv4 (48 B, 32 B, 1400 B) and IPv6 (64 B) with zero PPP/PPPoE overhead | Count what the kernel counts | Linux `7.4.0-ze` kernel lab (`800 kbit/s` `tbf`: exact 48.000, 32.000, 64.000, and 1400.000 B/pkt; 807.0 to 808.7 kbps IP rate) | validated |
| A-7 | Handing over between workers does not lose packets at normal load | VPP drops when the other worker is behind | Larger hand-over queue, or a better spread | Load test with one busy subscriber on each worker | unvalidated |

## Lab validation (Step 1: A-1 to A-4 and A-6)

Step 1 was executed on `Rex Claude` (`Linux 7.4.0-ze x86_64`) against FD.io VPP `v26.06-release` (`c3200b88dc46bd380f00a49ca3392a102cc1980b`) with all `third_party/vpp-patches-v26.06/` root and `ze/` patches applied cleanly (`--fuzz=0`), using unprivileged `NET_ADMIN` Docker containers (`ze-vpp-deployment`) and `/dev/ppp`. No product code was modified.

### A-1: Output features on `pppoe_session` (`validated`)

- **Source (`src/vnet/ip/ip4_forward.c`, `src/vnet/ip/ip6_forward.c`, `src/plugins/pppoe/pppoe.c`, `src/plugins/policer/policer_node.c`, `src/plugins/policer/police_inlines.h`):** `pppoe_update_adj` installs midchain adjacencies built by `pppoe_build_rewrite` (14 B Ethernet + optional 4 B 802.1Q VLAN tag + 6 B PPPoE + 2 B PPP protocol = 22 B untagged or 26 B tagged) with `pppoe_fixup` and stacks them on `interface_tx_dpo_add_or_lock` for `encap_if_index`. Before `ip4_rewrite_inline` (`ip4-midchain`) or `ip6_rewrite_inline` (`ip6-midchain`) writes the rewrite, it advances `current_data` back by `-rw_len`, records `vnet_buffer(b)->ip.save_rewrite_length = rw_len`, sets `vnet_buffer(b)->sw_if_index[VLIB_TX]`, and calls `vnet_feature_arc_start_w_cfg_index` on `ip4-output` / `ip6-output`. When `policer-output` runs, `policer_police` measures `vlib_buffer_length_in_chain(vm, b)` (`policer_l2_overhead` returns `0` on `VLIB_TX`).
- **Live trace (`show trace` and `show policer`):** Injecting one 48 B IPv4 UDP packet and one 64 B IPv6 UDP packet over `host-veth-core` (`af-packet-input`) to `pppoe_session0` with `policer output name dl` enabled produced:
  - IPv4: `af-packet-input -> ethernet-input -> ip4-input -> ip4-lookup -> ip4-midchain -> policer-output -> tunnel-output -> host-veth-dp-output -> host-veth-dp-tx` (`length 70`).
  - IPv6: `af-packet-input -> ethernet-input -> ip6-input -> ip6-lookup -> ip6-midchain -> policer-output -> tunnel-output -> host-veth-dp-output -> host-veth-dp-tx` (`length 86`).
  - `show policer` counted `conform 2 packets, 156 bytes` (`70 + 86 = 156`), confirming both families hit `ip4-output`/`ip6-output` with the 22 B rewrite already accounted in buffer length.
- **Design implication:** The shaper must subtract `vnet_buffer(b)->ip.save_rewrite_length` (never a fixed constant `22`, because VLAN-tagged access adds 4 bytes) when charging the token bucket so IP-layer shaping matches the Linux kernel `tbf` plane.

### A-2: `"down"` before free under worker barrier (`validated`, handoff caveat confirmed)

- **Source (`src/plugins/pppoe/pppoe.c`, `src/vlibapi/api_shared.c`, `src/vlib/cli.c`, `src/vnet/interface.c`, `src/vlib/main.c`, `src/vlib/threads.h`):** In `vnet_pppoe_add_del_session` (delete branch), VPP runs `pppoe_ze_retire_interface` (detaching features and policer bindings), `pppoe_ze_routes_forget`, `vnet_reset_interface_l3_output_node`, and `vnet_sw_interface_set_flags(vnm, t->sw_if_index, 0)` (which clears `VNET_SW_INTERFACE_FLAG_ADMIN_UP` and runs `admin_up_down_function` callbacks inside `vnet_sw_interface_set_flags_helper`) BEFORE setting `VNET_SW_INTERFACE_FLAG_HIDDEN`, pushing `t->hw_if_index` onto `free_pppoe_session_hw_if_indices`, clearing `session_index_by_sw_if_index`, removing the session FIB route, and returning `t` via `pool_put`. Both `pppoe` and `pppoe_ze_*` API handlers register with `is_mp_safe = 0`, so `msg_handler_internal` holds `vl_msg_api_barrier_sync()` -> `vlib_worker_thread_barrier_sync()` across the delete (CLI commands likewise hold worker barrier sync). Note that `vnet_pppoe_del_session` (unused patch `0013` auto-discovery path) deletes the HW interface instead of recycling `free_pppoe_session_hw_if_indices`, also after `"down"`.
- **Handoff interaction (`vlib_main_or_worker_loop` / `vlib_worker_thread_barrier_check`):** Workers check the barrier flag at the top of the main loop before calling `vlib_frame_queue_dequeue`. Frames already queued to another worker via `vlib_buffer_enqueue_to_thread` before the barrier stay in the lockless ring until after barrier release. Therefore, the worker barrier makes `"down"` + cleanup atomic with active nodes, while the per-shaper generation counter remains necessary to drop stale handoff frames after barrier release.
- **Live 2-worker churn (`workers 2`):** Under continuous IPv4 flood across `host-veth-c0` (`vpp_wk_0`) and `host-veth-c1` (`vpp_wk_1`), 25 `create pppoe session` / `policer output` / `down` / `unapply` / `del` cycles plus a delete with `policer-output` still attached kept `vpp_main` PID `85` unchanged, exercised `policer-output-handoff` (`1216` vectors on `vpp_wk_0`), `policer-output` (`2436` vectors on `vpp_wk_1`), and `tunnel-output` (`1765` vectors on `vpp_wk_1`), policed `1714` conform (`209,108` B) and `722` violate (`88,084` B) packets (122 B/pkt = 100 B IP + 22 B rewrite), and reused `sw_if_index 5` cleanly for the next session with zero residual output features.

### A-3: Live session adjacency stability (`invalidated`)

- **Source (`src/vnet/fib/fib_path.c`, `src/vnet/adj/adj.c`, `src/vnet/adj/adj_nbr.c`, `src/vnet/adj/adj_midchain_node.c`):** Because `pppoe_hw_class` sets `VNET_HW_INTERFACE_CLASS_FLAG_P2P`, `fib_path.c` maps both interface routes and explicit-next-hop routes via `pppoe_session` to a single zero-NH adjacency per `(proto, link, sw_if_index)` via `adj_nbr_add_or_lock(..., &zero_addr, sw_if_index)`, then immediately calls `adj_unlock(ai)`. IPv4 and IPv6 maintain independent `adj_index` allocations (`VNET_LINK_IP4` vs `VNET_LINK_IP6`). When all routes and addresses for one family are withdrawn while the session stays UP (as in `session_routes.go` `RemoveAddress` / `withdrawFamily`), `fib_node_unlock` drops locks to zero and `adj_last_lock_gone` calls `adj_delegate_adj_deleted(adj)`, acquires `vlib_worker_thread_barrier_sync`, and frees that `adj_index`.
- **Live lab (`pppoe_session0` with `disable-fib`, matching `session.go`):** With IPv4 (`10.0.0.2/32`) and IPv6 (`2001:db8:1::2/128` plus `2001:db8:abcd::/48 via fe80::2`), `pppoe_session0` held IPv4 `[@5]` and IPv6 `[@6]`. Deleting `2001:db8:abcd::/48` left `[@6]` active. Deleting the last IPv6 route (`2001:db8:1::2/128`) while `pppoe_session0` remained UP freed `[@6]` (`[@5]` stayed active). Creating `pppoe_session1` and adding `2001:db8:9::2/128` immediately reused **`[@6]`** for `pppoe_session1`. Re-adding `2001:db8:1::2/128` on still-live `pppoe_session0` allocated a new index **`[@7]`**. (Changing MTU `9000 -> 1400` and bouncing underlay `host-veth-dp` down/up preserved `[@5]` and `[@7]`.)
- **Design implication:** Flushing queues only on interface `"down"` is insufficient for dual-stack sessions. If `pppoe_session0` drops IPv6 while IPv4 stays up, held IPv6 packets in the shaper queue retain `adj_index = 6` and, if `pppoe_session1` claims `[@6]`, would transmit to `pppoe_session1`. The shaper plugin must also invalidate/flush queued buffers for a deleted `adj_index` (for example via an `adj_delegate_adj_deleted` / adjacency-deletion hook synchronized across workers, or explicit family flush before FIB route removal).

### A-4: Direct dispatch from delayed release node (`validated` with `tunnel-output` target)

- **Source (`src/vnet/ip/ip4_forward.c`, `src/vnet/ip/ip6_forward.c`, `src/vnet/interface.c`, `src/vnet/feature/feature.c`, `src/vnet/config.c`, `src/vnet/adj/adj_midchain_node.c`):** Although `VNET_FEATURE_ARC_INIT` for `ip4-output` and `ip6-output` declares `.last_in_arc = "interface-output"`, `vnet_pppoe_add_del_session` calls `vnet_set_interface_l3_output_node(vnm->vlib_main, sw_if_index, (u8 *) "tunnel-output")`, overriding the per-interface end node to `"tunnel-output"` (sibling of `"adj-midchain-tx"`). Calling `vnet_feature_get_end_node(arc_index, sw_if_index)` therefore returns `"tunnel-output"` while the session is active (until `vnet_reset_interface_l3_output_node` restores `"interface-output"` on delete). Both `ip4-midchain` and `ip6-midchain` have already prepended the rewrite, set `sw_if_index[VLIB_TX]`, and executed `pppoe_fixup` before `ip4-output`/`ip6-output` features run. `adj_midchain_tx_inline` (`tunnel-output`) reads only `vnet_buffer(b)->ip.adj_index[VLIB_TX]`, stacks onto `adj->sub_type.midchain.next_dpo`, and updates `VNET_INTERFACE_COUNTER_TX` for `adj->rewrite_header.sw_if_index`.
- **Live trace:** Both IPv4 and IPv6 traces stepped directly from `policer-output` (`next 2`) into `tunnel-output` and then `host-veth-dp-output`, never entering `interface-output`. Because the timed release node runs outside the output feature arc's feature-to-feature config table, it maps the node index returned by `vnet_feature_get_end_node` (namely `tunnel-output`) via `vlib_node_add_next` and verifies both session generation (`A-2`) and live adjacency validity (`A-3`) before enqueuing.

### A-6: Kernel `tbf` on `pppN` byte accounting (`validated`)

- **Ze source (`internal/plugins/traffic/netlink/translate_linux.go`) and kernel lab (`Linux 7.4.0-ze x86_64`, `ppp0` via `/dev/ppp` `PPPIOCNEWUNIT`, `addr_len 0`, `mtu 1500`):** Ze installs an unpadded root `netlink.Tbf` (`Rate = RateBps/8`, `Limit = max(rate, 2048)`, 125 ms `Buffer`) with no link-layer `overhead`. Across four fresh `tc qdisc add dev ppp0 root tbf rate 800kbit burst 1600 limit 400000` trials:
  - IPv4 48 B (`N = 2000`, 20 B IP4 + 8 B UDP + 20 B payload): `tc -s qdisc` reported `Sent 96000 bytes 2000 pkt` (`48.000 bytes/pkt`, `0.9514 s`, effective IP rate `807.3 kbps`).
  - IPv4 32 B (`N = 3000`, 20 B IP4 + 8 B UDP + 4 B payload): `Sent 96000 bytes 3000 pkt` (`32.000 bytes/pkt`, `0.9497 s`, effective IP rate `808.7 kbps`).
  - IPv6 64 B (`N = 2000`, 40 B IP6 + 8 B UDP + 16 B payload): `Sent 128000 bytes 2000 pkt` (`64.000 bytes/pkt`, `1.2688 s`, effective IP rate `807.0 kbps`).
  - IPv4 1400 B (`N = 100`, 20 B IP4 + 8 B UDP + 1372 B payload): `Sent 140000 bytes 100 pkt` (`1400.000 bytes/pkt`, `1.3854 s`, effective IP rate `808.4 kbps`).
- **Design implication (`Choices for Thomas` C-1 to C-4):** Subtracting `vnet_buffer(b)->ip.save_rewrite_length` in VPP matches Linux kernel `pppN` `tbf` IP-byte accounting cleanly across both IPv4 and IPv6, keeping C-2's cross-plane burst semantics consistent; C-1, C-3, and C-4 remain open decisions unaffected by Step 1.

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A TCP download far above a rate of 20 Mbit/s | The customer receives the rate, measured over 10 seconds, within the tolerance set at design | A burst up to the configured burst |
| AC-2 | A short burst above the rate that fits in the queue | Every packet arrives, later | None: a drop here is policing |
| AC-3 | More traffic than the queue holds | New packets are dropped and counted as "queue full". The delay stays below the queue time | - |
| AC-4 | One flow, received by several workers | Packets arrive in the order they were sent | - |
| AC-5 | IPv4 and IPv6 together | Both share one rate | - |
| AC-6 | A CoA halves the rate during a download | The new rate holds within the queue time. No packet is lost by the change | Drops because the shorter queue is full |
| AC-7 | A CoA fails for upload after download was applied | Both old rates are active again, and the CoA is refused | - |
| AC-8 | A session ends with a full queue, and the next customer gets the same interface | The next customer receives no packet of the first, and has only their own rate | - |
| AC-9 | Many sessions come and go under load | VPP keeps its process ID. Every buffer comes back | - |
| AC-10 | Many full queues, more than the buffer share allows | Drops are counted as "share used up". Customers below their rate, and other traffic, lose nothing | - |
| AC-11 | 10,000 idle shaped sessions | No measurable extra load, against the same sessions without a shaper | - |
| AC-12 | `htb` with the VPP backend | Refused at commit, naming the backend and `tbf` | `tbf` |
| AC-13 | Buffers too few for the queue time and output rate | The commit says so, with the number needed | - |

## Tests
| Level | What |
|-------|------|
| Plugin, in VPP's own test framework | Rate, order, limits, end of session, late packets between workers |
| Ze unit tests with a stand-in for VPP | Order of the calls at start, change and end; rollback; refusals |
| Real VPP lab | AC-1 to AC-10 with a PPPoE client |
| Known host | AC-11, evenness of sending, cost of a packet, loss at hand-over |

Each safety test must fail when its protection is removed: the order at the end,
the changing number, and the buffer share.

## Subsystems changed
- `third_party/vpp-patches-v26.06` - the plugin
- `internal/component/l2tp/pppoe/dataplane/vpp` - the second controller and its calls
- `internal/component/l2tp/subscriber` - the capability, if the present seam does not carry it
- `internal/component/vpp` - the buffer check, and loading the plugin

## Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Queue time | (a) recommended: 50 ms by default, set by the operator; (b) 100 ms; (c) one second as on the kernel, which needs far more buffers | |
| C-2 | Burst | (a) recommended: one short value for both planes, decided together with the kernel shaper; (b) 125 ms as on the kernel today, which sends large bursts to the access network | |
| C-3 | Share of buffers for all queues | (a) recommended: one quarter, set by the operator; (b) one half | |
| C-4 | Licence of the plugin | (a) recommended: VPP's licence, so that it can be offered to FD.io; (b) Ze's licence | |

## Order of work
1. Prove A-1 to A-4 and A-6 in the lab with no product code. **Done:** A-1, A-2, A-4, and A-6 validated; A-3 invalidated (dual-stack IPv6 withdrawal frees and can reassign the IPv6 `adj_index` while the session stays UP, so the design must flush queued packets on adjacency deletion as well as interface down).
2. The plugin with one worker: rate, queue, limits, end of session.
3. Several workers: owner, hand-over, order.
4. Ze: controller, transaction, commit checks, show.
5. Load on a known host: A-5, A-7, AC-11.
