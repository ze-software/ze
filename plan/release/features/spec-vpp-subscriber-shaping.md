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
| Updated | 2026-12-29 |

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
| PPPoE packets do pass the output features: the PPPoE adjacency is a "midchain", and `ip4-midchain` and `ip6-midchain` start the output features | `src/plugins/pppoe/pppoe.c` `pppoe_update_adj`; `ip4_forward.c`, the `ip4-output` arc | The shaper can be an output feature. This also settles, by reading, the open point of the policer design |
| At that place the packet already has its Ethernet and PPPoE headers | `ip4_forward.c`, `ip4_rewrite_inline` | The rate must subtract them, or a customer with small packets gets less |
| VPP can hand packets to another worker, and drops them when that worker is behind | `vlib_buffer_enqueue_to_thread`; the policer already does it (`policer_node.h`, `policer_handoff`) | One worker can own a subscriber, with no locks |
| A node can ask to run at a given time, in steps of 10 microseconds, on any worker | `vlib_node_schedule` in `node_funcs.h`; `VLIB_TW_TICKS_PER_SECOND` in `tw_funcs.h` | No work at all when nothing is queued |
| VPP's own delay simulator holds packets and sends them later | `src/plugins/nsim/` | Holding packets outside a node is an accepted pattern |
| Each held packet occupies one buffer of 2048 bytes, whatever its size. Ze's default is 128,000 for each NUMA node | `ze-vpp-conf.yang`, leaf `buffers` | Queues can starve all forwarding. See below |
| **Ending a PPPoE session does not delete its interface.** VPP sets it down, hides it, and gives it to the next customer. No "interface deleted" event fires | `pppoe.c`, `vnet_pppoe_add_del_session`, `free_pppoe_session_hw_if_indices` | A cleanup that waits for a delete event never runs. The next customer would inherit the queue and the rate |
| A held packet stores the number of its adjacency and takes no reference | `adj_midchain_node.c` | If the session goes first, the packet can crash VPP or reach another customer |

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
| Rate | A token bucket that counts bytes of the IP packet. A packet may take the bucket below zero, and the next one waits longer | A packet larger than the bucket can never block the queue for good |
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
| Ze is not there at the end | The plugin also cleans up when the interface goes **down**, which VPP does before it frees the session. It MUST NOT rely on a delete event | Safe when another client deletes the session |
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
| A-1 | Output features run for traffic to a `pppoe_session` interface | Read in VPP's source, not run | Another place in the path | Lab: a packet trace | unvalidated |
| A-2 | At the end of a session VPP signals "down" before it frees the session, while the workers are stopped | The order is read in `pppoe.c`; that the workers are stopped was not checked | Ze's order at the end is the only protection | Read the API handler, then a lab with sessions that come and go under load | unvalidated |
| A-3 | The adjacency of a session stays the same while the session lives | Not checked | Empty the queue when it changes | Read the adjacency code; test an IPv6 change on a live session | unvalidated |
| A-4 | A packet released later can go straight to the last step of the output path | The shaper is the last feature | Keep and check the saved path of the packet | Read `vnet_feature_get_end_node`; lab | unvalidated |
| A-5 | Steps of 10 microseconds, and the time of one worker loop, are even enough | Not measured | Poll, or send small groups | Measurement on a known host | unvalidated |
| A-6 | The kernel `tbf` on a `pppN` interface counts the bytes of the IP packet | Not checked | Count what the kernel counts | Kernel lab with small packets | unvalidated |
| A-7 | Handing over between workers does not lose packets at normal load | VPP drops when the other worker is behind | Larger hand-over queue, or a better spread | Load test with one busy subscriber on each worker | unvalidated |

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
1. Prove A-1 to A-4 and A-6 in the lab with no product code. A wrong answer returns here.
2. The plugin with one worker: rate, queue, limits, end of session.
3. Several workers: owner, hand-over, order.
4. Ze: controller, transaction, commit checks, show.
5. Load on a known host: A-5, A-7, AC-11.
