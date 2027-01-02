# DDoS Detection and Auto-Mitigation

Ze can automatically detect volumetric DDoS attacks on its interfaces, mitigate
them locally or upstream, and report incidents to the Flowtriq cloud.

## Overview

The system has four independent components, each enabled separately:

| Component | Plugin | What it does |
|-----------|--------|-------------|
| **Detector** | `ddos-detect` | Watches interface rates, learns a baseline, triggers when traffic exceeds the dynamic threshold |
| **Local responder** | `ddos-local` | Installs an nftables drop rule on the host when an attack is detected |
| **FlowSpec responder** | `ddos-flowspec` | Announces a surgical FlowSpec (or RTBH) rule upstream via BGP |
| **Flowtriq reporter** | `ddos-flowtriq` | Reports incidents to the Flowtriq cloud API. It only reports: it takes no mitigation command from Flowtriq |

Each component subscribes to the detector's events independently. You can run
the detector alone (monitoring only), detector + local (on-host protection),
detector + flowspec (upstream mitigation), or all four. The other three do
nothing without the detector of the same router. `ze doctor` warns when a
responder in `enforce` has no enabled detector (see "A responder without a
detector").

## What Ze drops on the router itself

Ze can stop attack traffic without help from another router or a cloud service.
There are two ways, and both use nftables on the Linux kernel data plane:

| Way | What starts it | What to configure |
|-----|----------------|-------------------|
| `ddos local` | Ze detects the attack and names its victim | `ddos detect enabled true`, a flow source and `ddos local response-level enforce` |
| `flowspec-firewall` | Another router sends a BGP FlowSpec rule | See [FlowSpec protected router](../flowspec-protected-router/index.md) |

Limits of the automatic drop:

- `ddos local` starts in `alert`: it logs the rule and installs nothing until you set `enforce`.
- It protects the router's own addresses. Set `ddos local forward-mitigation true` to protect the hosts behind it too.
- The rule drops all traffic that matches it, so it can also stop legitimate traffic to the victim.
- The attack still fills the link into the router. When the link itself is full, announce a rule upstream with `ddos flowspec`.
- With the VPP data plane, Ze detects the attack but cannot name the victim, so it installs no automatic drop.
<!-- source: internal/plugins/ddos/local/responder.go -- hookForDirection, onDetected, onCharacterized -->
<!-- source: internal/plugins/ddos/local/match.go -- buildDropTerm -->
<!-- source: internal/plugins/flowspec-firewall/engine.go -- applyRules -->

## Quick Start

### Alert-only mode (monitoring, no mitigation)

```ze
ddos {
    detect {
        enabled true
    }
    local {
        response-level alert
    }
}
```

The detector watches interface rates and emits events. The local responder logs
what it would do but installs no rules. Check the logs for
`ddos-local: alert mode, would mitigate`.

### Local mitigation mode

```ze
ddos {
    detect {
        enabled true
        policy {
            default-action deny
            rule 10.0.0.0/8 { action allow; match destination; scope mitigation }
            rule 192.168.0.0/16 { action allow; match destination; scope mitigation }
        }
    }
    local {
        response-level enforce
    }
}
flow-export {
    conntrack {
        enabled true
    }
}
```

On attack detection the detector identifies the victim by querying on-box flow
data, then emits the target so the local responder installs an nftables drop
rule for it. The `ddos detect policy` `allow` rules prevent auto-mitigation from
ever blocking management, DNS, or other critical prefixes.

By default the local responder protects the addresses of the router itself. To
drop an attack on a host behind the router too, set `ddos local
forward-mitigation true` (see [Direction](#direction-local-vs-remote)).

**Target identification needs a flow source.** The detector sees that an
interface receives too much traffic. It reads the attacked address, the victim,
from one of two sources. Without either, the detector still reports the attack
with no victim, and no responder can act on it.

- **`flow-export conntrack`** records the destination of each flow, so it can name
  an address of the router and a host behind it. The detector takes the
  destination with the most packets in the recent flows, so a destination with
  more traffic than the attack can still be named instead. The kernel must track
  connections and count their packets: load `nf_conntrack`, use a firewall rule
  that reads the connection state, and set the sysctl
  `net.netfilter.nf_conntrack_acct` to 1. The Ze appliance does this itself.
- **`traffic usage`** with `track-ip` counts the destination of the packets that
  LEAVE an interface. For packets that arrive it counts the source only. It
  answers sooner than conntrack, and its answer can be missing or wrong, as the
  next table shows.

What `traffic usage` can name:

| Attack | What the detector reads from `traffic usage` |
|--------|----------------------------------------------|
| On a host behind the router | The victim is counted on the interface the traffic leaves by. The detector asks the attacked interface first, and the other interfaces only when that one counted no destination. Other traffic that leaves the attacked interface is then taken for the victim |
| On an address of the router | The victim is never counted, because the traffic leaves by no interface. The detector finds no victim, or takes the destination of other traffic, such as the replies of the router |
| On an interface that `traffic usage` does not list | No victim. The detector does not try the other interfaces |

The detector ranks the bytes counted since Ze attached its counters to the
interface, not the bytes of the attack. A destination that was busy for days can
win over one attacked for seconds.

A wrong victim has these results in `response-level enforce`:

| Responder | Result of a wrong victim |
|-----------|--------------------------|
| `ddos local`, `forward-mitigation false` (the default) | The wrong address is remote, so no drop is installed and the attack continues |
| `ddos local`, `forward-mitigation true` | The traffic the router forwards to an innocent address can be dropped |
| `ddos flowspec`, `blackhole-fallback true` | On a critical attack, a rule can be announced that discards the traffic to an innocent address |
| `ddos flowspec`, with `flow-export conntrack` enabled too | A rule for an innocent address can be announced at any severity |

Conntrack does not correct a wrong victim. When `traffic usage` names an
address, the detector reads only the flows to that address.

What to configure:

- **The router's own addresses can be attacked.** Enable `flow-export conntrack`,
  as in the example above, and do not set `track-ip` in `traffic usage`. The
  detector then reads the victim from the recorded flows. Keep `ddos detect
  characterize-enable` true, its default.
- **You use `traffic usage` with `track-ip`.** List every interface of the router
  under `traffic usage interfaces`: the ones an attack can arrive on, and the ones
  the traffic leaves by. `ze doctor` does not report a missing one, because one
  listed interface is enough for it.
- **Protect the addresses that must never be blocked** with `ddos detect policy`
  `allow` rules.

The first drop matches the victim address. Characterization (below) then narrows
it in place to the attack's protocol, ports and TCP flags. With conntrack alone
there is no first drop: the drop goes in when characterization names the victim.
<!-- source: internal/plugins/ddos/detect/characterize.go -- characterizeTarget, characterizeTargetBoxWide, bestDestinationBytes, queryRecentFlows, dominantDestination -->
<!-- source: internal/plugins/trafficusage/program_linux.go -- buildCollectionSpec: ingress keys the source address, egress the destination -->
<!-- source: internal/plugins/trafficusage/show.go -- handleShowTrafficUsage refuses an interface it does not monitor -->
<!-- source: internal/plugins/ddos/local/responder.go -- hookForDirection, onCharacterized -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onDetected, onCharacterized -->
<!-- source: internal/plugins/flowexport/conntrack_setup_appliance_linux.go -- ensureConntrackTracking -->

The flow sources are the `traffic-usage` plugin (build tag `ze_trafficusage`)
and `flow-export` (`ze_flowexport`). A build that carries neither refuses
`ddos detect enabled true` at `ze config validate`, at commit, at daemon start
and at SIGHUP reload, naming both tags as alternatives in its fix line. `ze
doctor` gives the same refusal as `doctor-config-parse`, and stops before the
flow source checks.
<!-- source: internal/component/doctor/doctor.go -- a configuration ReadConfig refuses ends the run -->
A build that carries either accepts it, and whether that source is configured stays the
`doctor-ddos-detect-no-flow-source` warning of `ze doctor`. Enabling detection
starts no flow source: the source you configure (`flow-export` or
`traffic usage`) starts from its own config block, and one you do not
configure does not run.
`anomaly detect enabled true` gets the same treatment, for the same two sources.

`ddos flowspec response-level enforce` announces through the BGP subsystem, so a
build without `ze_bgp` refuses it the same way, naming `ze_bgp`;
`response-level alert` announces nothing and is accepted in every build.
<!-- source: internal/plugins/ddos/detect/register.go -- ConfigNeeds -->
<!-- source: internal/plugins/anomaly/detect/register.go -- ConfigNeeds -->
<!-- source: internal/plugins/ddos/flowspec/register.go -- ConfigNeeds, bgpPlugin -->

The drop rule is removed automatically when the attack stops (the detector
observes RxPps falling below threshold, which works because nftables drops occur
after the kernel NIC RX counter), when it reaches `max-mitigation-duration`, and
when a `commit` turns mitigation off, and when a `commit` deletes the `ddos
local` block or the `ddos` block that holds it. The table under "When the clear
never comes" gives each case.

### Attack characterization (Stage 2)

With `flow-export` conntrack enabled, the detector runs a second, finer pass on
the trigger: it queries the flow-export recent-flow ring for flows to the victim,
classifies the attack, and emits a characterized signal so responders install a
surgical rule and then narrow the local drop in place:

- **reflection** -- UDP with a dominant amplifier source port (DNS 53, NTP 123,
  SNMP 161, CLDAP 389, SSDP 1900, Memcached 11211, ...): matches proto + source port.
- **syn-flood** -- TCP dominated by half-open conntrack states: matches proto + SYN flag.
- **icmp-flood** -- ICMP dominant: matches proto.
- **udp-flood** -- UDP dominant without a reflector: matches proto (and dominant dst port).
- **generic-flood** -- no clear signature (includes fragment floods, which have no
  on-box conntrack signal): coarse destination-prefix drop.

Both `traffic-usage` and the recent-flow ring handle IPv4 and IPv6.
Characterization runs off the detection hot
path with a bounded timeout and degrades to the coarse target when no flow
source is reachable.
<!-- source: internal/plugins/ddos/detect/characterize.go -- classifyFlows: family + narrowest VectorTuple from the recent-flow ring -->

**Characterization refreshes the ring on demand.** The recent-flow ring is
normally refreshed only at each conntrack dump (every `flow-export`
`active-timeout` seconds, default 60s). To avoid classifying against a pre-attack
ring, detection forces the refresh: `ddos-detect` emits `AttackDetected`,
`flow-export` responds with an immediate out-of-band conntrack dump, and the
classifier then polls the ring for up to `characterize-timeout` until it reflects
the attack. So a just-started flood is characterized promptly regardless of
`active-timeout`; if the ring still never yields discriminating flows within the
budget, ddos local keeps the coarse destination drop it installed on the fast
signal (still protective, just not narrowed). ddos-flowspec has no such
fallback: see "When characterization does not happen" below. Lowering `active-timeout` is no longer required
for responsive characterization (it still governs NetFlow/IPFIX export cadence).
<!-- source: internal/plugins/flowexport/register.go -- AttackDetected subscription forces conntrackWorker.Refresh -->
<!-- source: internal/plugins/ddos/detect/characterize.go -- awaitClassifiableFlows polls the ring within characterize-timeout -->

Inspect the ring directly:

```
show flow recent                     # all recent conntrack flows (bounded to recent-flow-ring)
show flow recent | limit dst 203.0.113.42    # flows to a destination prefix or address
```
<!-- source: internal/plugins/flowexport/cmd_show.go -- handleShowFlowRecent -->

Each signal carries a graded **severity** from the peak-to-threshold ratio:
`medium` (>=1x), `high` (>=2x), `critical` (>=5x). The FlowSpec responder can use
`critical` to engage an immediate blackhole (below). The severity is graded once,
when the detector triggers, from the highest rate seen above the threshold up to
that moment. It is not revised while the attack continues: the `AttackOngoing`
events that follow carry the current rates and no severity.
<!-- source: internal/core/ddosevent/event.go -- GradeSeverity -->
<!-- source: internal/plugins/ddos/detect/detector.go -- applyTick (peakRxPps), onAttackStart (one grade at trigger) -->
<!-- source: internal/plugins/ddos/detect/characterize.go -- characterizeAndEmit calls GradeSeverity -->
<!-- source: internal/core/ddosevent/event.go -- AttackOngoing has no severity -->

### Upstream FlowSpec mitigation

This setup needs a flow source, and `flow-export` with `conntrack` enabled is the
one that works. The responder builds its rule from the protocol, ports and flags
of recorded flows. `traffic usage` alone names a victim and records no flows, so
with it alone no surgical rule is announced. No flow collector is needed.
`ze doctor` reports a missing source as `doctor-ddos-flowspec-no-flow-data`.

```ze
flow-export {
    conntrack {
        enabled true
    }
}
ddos {
    detect {
        enabled true
        policy {
            default-action deny
            rule 10.0.0.0/8 { action allow; match destination; scope mitigation }
        }
    }
    flowspec {
        response-level enforce
        action rate-limit
        rate-limit-bytes 1000000
        hold-down 300
        probe-interval 60
    }
}
```

Once the attack is characterized, a surgical BGP FlowSpec rule is announced to the
configured upstream peer, matching the attack's protocol, ports, and flags. The
FlowSpec responder waits for characterization by default rather than acting on the
fast signal: announcing upstream blinds the box behind the filter, so the rule
must be right the first time. Once a `flowspec` block is present, its `action` is
mandatory (no default, because neither choice is universally safe); a `ddos` block
without `flowspec` needs none: `rate-limit` announces an RFC 8955
traffic-rate of `rate-limit-bytes` bytes/sec (preserving legitimate traffic up to
that rate), while `discard` drops the whole characterized flow. A `rate-limit-bytes`
of `0` is valid and is equivalent to `discard`; `action rate-limit` without a
`rate-limit-bytes` is a configuration error (no rate is fabricated).
<!-- source: internal/plugins/ddos/flowspec/config.go -- Validate: action mandatory; rate-limit requires rate-limit-bytes; 0 == discard -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- renderFlowspecCommand emits update text extended-community [rate-limit:<bps>] mp <fam> add <components> -->


**Blackhole fallback.** With `blackhole-fallback true`, a `critical`-severity
attack (peak >= 5x threshold) engages an immediate upstream `discard` on the fast
signal without waiting for characterization -- the escape hatch when local
filtering cannot hold the flood. Because the grade is fixed when the detector
triggers, an attack that triggers below five times the threshold and then grows
is not treated as `critical`, and blackhole-fallback does not fire for it. With
characterization enabled, the characterized announcement still follows. The
fallback takes its victim from `traffic usage`, which can name the wrong address:
read "Target identification needs a flow source" above before you enable it.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onCharacterized announces; onDetected blackholes only on critical + policy; onOngoing feeds only probeTick -->
<!-- source: internal/plugins/ddos/detect/detector.go -- onAttackStart -->

**When characterization does not happen.** ddos-flowspec announces on the fast
signal only when `blackhole-fallback` is `true` and the attack is `critical`.
Every other detection waits for the characterized event. With
`characterize-enable false`, or when characterization finds no classifiable
flows within `characterize-timeout`, the detector emits no characterized event,
so a `medium` or `high` attack is never announced upstream. The only trace is
the INFO line `ddos-flowspec: awaiting characterization before announcing`; a
run with no flows also counts in
`ze_ddos_detect_characterize_fallback_total`. If you rely on FlowSpec for
attacks below `critical`, keep `characterize-enable true` with a flow source
configured. ddos local does not wait: it installs its coarse drop on the fast
signal when `traffic usage` names a victim it covers, so it still protects that
victim when characterization does not happen.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onDetected, onCharacterized -->
<!-- source: internal/plugins/ddos/detect/characterize.go -- characterizeFromFlows returns on !CharacterizeEnable and on no flows (incFallback) -->
<!-- source: internal/plugins/ddos/local/responder.go -- onDetected applies the coarse drop -->

**A detection while the plugin starts.** At startup and on restart,
ddos-flowspec waits for the daemon's post-startup callback. On restart the
daemon first reconciles the replacement's peer permissions. The responder
then tries to withdraw any recorded rule before it listens for detections.
A configuration reload during that wait does not start detection handling.
If the callback never arrives, the responder stays idle. Check `ze doctor`
for a delivery failure or a recorded rule that could not be withdrawn.

Detections delivered before the responder subscribes are lost. The detector
reports each attack once, so that attack is announced only if its characterized
event arrives after subscription, or once the attack clears and triggers again.
<!-- source: internal/plugins/ddos/flowspec/register.go -- runEngine: OnAllPluginsReady withdraws the recorded rule, then subscribes -->

**Clearing under FlowSpec mitigation:** once the upstream drops the attack
traffic, it no longer reaches Ze, so Ze cannot see whether the attack continues.
The rule normally stays until `max-mitigation-duration` ends, one hour by
default. Ze does not change the announced rule in the meantime: it lets no test
traffic through.

| Case | What Ze does |
|------|--------------|
| The upstream drops the attack | The traffic falls below the detection threshold. The leak-probe stops counting, the responder ignores the detector's clear, and the rule stays until `max-mitigation-duration` ends |
| The attack stops | The same. Ze cannot tell this case from the one above |
| The attack still reaches Ze above the detection threshold | The leak-probe runs (below). It usually keeps the rule, and `max-mitigation-duration` then ends it |

The *leak-probe* only measures the traffic that reaches Ze. It counts evaluations
in which the detector still sees the attack, one for each `check-interval`. After
`hold-down` and then `probe-interval` such evaluations, it compares the receive
rate of the busiest interface, all traffic included, with `probe-rate`:

- One evaluation at or above `probe-rate` ends the probe. The hold-down doubles,
  up to `backoff-cap`, and the count starts again. The log says `probe saturated,
  re-tightening`, but the rule does not change.
- `probe-window` evaluations in a row under `probe-rate` withdraw the rule. The
  detector still sees the attack at that moment, so this can lift the rule during
  a flood of small packets. Ze does not announce it again until the attack clears
  and a new one is detected.
<!-- source: internal/plugins/ddos/flowspec/probe.go -- Tick -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onCleared, probeTick, onOngoing -->
<!-- source: internal/plugins/ddos/detect/detector.go -- applyTick emits AttackOngoing only while above the threshold -->

What to do as an operator:

- Set `max-mitigation-duration` to the longest time you accept a rule without a
  check. When it ends, the rule is withdrawn even if the attack continues
  upstream. If the detector had cleared and the flood comes back, Ze detects and
  characterizes it again, then announces a new rule.
- Do not set `max-mitigation-duration 0` unless you remove rules by hand. With
  `0`, a rule that works upstream stays with no time limit.
- To lift a rule early, ask the upstream whether the attack is over, then commit
  `ddos flowspec response-level alert`. That withdraws the rule at once. Commit
  `enforce` again afterwards.
- To make sure the leak-probe never withdraws a rule, set `probe-rate 1`.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- enforceMaxDuration, withdrawForConfig -->
<!-- source: internal/plugins/ddos/flowspec/register.go -- replaceResponder -->

**Withdraw paths.** A FlowSpec announce is withdrawn when any of these happens:

| Trigger | What it means |
|---------|---------------|
| `max-mitigation-duration` expires | The usual end of a rule. The wall-clock cap fires even when the attack went quiet and `AttackOngoing` stopped arriving. Checked once a second; `0` means no cap |
| The leak-probe measures less than `probe-rate` for a whole `probe-window` | The detector still sees the attack, but the busiest interface receives less than `probe-rate`. It does not mean that the flood has stopped |
| Characterization carries the exemption decision | The traffic policy exempts this attack from the mitigation action, so a blackhole fallback installed on the fast signal is taken back |
| Characterization reclassifies the victim as local | The box is mitigating it on-host, so the upstream rule must not stand for it |

The last two follow the detector's contract: the characterized event is
authoritative, so a responder withdraws whatever the fast `AttackDetected` path
installed. The reclassification case is real rather than theoretical, because
characterization re-derives direction from the narrowed victim: a /24 that looked
remote can narrow to a box-owned /32 after the blackhole fallback is already
announced.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onCharacterized, enforceMaxDuration -->
<!-- source: internal/plugins/ddos/detect/characterize.go -- direction re-classified from the narrowed victim -->

### Flowtriq cloud reporting

```ze
ddos {
    flowtriq {
        enabled true
        api-base "https://flowtriq.com/api/v1"
        source-address auto
        api-key YOUR_API_KEY
        node-uuid YOUR_NODE_UUID
    }
}
```

Incidents are reported to the Flowtriq cloud API in real time: open on detection,
update every few seconds with current rates, resolve when the attack ends. The
Flowtriq dashboard then holds the incident history. The reporter only sends: Ze
reads no mitigation command from Flowtriq, and `ddos-local` and `ddos-flowspec`
are the two components that act on an attack.

The reporter declares the detector's four events as bus receptions, as the
FlowSpec responder does, and the daemon delivers them to it over the plugin
protocol, so it reports an attack the same way in the daemon and as its own
process.
<!-- source: internal/plugins/ddos/flowtriq/register.go -- init (Receives), runEngine (OnEvent) -->

## Configuration Reference

### ddos detect (detector)

| Parameter | Default | Range | Description |
|-----------|---------|-------|-------------|
| `enabled` | `false` | bool | Enable the detector |
| `check-interval` | `1` | 1-3600 s | Seconds between detection evaluations |
| `confirm-duration` | `3` | 0-3600 | Consecutive evaluations above threshold before triggering (0 = immediate) |
| `clear-consecutive-checks` | `10` | 1-100 | Consecutive evaluations below threshold before clearing |
| `baseline-window` | `300` | 10-86400 | Rolling baseline window in samples, one sample per evaluation (~seconds at the default `check-interval`) |
| `threshold-multiplier` | `3.00` | 1.00-100.00 | Baseline p99 multiplier for the dynamic PPS threshold |
| `absolute-floor` | `5000` | 1+ PPS | Minimum PPS threshold regardless of baseline |
| `startup-grace` | `90` | 0-3600 s | Seconds after startup where only a packet rate at least 5x the floor or an armed bandwidth trigger escapes grace |
| `bps-trigger-enable` | `true` | bool | Enable the bandwidth (BPS) trigger alongside the PPS threshold |
| `bps-threshold-multiplier` | `3.00` | 1.00-100.00 | Baseline p99 multiplier for the bandwidth trigger |
| `bps-floor` | `50000000` | 1+ bits/s | Minimum bandwidth (bits/s) below which the BPS trigger is inert (default 50 Mbps) |
| `characterize-enable` | `true` | bool | Run Stage-2 flow characterization (family + narrowest vector, `AttackCharacterized`) |
| `top-n-sources` | `10` | 1-100 | Max attacker source addresses ranked into TopSources |
| `characterize-window` | `10` | 1-60 s | Seconds of recent flows to consider (timestamp-less flows always kept) |
| `characterize-timeout` | `2000` | 50-5000 ms | Budget for the on-trigger traffic-usage / flow-recent queries |
| `entropy-threshold` | `2.00` | 0.00-16.00 bits | Source-entropy at/above which an attack is logged as distributed/spoofed |
| `policy` | (default-action `deny`) | container | Allow/deny traffic policy (see [Traffic policy](#traffic-policy)) that exempts or defends prefixes; replaces the old per-responder allowlists |

**How `check-interval` works:** the trafficstat rate feed publishes once a
second, and the detector folds `check-interval` of those samples into one evaluation. The
evaluation reads the PEAK of the interval, on the interface that carried it, so a
one-second flood inside a 10-second interval still reaches the threshold.
`confirm-duration`, `clear-consecutive-checks` and `baseline-window` all count
evaluations, so raising `check-interval` multiplies their wall-clock meaning by
the same factor. `startup-grace` counts feed samples and stays in seconds.
<!-- source: internal/plugins/ddos/detect/detector.go -- tick, intervalPeak -->

**How the threshold works:**
```
threshold = max(baseline_p99 * threshold-multiplier, absolute-floor)
```

The detector keeps one packet-rate baseline and one bandwidth baseline for the
whole router, not one for each interface. Each sample is the highest receive rate
of any interface in that evaluation, so the busiest interface sets the threshold.
A flood on a quieter interface is detected only when it is above that threshold.
<!-- source: internal/plugins/ddos/detect/detector.go -- tickRates, applyTick -->

The baseline is a rolling window of the last `baseline-window` non-attack
samples. The p99 is recalculated every 10 samples. Samples collected during an
active attack or above the current threshold are excluded from the baseline to
prevent poisoning.

That exclusion has one damped exception, and without it the detector latches: a
permanent rise in offered load (a new customer, a migrated service) would hold
the threshold under the new level for good. One sample in every 3600 consecutive
above-threshold samples enters the window, which is one per hour at the default
`check-interval`. A 300-sample window then follows a sustained new level after 4
to 13 hours, and any flood shorter than that leaves the threshold where it was.

**Bandwidth (BPS) trigger:** amplification floods (NTP, memcached, CLDAP) are
low-PPS but very high bandwidth, so a packet-rate threshold alone misses them. A
parallel bandwidth baseline (same rolling window and poisoning guard, in bytes/s)
fires when the observed bandwidth exceeds `max(bps_p99 * bps-threshold-multiplier,
bps-floor)`. It only engages once the bandwidth baseline is warmed, and `bps-floor`
(expressed in bits/s for operator convenience) keeps it inert below that bandwidth
so legitimate high-throughput bursts are not flagged. Set `bps-trigger-enable false`
to disable just the bandwidth path.
<!-- source: internal/plugins/ddos/detect/detector.go -- applyTick: bpsAbove = enable && baselineBps.Ready() && maxBps > baselineBps.Threshold() -->

**Baseline persistence:** the detector saves both baselines in the shared zefs
state store on shutdown/reconfigure and periodically, then restores them on startup.
A full restored bandwidth window arms the BPS trigger at the first evaluation.
A valid partial snapshot can restore with 50 samples (or the window size when
smaller), but BPS stays unarmed until the window is full. Missing, malformed, or
incompatible state starts cold. PPS always has its absolute-floor threshold.
<!-- source: internal/plugins/ddos/detect/persist.go -- saveBaselines, loadBaselines -->
<!-- source: internal/plugins/ddos/detect/baseline.go -- restore, Ready, Threshold -->

**Incident confidence:** on characterization the detector computes a 0-100
confidence from the peak/threshold ratio, family specificity, and source spread.
It is stored on the incident (shown in `show ddos | incidents`), reported to the
Flowtriq dashboard, and can gate the responders (see `confidence-min` below).
<!-- source: internal/core/ddosevent/event.go -- GradeConfidence; set in internal/plugins/ddos/detect/characterize.go -->

Confidence is computed at attack start (ze characterizes once, early), so attack
duration is not a factor.

### ddos local (local responder)

| Parameter | Default | Range | Description |
|-----------|---------|-------|-------------|
| `response-level` | `alert` | alert, enforce | `alert` logs only; `enforce` installs nftables drop rules |
| `max-mitigation-duration` | `3600` | 0-86400 s | Remove the on-host drop after this many seconds. Checked once a second; `0` means no cap. The clock starts when the rule goes in, and a narrowing of the same rule does not restart it |
| `confidence-min` | `0` | 0-100 | Minimum incident confidence to mitigate from a characterized attack (`0` = no gate). Note: the coarse drop on the fast `AttackDetected` carries no confidence, so this only gates the in-place narrowing on the characterized path |
| `forward-mitigation` | `false` | bool | Also drop a remote (transit) victim's traffic on the netfilter FORWARD hook to protect a downstream host. Default guards only local (box-owned) victims on INPUT and leaves remote victims to flowspec (see [Direction](#direction-local-vs-remote)) |

### ddos flowspec (FlowSpec/RTBH responder)

| Parameter | Default | Range | Description |
|-----------|---------|-------|-------------|
| `response-level` | `alert` | alert, enforce | `alert` logs only; `enforce` announces FlowSpec |
| `action` | (required) | rate-limit, discard | Mandatory FlowSpec traffic-action (no default). `rate-limit` needs `rate-limit-bytes` and preserves legitimate traffic up to that rate; `discard` drops the flow |
| `rate-limit-bytes` | (none) | 0..max bytes/s | Required when `action` is `rate-limit`; the RFC 8955 traffic-rate. `0` is valid and equals `discard`. Ignored for `discard` |
| `hold-down` | `300` | 1-86400 | Evaluations with the attack still visible before the wait of `probe-interval` starts. Seconds at the default `check-interval` of 1 |
| `probe-interval` | `60` | 1-3600 | Evaluations with the attack still visible between the end of the hold-down and the leak-probe |
| `probe-window` | `10` | 1-300 | Evaluations in a row under `probe-rate` that withdraw the rule |
| `probe-rate` | `1000000` | 1+ bytes/s | Rate the leak-probe compares with the receive rate of the busiest interface. It is never announced and lets no traffic through. The comparison is in bytes per second, so the default is 8 Mbps |
| `announce-rate-limit` | `10` | 1-600 /min | Maximum FlowSpec announcements in any 60-second window. One over the limit is refused and logged, and the responder stays idle so the next characterization inside the window announces nothing |
| `max-mitigation-duration` | `3600` | 0-604800 s | Force-withdraw the announce after this many seconds. Checked once a second; `0` means no cap |
| `backoff-cap` | `3600` | 1-604800 | Maximum hold-down, in the same evaluations, after a leak-probe at or above `probe-rate` doubles it. It must not be less than `hold-down` |
| `blackhole-fallback` | `false` | bool | Engage an immediate upstream `discard` on a `critical` fast signal without waiting for characterization |
| `confidence-min` | `0` | 0-100 | Minimum incident confidence to announce an upstream rule from a characterized attack (`0` = no gate). The blackhole-fallback fast path is never gated (it carries no confidence) |

### ddos flowtriq (Flowtriq cloud reporter)

| Parameter | Default | Range | Description |
|-----------|---------|-------|-------------|
| `enabled` | `false` | bool | Enable Flowtriq reporting |
| `api-key` | (required when enabled) | 1-512 chars | Flowtriq API bearer token |
| `node-uuid` | (required when enabled) | 1-128 chars | Node UUID from Flowtriq setup |
| `api-base` | (none; required when enabled or when `source-address` is set) | https URL | API base URL (for example `https://flowtriq.com/api/v1`). Ze carries no built-in endpoint default, refuses an `http` URL (loopback included) because each request carries the bearer token, and follows no redirect: a 3xx answer is a failure naming the Location so you configure the final URL |
| `source-address` | (none; required when enabled or when `api-base` is set) | `auto` or local IP | Outbound source address for Flowtriq HTTPS requests. At `ze start`, missing `api-base` or `source-address` leaves Flowtriq quiet while detection and local mitigation run, and `ze doctor` reports `doctor-service-not-started` with both `set ddos flowtriq` commands |

## Operational Notes

### Recommended rollout

1. Start with `ddos detect` enabled and `ddos local` in `alert` mode. Monitor
   logs for false positives. Tune `threshold-multiplier` and `absolute-floor` if
   the detector triggers on legitimate traffic spikes.

2. Once confident in detection accuracy, switch `ddos local` to `enforce` mode.
   Always configure the `ddos detect policy` with `allow` rules for management,
   DNS, and control-plane prefixes so mitigation never blocks them.

3. For upstream mitigation, add `ddos flowspec` in `alert` mode first, then
   `enforce`. Choose `max-mitigation-duration` first, because it is what normally
   ends a rule (see "Clearing under FlowSpec mitigation").

### Traffic policy

The `ddos detect policy` is a single allow/deny policy, indexed by prefix, that
governs how detected attacks are handled. It replaces the old per-responder
`allowlist` leaves (which are removed: a config still using them fails validation
with `unknown field ... allowlist`). The detector is the single enforcement point and
encodes the decision on the emitted event, so every responder honors one policy
without duplicating it.
<!-- source: internal/plugins/ddos/detect/policy.go -- Policy.evaluate; characterize.go sets SuppressMitigation on the event -->

Each `rule` is keyed by a `policy:address-member` value and carries:

| Leaf | Values | Meaning |
|------|--------|---------|
| `action` | `allow`, `deny` (default) | `allow` exempts matching traffic, and `deny` subjects it to DDoS handling |
| `match` | `source`, `destination`, `any` (default) | Match the prefix against the attack source, the victim, or either |
| `scope` | `detection`, `mitigation` (default) | For `allow`: `detection` suppresses the incident entirely; `mitigation` still records it but never blocks |

The rule key accepts canonical IPv4 or IPv6 CIDR prefixes, bare host addresses
(normalized to `/32` or `/128`), and `@<name>` references to static CIDR
`policy address-group` definitions. Explicit prefixes with host bits set are
refused with the network address as the fix. Live `dns`, `url`, `country`, and
`dynamic` groups are refused at commit.

When a rule key names `@<group>`, Ze expands the entry into one rule per
resolved member prefix carrying that entry's `action`, `match`, and `scope`
(applying entry defaults when omitted):

- **Identical settings merge, conflicts fail.** When two keys expand to the
  same canonical prefix with identical `action`, `match`, and `scope`, Ze
  collapses them into one rule. When they disagree, Ze refuses the config and
  names both keys, the colliding prefix, and a concrete delete command.
- **Single-member semantics for `match source`.** Expanding a `@group` key
  keeps the exact semantics of writing each member prefix as a separate rule.
  At characterization, all known attack sources must lie within one expanded
  prefix. Sources split across two disjoint members match neither rule, and
  fast emit still cannot match a source-only rule.
- **Empty placeholders and explicit nobody.** An empty placeholder group such
  as `@standby` is accepted beside at least one real rule key and contributes
  no rule until members are added. An all-empty key set is refused. Bare `none`
  is refused as a list key, while a `@group` holding `cidr [ none ]` or an
  `invert yes` empty complement is accepted and contributes zero rules. Ze
  still validates `action`, `match`, and `scope` on dormant keys.
- **Scoped startup isolation and live reload.** `ddos-detect` reads `policy`
  through `ConfigReads` and registers the `"ddos/detect"` scoped startup block.
  Editing a referenced `policy address-group` alone updates the detector policy
  on reload. At daemon start, a bad group reference or conflicting policy rule
  excludes only `ddos/detect` and reports `doctor-service-not-started` while
  unrelated services keep running. Commit, reload, and `ze config validate`
  refuse the same error strictly.

<!-- source: internal/plugins/ddos/detect/config.go -- parsePolicyWithGroups, mergeExpandedRule, ruleCollisionError, validateDetectTree -->
<!-- source: internal/plugins/ddos/detect/policy.go -- Policy.evaluate, PolicyRule.matches -->
<!-- source: internal/plugins/ddos/detect/register.go -- init -->

`default-action` (default `deny`) applies when no rule matches. Rules are evaluated
**longest-prefix-match**: the most specific rule wins, so a `/24 deny` inside a
`/16 allow` is decided by the `/24` with no ordering needed. Ties resolve to `deny`.
Source rules are evaluated once the attack sources are characterized; that
characterized decision is authoritative and withdraws a fast-path drop if it flips to
exempt.

Example: defend everything, exempt partner blocks through an address group, keep
a standby group ready for future drops, and never flag a trusted scanner source:

```ze
policy {
    address-group partners {
        cidr [ 198.51.100.0/24 ];
    }
    address-group standby { }
}
ddos {
    detect {
        policy {
            default-action deny;
            rule @partners {
                action allow;
                match destination;
                scope mitigation;
            }
            rule @standby {
                action deny;
            }
            rule 203.0.113.7/32 {
                action allow;
                match source;
                scope detection;
            }
        }
    }
}
```

Configure `allow` rules at minimum for: management/SSH prefixes, DNS servers, BGP
session endpoints, and any prefix where dropping traffic would cause a control-plane
outage.

**Migration from `allowlist`:** move each `ddos local` / `ddos flowspec` `allowlist X`
entry to a `ddos detect policy` `rule X { action allow; match destination; scope
mitigation; }`. For entries you want fully invisible (no incident logged), use
`scope detection`.

### Direction (local vs remote)

The detector classifies each attack's victim as **local** (an address the box
terminates: control-plane traffic on the netfilter INPUT hook) or **remote** (a
downstream host it forwards: FORWARD hook), shown in `show ddos | incidents` as
`direction`. Mitigation is routed by direction: the local responder installs an
INPUT-hook drop for local victims, flowspec announces upstream for remote victims,
and the local responder additionally installs a FORWARD-hook drop for remote victims
only when `ddos local forward-mitigation` is enabled. An unresolved victim is treated
as remote (a local INPUT drop cannot protect an address the box does not own).
<!-- source: internal/component/iface/dispatch.go -- AddressIsLocal; detector.go classifyDirection; local/responder.go hookForDirection -->

#### An address in two network instances

The detector asks the [network instance](../network-instances/index.md) that holds the attacked
interface whether the victim is one of its addresses. Ze cannot always tell which instance
that is: the interface can be a port of a bridge or a bond, have a VLAN in another
instance, or be in the default instance while a named one has a tunnel or a PPPoE client.
The detector then asks the default instance first, then the named ones in
the order of their names, and takes the first that has the address. For a named instance,
`show ddos | incidents` gives the name in `network-instance`. The field is absent for the
default instance and for a remote victim. An address that no route reaches is remote.

The responders do not read the instance. So when two instances use the same address:

- **A local drop acts in every instance.** It matches the address, and the protocol and
  ports when they are known, but not the instance. A drop for a victim in `red` also drops
  the matching traffic to the same address in `blue`. The drop with
  `forward-mitigation` does the same to forwarded traffic.
- **A FlowSpec rule names no instance either.** The upstream router drops or limits all
  traffic to that address that the rule matches.
- **The incident can name the wrong instance**, or call a host behind the router local, but
  only when Ze could not tell the instance of the attacked interface. For a local victim
  `ddos flowspec` announces nothing, and `ddos local` drops only traffic to the router itself.

If your instances share addresses, keep `response-level alert` and decide for each incident.
A `ddos detect policy` rule matches addresses alone too, so it acts in every instance.
<!-- source: internal/plugins/ddos/detect/detector.go -- detector.classifyDirection -->
<!-- source: internal/core/networkinstance/ref.go -- Registry.NamedRefs -->
<!-- source: internal/plugins/ddos/observe/store.go -- incident -->
<!-- source: internal/plugins/ddos/local/match.go -- buildDropTerm -->
<!-- source: internal/plugins/ddos/local/responder.go -- hookForDirection, MitigationTable -->
<!-- source: internal/plugins/ddos/flowspec/match.go -- buildMatch -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onDetected, onCharacterized -->

### Local mode clear signal

Local-mode clear works because nftables drops occur *after* the kernel NIC RX
counter increments. The detector's RxPps signal continues to reflect the
arriving flood even while it is dropped. The attack is "over" only when RxPps
actually falls below threshold.

**Caveat:** an XDP drop backend would break this (XDP_DROP precedes the RX
counter). Local mode is nftables-only for v1.

**When the clear never comes.** A detector that is reconfigured or stopped
mid-attack emits no `AttackCleared`, and an attack that never falls below the
threshold produces none either. `max-mitigation-duration` is what bounds the
drop rule in both cases: a worker in the plugin checks the age of the live rule
once a second and removes a rule that has reached the cap, logging
`max-mitigation-duration reached`. `show ddos local` then reports no mitigation.

**When the firewall does not take a change.** If the firewall refuses a narrower rule
for the same victim, the drop already installed stays. If it refuses the rule for
another victim, Ze removes the drop of the earlier attack and tries the new rule again.
If it refuses the first rule of an attack, or the
kernel does not confirm that a rule was installed or removed, Ze tries again every 10
seconds. `show ddos local` answers `active true` only for a drop the kernel confirmed. A change that
is still being tried is under `waiting` (`install` or `removal`) and `waiting-target`,
and `error` says why the last change failed. `show doctor` reports it as
`doctor-ddos-local-drop-not-applied`. The cause can be a table of another feature,
because the firewall applies all tables together.
<!-- source: internal/plugins/ddos/local/drop.go -- installDrop, dropWasRefused, removeMitigation, retryWaiting -->
<!-- source: internal/plugins/ddos/local/show.go -- handleShowDdosLocal -->

**What a commit does to a live drop rule.** The plugin builds a new responder for
the new config, and what happens to the rule depends on what the commit says.

| The commit | The live drop rule |
|------------|--------------------|
| Any `ddos local` leaf, `response-level` still `enforce` | KEPT, with its cap. The new responder is handed the rule, the victim it covers and the instant it went in, so the cap keeps counting from the FIRST install and an `AttackCleared` still removes it. The new config governs from the commit, so a `commit` that shortens `max-mitigation-duration` applies the shorter cap to the rule already installed |
| `response-level alert` | REMOVED at once. `alert` is detect-and-report, and un-blackholing a victim is what an operator commits it for. The log line is `response-level left enforce, removing the drop rule` |
| `forward-mitigation false`, with the live rule on the FORWARD hook | REMOVED at once. The leaf's whole subject is whether this box drops a transit victim's traffic on-host, so turning it off is the commit that says stop. The log line is `forward-mitigation was disabled, removing the drop rule`. A drop on the INPUT hook, for a victim the box owns, is KEPT: this leaf says nothing about it. When an INPUT drop waits to replace the FORWARD one, Ze tries it at once, and the FORWARD drop goes also when the firewall refuses the INPUT one |
| The `ddos local` block deleted | REMOVED at once. The plugin is stopped as soon as the reload lands, so a rule carried past this point would stay in the kernel with no responder and no cap worker left to remove it. The log line is `the ddos local section was removed, removing the drop rule` |
| The parent `ddos` block deleted | REMOVED at once, as for the `ddos local` block. The reload records one removed key, `ddos`, and matches it as an ancestor of `ddos/local`, so the plugin is told that its section is gone. The log line is `the ddos local section was removed, removing the drop rule` |
<!-- source: internal/plugins/ddos/local/responder.go -- enforceMaxDuration, adoptMitigation, withdrawMitigation; internal/plugins/ddos/local/register.go -- startMaxDurationWorker, replaceResponder, stopResponder -->
<!-- source: internal/component/plugin/server/reload.go -- rootHasChanges -->

**A daemon stop makes no promise about the drop.** ddos local does try to
withdraw the rule as it exits. That withdrawal covers a stop that delivers no
config, such as a plugin crash, while the daemon and the firewall engine both
live on.

At a DAEMON stop, Ze stops ddos local before the firewall. One limit of 3 seconds
covers all the plugins, and after it Ze does not wait for the withdrawal. The firewall
engine can then close its backend first. A withdrawal after that close loads the default
backend to remove the rule, and the daemon can end before that is done. A crash and a
power loss leave the rule in the kernel. With `firewall { flush-on-shutdown false; }`
the withdrawal of ddos local is the only thing that removes it before the next start.

**ddos local clears its previous drop at startup.** A ddos drop is an attack
response, and a reboot is one way an operator clears state. The plugin sweeps
`ze_ddos-local` at its initial configure callback, after the firewall dependency
has selected its configured backend and before a responder subscribes to events.
Reload uses the verify/apply callbacks and does not repeat this sweep.
<!-- source: internal/plugins/ddos/local/register.go -- runEngine, clearStaleDropRule -->
<!-- source: internal/component/plugin/server/startup.go -- runPluginPhase -->
<!-- source: internal/component/firewall/engine.go -- runEngine -->

On the kernel backend, the sweep first claims the name to reach a table this backend instance
did not install, then withdraws the empty table. Other owners keep their desired
rules. Cleanup is best-effort: a failure logs
`could not clear a drop rule left by a previous process`, with the failed stage
in `error`. A failed final reconcile can leave only an empty table after the
first reconcile removed the drop. Detection and reporting continue.
<!-- source: internal/plugins/ddos/local/register.go -- clearStaleDropRule, runEngine -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- shouldDeleteTable -->

Protection after a restart depends on fresh detection. The timing below assumes
an uninterrupted one-second rate feed and the default `check-interval` of 1.

| What | Default | What it costs after a restart |
|------|---------|-------------------------------|
| `startup-grace` | 90 seconds | Quiet evaluations return before either baseline admits a sample. A packet rate at least five times `absolute-floor`, including exactly 5x, escapes grace. An enabled BPS trigger also escapes when its baseline is full and traffic exceeds its threshold. Escaping grace still requires the detection threshold and confirmation |
| `confirm-duration` | 3 evaluations | Three consecutive above-threshold evaluations before `AttackDetected`, about 3 seconds at the default cadence |
| `baseline-window` | 300 admitted samples | PPS has no extra window delay: a cold cache gives the absolute-floor threshold. BPS requires a full window. With quiet cold startup, 90 seconds of grace precede 300 admitted evaluations, so BPS first evaluates armed at about 391 seconds, then needs confirmation. A full restored window is armed immediately. A partial restored window still needs its missing samples |

<!-- source: internal/plugins/ddos/detect/detector.go -- applyTick, the startup-grace escape -->
<!-- source: internal/plugins/ddos/detect/persist.go -- saveBaselines, loadBaselines -->
<!-- source: internal/plugins/ddos/detect/baseline.go -- Threshold, Ready, restore -->

The cold BPS estimate is about 390 seconds plus confirmation because readiness
is read before the final sample is admitted. At default settings, an attack
first above threshold on evaluation 391 confirms on evaluation 393. Attack-marked
samples are normally excluded, so a sustained PPS attack can extend BPS warm-up.
Larger `check-interval` values multiply the sample and confirmation periods,
while startup grace remains in feed seconds.
<!-- source: internal/plugins/ddos/detect/detector.go -- tick, applyTick -->
<!-- source: internal/plugins/ddos/detect/baseline.go -- Add, admit -->
<!-- source: internal/plugins/ddos/local/register.go -- clearStaleDropRule -->

**Going back to `enforce`.** A commit of `response-level alert` removes the rule,
and a commit of `enforce` after it does NOT put the rule back for the attack that
is already running. The detector signals an attack once for each generation, so
no new signal arrives until the flood clears and a fresh one starts. Leave the
box in `enforce` while an attack is live.

### FlowSpec mode sensor blindness

Once a FlowSpec rule takes effect upstream, the attack traffic never reaches
Ze's interfaces. The detector goes blind: RxPps drops to baseline immediately.
The detector's `AttackCleared` event is therefore not trustworthy while the
FlowSpec responder is mitigating.

The responder therefore ignores the detector's clear signal and keeps the rule
until `max-mitigation-duration` ends. The leak-probe does not help here: it lets
no traffic through, and it stops counting when the detector no longer sees the
attack. "Clearing under FlowSpec mitigation" above says what to do.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- onCleared, probeTick, enforceMaxDuration -->

**What a commit does to a live FlowSpec announcement.** The plugin builds a new
responder for the new config, and what happens to the announcement depends on
what the commit says. The NLRI lives in the BGP engine's RIB and in every peer's,
neither of which belongs to this plugin, so an announcement the plugin forgets is
one no operator can lift.

| The commit | The live announcement |
|------------|-----------------------|
| Any `ddos flowspec` leaf, `response-level` still `enforce` | KEPT, with its cap and its running leak-probe. The new responder is handed the rule, the victim it covers, the instant it went out and the probe's position in its cycle, so the cap keeps counting from the FIRST announce and the probe does not start its count again. The new config governs from the commit, so a `commit` that shortens `max-mitigation-duration` applies the shorter cap to the rule already announced. `announce-rate-limit` keeps the budget already spent, so committing is not a way to announce past the limit |
| `response-level alert` | WITHDRAWN at once. `alert` is detect-and-report, and lifting an upstream discard is what an operator commits it for. The log line is `response-level left enforce, withdrawing the announcement` |
| The `ddos flowspec` block deleted | WITHDRAWN at once. The plugin is stopped as soon as the reload lands, so an announcement carried past this point would sit in every peer's RIB with no responder and no cap worker left to withdraw it. The log line is `the ddos flowspec section was removed, withdrawing the announcement` |
| `action` or `rate-limit-bytes` changed | The rule already on the wire keeps the action it was announced with. Nothing re-announces, so the new values govern the NEXT announcement |
| The parent `ddos` block deleted | WITHDRAWN at once, as for the `ddos flowspec` block. The reload records one removed key, `ddos`, and matches it as an ancestor of `ddos/flowspec`, so the plugin is told that its section is gone. The log line is `the ddos flowspec section was removed, withdrawing the announcement` |
<!-- source: internal/plugins/ddos/flowspec/register.go -- replaceResponder; internal/plugins/ddos/flowspec/responder.go -- adoptAnnouncement, withdrawForConfig, enforceMaxDuration -->
<!-- source: internal/component/plugin/server/reload.go -- rootHasChanges -->

**What each end of the plugin does to a live FlowSpec announcement.** A commit
is not the only way the plugin ends. Where the plugin can still reach the BGP
engine, it withdraws the rule on its way out. Where it cannot, the rule stays
recorded and the next start retries the withdrawal. The plugin declares the
detector's four events (`attack-detected`, `attack-characterized`,
`attack-ongoing`, `attack-cleared`) as bus receptions, and the daemon delivers
them to it over the plugin protocol, so the responder acts on an attack the
same way in the daemon and as its own process
(`internal ddos-flowspec; process separate;`). A foreign program named
`ddos-flowspec` receives no grant to read the compiled plugin's record.
Once the connection to the engine closes, the responder cannot send a withdrawal
on that connection. The engine keeps the connection open for the removal
callback (`bye`) so the responder can withdraw before it answers.
<!-- source: internal/plugins/ddos/flowspec/register.go -- runEngine (OnEvent), OnAllPluginsReady, OnBye -->
<!-- source: internal/core/ddosevent/delivery.go -- DetectorReceives, Deliver, LocalBus -->
<!-- source: internal/component/plugin/server/dispatch_state.go -- stateInput authorizes the read using RegistrationName -->

| The end | The live announcement |
|---------|-----------------------|
| The plugin removed while the daemon runs (the engine's `bye`) | WITHDRAWN before the plugin answers the `bye`. The engine waits 500 ms for that answer, and the withdrawal has 400 ms of its own. A withdrawal that does not reach the engine in that time, or that the engine refuses, leaves the record. The plugin then logs one WARN line with the code `doctor-ddos-flowspec-orphan-announcement` and, under `fix`, the exact withdrawal to send by hand, because no start follows a removal; with the section gone, `ze doctor` reports the recorded rule. When its record write failed and no stored record names the rule, the line says instead that the plugin could not confirm a record of the rule, with the same `fix` |
| A daemon stop | NOT withdrawn. The engine sends no `bye`. The plugin still tries the withdrawal on its way out, but the daemon's stop refuses the plugin's calls before the plugin's run ends, so the withdrawal cannot leave. When the rule is recorded, the record stays, the next start withdraws the recorded rule, and the plugin logs one INFO line that says `because the plugin's connection to the engine is closed; the rule stays recorded`, with the plugin restart under `fix`. When its record write failed and no stored record names the rule, a start may not withdraw it, and the plugin logs one WARN line that says `and the plugin could not confirm a record of it`, with the exact withdrawal to send by hand under `fix`. The BGP sessions end with the daemon: a peer drops the rule with the session, or keeps it as stale under graceful restart until its restart timer runs out |
| The plugin stops on its own (a panic, a failed run) while the daemon runs | NOT withdrawn, because the plugin's calls are refused once its run ends. The rule stays at the peers. When it is recorded, the plugin logs the same line as at a daemon stop, at WARN with the code `doctor-ddos-flowspec-orphan-announcement`, and what follows in this row applies. When its record write failed and no stored record names the rule, the plugin logs the WARN line that says `and the plugin could not confirm a record of it`, with the exact withdrawal to send by hand under `fix`: a start may not withdraw it. The plugin declares no failure policy, so the daemon does not start it again: `ze show doctor` reports it as stopped (`doctor-plugin-stopped`), and reports the recorded rule with its victim under `doctor-ddos-flowspec-orphan-announcement`. The fix of both, `ze request plugin restart ddos-flowspec`, starts it, and that start withdraws the recorded rule |
| The plugin is killed | NOT withdrawn: a killed process runs nothing on its way out. The rule stays recorded, and the next start withdraws it |
<!-- source: internal/plugins/ddos/flowspec/register.go -- stopResponder, closedTransportMessage, unrecordedExitMessage, removedExitMessage, exitKind, exitWithdrawBudget, runEngine (the deferred exit calls stopResponder with its exitKind; OnBye passes exitRemoved), transportClosed -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- announce and adoptAnnouncement set recorded, endAnnouncement clears it; withdrawalCommand -->
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- eventLoop returns the send error of a callback answer, so Run fails -->
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn.closedErr wraps the reader's terminal error (io.EOF when the engine closed its end) -->
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run: its deferred bridge.CloseCallbacks closes dispatch before the plugin's deferred exit runs -->
<!-- source: internal/component/plugin/server/failure_policy.go -- applyFailurePolicy: no declared policy records the plugin stopped -->
<!-- source: internal/component/plugin/process/stopped.go -- RecordStop raises doctor-plugin-stopped with RestartCommand -->
<!-- source: internal/component/plugin/process/manager.go -- ProcessManager.Stop closes each plugin's connection -->
<!-- source: internal/component/plugin/process/process.go -- Process.Stop: StopDispatch, then CloseCallbacks, then closeConns -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge.DispatchRPC refuses through beginDispatch with ErrBridgeClosed -->
<!-- source: pkg/plugin/sdk/signal.go -- SignalContext under HostOwnsSignals -->

**The live-announcement record.** Each announcement is recorded in the runtime
state key `meta/ddos-flowspec/announcement` before the plugin goes on, and every
withdrawal the BGP engine accepts removes the record. A withdrawal the engine
refuses (for example, when no peer gives the plugin permission to send) leaves
the record. When the record removal after an accepted withdrawal fails, the
plugin logs a WARN line with the code `doctor-ddos-flowspec-orphan-announcement`
and the record stays until the next start, which withdraws the rule again (a
second withdrawal changes nothing at the peers) and removes it. When the record cannot
be written and no stored record names the rule, the plugin logs a WARN line with the code
`doctor-ddos-flowspec-orphan-announcement` and, under `fix`, the withdrawal to
send by hand if the plugin ends before it withdraws the rule, and the
announcement still goes out:
refusing to mitigate because of a failed record would be worse. The plugin
cannot then confirm a record of the live rule (a write that timed out may still
have been stored), so a start may not withdraw it and `ze doctor` may not report
it; if the plugin then ends without withdrawing it, its exit line says so at
WARN and carries the withdrawal by hand under `fix`. A record of the same rule
that an earlier failed withdrawal left still counts: it names the live rule, so
the next start withdraws it, and the failed write is logged at INFO with its
error, because nothing is lost. When the plugin
starts and finds a record, it withdraws that rule, logs `a previous run left a
FlowSpec rule announced, withdrawing it` at WARN with the victim, and removes the
record. It adopts nothing: protection after a restart comes from fresh detection,
as for ddos local. This withdrawal runs when the plugin starts, which can be
before any BGP session is established. It then reaches no peer, and that is
correct, because a session that comes up later never held the rule. When the
withdrawal fails, the rule stays recorded, and the WARN line names the error
and, under `fix`, the plugin restart that tries again.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- announce, withdrawThrough, withdrawRecordedAnnouncement, readRecordedAnnouncement, withdrawRecordedRule, encodeAnnouncementRecord -->

One record holds one rule. So when a rule is still recorded because its
withdrawal failed, a new announcement first withdraws that rule, and only then
announces and records its own. When that withdrawal fails again, nothing new is
announced: the plugin logs `not announcing, because an earlier FlowSpec rule is
still recorded` at WARN, and the next attack event tries both again. A record of
the same rule that is about to be announced is not withdrawn first, because the
announcement replaces it at the peers.
<!-- source: internal/plugins/ddos/flowspec/responder.go -- announce, withdrawEarlierRecord -->

`ze doctor` reports a recorded rule that no running responder holds, under
`doctor-ddos-flowspec-orphan-announcement`. It names the victim and says why the
rule may still be at the peers. A record beside the live announcement of a
running plugin is the normal state of a mitigation and is not reported. Who
answers, and what it prints as the fix, depends on whether the plugin runs.
While `ddos flowspec` is configured, only the daemon can tell, so only
`ze show doctor` (or a `ze doctor` that a running daemon answers) judges the
record then. Doctor decides "configured" from the saved configuration it reads,
never from the configuration the daemon runs. When that saved file does not name
`ddos flowspec`, the record gets the not-configured row below and no other,
whatever the daemon runs:

| `ddos flowspec` | Who answers | Fix | What clears the report |
|-----------------|-------------|-----|------------------------|
| Configured, the plugin runs | The plugin, from its own runtime check | `ze request plugin restart ddos-flowspec` | The restarted plugin withdraws the recorded rule when it starts, and removes the record. When the cause of the failed withdrawal is still there (for example, no peer gives the plugin permission to send), the restart fails the same way, the WARN line names the cause, and the report stays until you fix that cause and restart again |
| Configured, the plugin is not running (its startup failed, or it stopped on its own, and the daemon recorded it stopped) | The daemon, from its plugin state and its store | `ze request plugin restart ddos-flowspec` | The report says that no running plugin holds the rule and why the plugin is not running. Doctor also reports the stopped plugin under `doctor-plugin-stopped`, with the same fix. The restart starts the plugin, and its start withdraws the recorded rule and removes the record. If that withdrawal fails, the running plugin's own check reports the record, as in the row above. While a stopped process of the plugin has not finished its cleanup, ze refuses the restart, and the report says so: run it once the `doctor-plugin-stopped` row no longer reports the cleanup |
| Configured, and the daemon has not started its plugins yet | The daemon, from its store | `ze show doctor` | The report says that the daemon cannot tell yet whether the plugin runs. Ask again once the plugins started |
| Configured, and `ze doctor` runs without the daemon | No check judges the record | The fix of the `doctor-runtime-not-checked` row | The local run does not judge the record: its `doctor-runtime-not-checked` row says that the daemon's checks did not run and why no daemon answered, and its fix is the command for that reason: `ze start` only when no daemon listens, and for every other reason the command that reason needs. Once a daemon answers, `ze show doctor` runs its checks. While ze is stopped, the next start of the plugin withdraws the recorded rule and removes the record |
| Not configured in the configuration doctor read | Doctor, from the store, with or without the daemon. On the daemon route, the daemon's own check says nothing about this record for any plugin state (stopped, not started yet, or no process of that name), so this is the only row | The exact withdrawal, `ze cli -c "send bgp * update text mp ipv4/flow del ..."` | Doctor reads the saved file, so a daemon that runs the plugin from another configuration gets this row too, with the plugin stopped or running. If the plugin runs and holds the rule as a live mitigation, the withdrawal ends that mitigation: check `ze show config running` before you send it. The withdrawal removes the rule from the peers, not the record, so the report stays. The plugin removes the record the next time it starts, when you configure `ddos flowspec` again. To remove it now, first send the withdrawal, then run `ze data rm meta/ddos-flowspec/announcement`, which works while ze runs. Keep that order: a record removed before its rule is withdrawn leaves the rule at the peers with no trace in the store and no report to find it. ze refuses the removal while a `ddos-flowspec` plugin runs, because that plugin manages the record: then run `ze request plugin restart ddos-flowspec`, whose start withdraws the recorded rule and removes the record |
| Configured in the configuration doctor read, and the daemon holds no compiled `ddos-flowspec` instance | The daemon, from its plugin state, its store and the configuration doctor read | `ze show config running` | The report says that doctor cannot tell whether the daemon runs a configuration without the `ddos flowspec` section, so it offers no withdrawal until you check `ze show config running`. With no `ddos flowspec` section, no process runs the plugin: send the withdrawal the report names. The record stays until the plugin next starts, or until you remove it with `ze data rm meta/ddos-flowspec/announcement` after that withdrawal, as in the not-configured row: it works while ze runs, and ze refuses it while a compiled `ddos-flowspec` instance runs |
| The daemon holds no compiled `ddos-flowspec` instance, and doctor loaded no configuration | The daemon, from its plugin state and its store | `ze show config running` | The report says that the configuration did not load (a `doctor-config-missing` or `doctor-config-parse` row says why), so doctor cannot tell whether `ddos flowspec` is configured. The running configuration decides, as in the row above |

An aliased internal endpoint (`bus { endpoint <name> { internal ddos-flowspec; } }`)
keeps the compiled `ddos-flowspec` registration identity, its state-store grant
for `meta/ddos-flowspec/announcement`, and its doctor recognition (an external
program named `ddos-flowspec` receives none of them). The configuration doctor
reads on the daemon route is the saved file, never the running one, which is
why the daemon's report points at `ze show config running`.
<!-- source: internal/plugins/ddos/flowspec/doctor.go -- orphanRuntimeCheckDecl, orphanRecordCheck, checkOrphanRecord, stoppedRecordCheck, judgeStoppedRecord, stoppedRunReport, judgedTree, unrunReport, unavailableStoreFindings, unrunUndecidedDiagnostic, noConfigurationUnrunDiagnostic, unrunCases, runningConfigCommand, pluginRunFromSnapshot, stoppedOrphanReport, unknownRunOrphanReport, ruleFindings, unownedOrphanDiagnostic, unconfiguredOrphanDiagnostic, recordRemoval, recordRemovalCommand -->
<!-- source: internal/component/doctor/local_route.go -- runtimeNotChecked -->
<!-- source: internal/component/plugin/server/dispatch_state.go -- PluginKeyAllowed on the process name -->
<!-- source: internal/component/plugin/server/doctor_snapshot.go -- PluginDoctorSnapshot -->
<!-- source: internal/component/plugin/process/stopped.go -- RestartCommand -->

A record that does not decode is reported as corrupt and is never sent to the
peers, and no start of the plugin withdraws anything from it, so a restart does
not clear it. Its fix is `ze data cat meta/ddos-flowspec/announcement`, which
prints the stored record: it can still show the victim prefix, so you can
withdraw that rule at the peers by hand. Once it is withdrawn, remove the record
with `ze data rm meta/ddos-flowspec/announcement`, which works while ze runs
when no `ddos-flowspec` plugin runs. While one runs, ze refuses the removal, and
the plugin's next announcement replaces the record. That announcement still goes
out, over a corrupt record or one the
plugin cannot read, and its WARN line says that the earlier rule, if it is still
at the peers, can no longer be withdrawn from its record: it carries the stored
bytes of a corrupt record under `record`, and the withdrawal by hand under `fix`.
A doctor run that opened no store, or holds no parsed configuration,
cannot judge the record: it says so, and its fix is the same `ze data cat`
command, which prints the record if one is stored. On the daemon route, a
daemon that publishes no store says so under `doctor-storage-unavailable`,
with the same fix, while it holds the plugin configured or cannot tell yet
whether it does. While it holds no process named `ddos-flowspec`, the daemon's
check says nothing about the store: the plugin writes the record only through
the store the daemon publishes, so no process of that daemon can have written
one, and the doctor run reports a store it could not open on its own
`doctor-storage-unavailable` row.
<!-- source: internal/plugins/ddos/flowspec/doctor.go -- corruptRecordDiagnostic, recordReadCommand, recordRemovalCommand, manualWithdrawalCommand, checkOrphanRecord, storedRecordReading, unavailableStoreFindings -->
<!-- source: internal/component/doctor/doctor.go -- resolveStorageWithDiag -->
<!-- source: internal/plugins/ddos/flowspec/responder.go -- withdrawEarlierRecord, classifyRecord, recordReading -->

### VPP dataplane

Detection works on both the Linux kernel dataplane and the VPP DPDK dataplane.
The VPP iface backend populates `InterfaceInfo.Stats` from VPP's stats segment,
so `rate.go` computes RxPps/RxBps identically for both dataplanes.

Ze has no source of flow records on VPP, so the detector sees that an attack
happens and cannot name its victim. No responder can act on it. Both
`flow-export conntrack` and `traffic usage` read the Linux kernel, which sees
none of the traffic VPP forwards, and Ze refuses `flow-export conntrack enabled
true` with `interface backend vpp`. `ze doctor` reports this under
`doctor-ddos-detect-no-flow-source`, and under
`doctor-ddos-flowspec-no-flow-data` when `ddos flowspec` is configured.

Detection continues on VPP, and Ze still reports each attack and its events. Leave
the detector on if those reports are enough. If you need a response, use another
tool for it. You can then turn the detector off with `set ddos detect enabled
false`, or remove the responder with `delete ddos flowspec`.

The finding also appears when `traffic usage` counts addresses on an interface
that the Linux kernel sees. The check reads the configuration only, and that does
not say which of the listed interfaces the kernel sees.
<!-- source: internal/plugins/ddos/detect/doctor.go -- checkFlowSource -->
<!-- source: internal/plugins/ddos/flowspec/doctor_flow_data.go -- checkFlowData -->
<!-- source: internal/component/config/primary_dataplane.go -- PrimaryDataPlaneIs -->

### Viewing DDoS state

`show ddos` is a namespace; the subcommands are each owned by the plugin that
holds the data, so a subcommand appears only while its plugin is loaded:

- `show ddos | status` (`ddos-observe`): one-line status showing whether observation is
  running, how many attacks are currently active, and how many incidents are held
  in the ring.
- `show ddos | incidents` (`ddos-observe`): the incident ring, newest first. Per
  incident the target vector (prefix / proto / port), attack family, direction, the
  network instance of a local victim when it is a named one, top source
  addresses, peak pps/bps, start/end time, and whether it is still active. The
  ring is bounded by `incident-ring-size` and fed by the detector's
  `AttackDetected` / `AttackCleared` events. The clear names the victim the
  detection named, so it closes that incident as soon as the attack ends; only
  an incident whose clear never comes waits for `stale-incident-timeout`.
  <!-- source: internal/plugins/ddos/detect/detector.go -- emitCleared -->
- `show ddos local` (`ddos-local`): whether an on-host nftables drop is installed and
  the target vector it covers.
- `show ddos flowspec` (`ddos-flowspec`): whether an upstream FlowSpec rule is
  announced and its target vector. `probing` is `true` for every announced rule. It
  does not mean that Ze lets traffic through or that a measurement is in progress.

`show ddos local` and `show ddos flowspec` read an immutable snapshot that the
writer publishes under its own lock, so neither command waits on a netlink operation
to reconcile or on an RPC round trip to the BGP engine. A status command answers
while mitigation is being applied.

<!-- source: internal/plugins/ddos/observe/show.go -- handleShowDdos, showDdosGetBranch -->
<!-- source: internal/plugins/ddos/local/show.go -- handleShowDdosLocal -->
<!-- source: internal/plugins/ddos/flowspec/show.go -- handleShowDdosFlowspec -->

### Flow source and observability

#### A responder without a detector

A responder acts only on the attacks that are reported to it. The detector of the
same router reports them, and the detector of another router does not reach it.
`ze doctor` warns when `ddos detect enabled` is not true and a responder is told
to act:

| Configured | Code | Fix |
|------------|------|-----|
| `ddos local response-level enforce` | `doctor-ddos-local-no-detector` | `set ddos detect enabled true`, and the commands for a source that names the victim when none is enabled |
| `ddos flowspec response-level enforce` | `doctor-ddos-flowspec-no-detector` | `set ddos detect enabled true`, and the commands for the sources its rules are built from when they are not enabled |

When turning the detector on cannot help, the fix removes the responder with
`delete ddos local` or `delete ddos flowspec`. That is the case on VPP, and in a
build with neither `flow-export` nor `traffic usage`. For `ddos flowspec` it is
also the case in a build without `flow-export`, unless `blackhole-fallback` is
true. When a plugin is missing from the build, the message names its build tag.

A responder in `alert`, the default, is not reported. The warning does not apply
if another plugin on this router publishes the attack events.
<!-- source: internal/plugins/ddos/local/doctor.go -- checkDetector, detectorRemedy -->
<!-- source: internal/plugins/ddos/flowspec/doctor_flow_data.go -- detectorOffFinding, detectorOffRemedy -->

#### Flow data for characterization

Characterization needs an on-box flow source: `traffic usage` (`track-ip`) for the
fast target and/or `flow-export` (`conntrack`) for the classifier (proto,
ports, TCP flags, IPv6, top sources). If characterization is enabled with neither
enabled, `ze doctor` reports `doctor-ddos-detect-no-flow-source`. A block that is
present but not enabled feeds nothing and counts as absent. `traffic usage`
counts as a source when at least one interface it lists is not disabled and has
`track-ip` true. An interface that does not set `track-ip` takes the value of
`traffic usage track-ip`. With no source, the detector raises an attack that names
no victim, so ddos local installs no drop and ddos-flowspec announces no rule.

With `characterize-enable false` the detector reads no flow record, so only
`traffic usage` can name the victim. Without it no responder can act: `ddos local`
in `enforce` refuses every drop, and in `alert`, the default, it only logs the
attack. `ze doctor` reports the same code, whether conntrack export is enabled or
not. The fix depends on what `traffic usage interfaces` lists:

- **An interface that is not disabled.** The fix is the `traffic usage` commands
  for it.
- **No such interface.** Ze cannot choose the interface for you, and it refuses
  `traffic usage enabled true` without one. The fix is then `set ddos detect
  characterize-enable true`, with `set flow-export conntrack enabled true` when
  conntrack export is off. To keep characterization off, list the interface to
  watch, commit, and run `ze doctor` again. It then prints the `traffic usage`
  commands that are still needed.

`ze doctor` offers only commands your build has. A build without `flow-export`
gets the `traffic usage` commands, or `ze show interface` while no interface is
listed. A build without `traffic usage` gets the conntrack commands. A build with
neither never gets this finding, because it refuses `ddos detect enabled true`
(see "Target identification needs a flow source").
<!-- source: internal/plugins/ddos/detect/doctor.go -- checkFlowSource, flowSourceRemedy, localConsequence -->
<!-- source: internal/core/ddosevent/flowsource.go -- TrafficUsageNamesVictim, TrafficUsageVictimFix -->

`ddos flowspec` needs more than a target. Only `flow-export conntrack` gives it
the protocol and ports of a rule, so with that source absent, or with
`characterize-enable false`, `ze doctor` reports
`doctor-ddos-flowspec-no-flow-data`, even when `traffic usage` is enabled. The
message says what the responder does in your configuration:

| `ddos flowspec` setting | What happens without flow data |
|---|---|
| `response-level alert` (the default) | No rule is announced, with or without flow data. The responder does not log the rule it would announce either. To announce rules, run `set ddos flowspec response-level enforce` as well. |
| `response-level enforce` | No rule is announced for any attack. |
| `response-level enforce` with `blackhole-fallback true`, and `traffic usage` counting addresses on an interface | Only the fallback rule is announced, and only for a `critical` attack. |
| `response-level enforce` with `blackhole-fallback true`, and no such interface | No rule is announced for any attack. The fallback needs the victim address before characterization, and only `traffic usage` with `track-ip` gives it that early. |

The fix is `set flow-export conntrack enabled true`, and
`set ddos detect characterize-enable true` when characterization is off. In the
last case of the table, the fix also holds the `traffic usage` commands when an
interface is listed under `traffic usage interfaces`. With none listed, the
message asks you to list the one to watch.

With `flow-export conntrack` enabled and `response-level enforce`, the fallback
still needs `traffic usage`. When `blackhole-fallback` is true and `traffic
usage` names no victim, `ze doctor` reports
`doctor-ddos-flowspec-fallback-no-victim`. The rules built from flow data are
announced, and the fallback rule never is. When `uplink` is listed under `traffic
usage interfaces`, these commands fix it:

```ze
set traffic usage enabled true
set traffic usage interfaces interface uplink track-ip true
```

With no interface listed, the fix is `ze show interface`, which shows the names
to choose from. List the interface to watch, commit, and run `ze doctor` again.

`ze doctor` offers only commands your build has:

| The build has no | What `ze doctor` offers |
|---|---|
| `traffic usage` | `set ddos flowspec blackhole-fallback false` when only the fallback has no victim. The message names the build tag `ze_trafficusage`. |
| `flow-export` | The `traffic usage` commands when they can make the fallback rule act. Otherwise `delete ddos flowspec`, and the message names the build tag `ze_flowexport`. Leave the responder on if the fallback rule already works and is enough for you. |
<!-- source: internal/plugins/ddos/flowspec/doctor_flow_data.go -- checkFlowData, fallbackRemedy, remedyWithoutFlowExport -->

Detection itself does not read the flow sources. Its input is the per-interface
receive rate from the trafficstat rate feed. A rate feed that delivers nothing, or reports zero
traffic, fills the baseline with zeros. The baseline then reads as ready, the
threshold sits at `absolute-floor`, and the detector cannot trigger. When this
lasts for one baseline window (`baseline-window` times `check-interval`
seconds, 300 seconds by default), `ze doctor` reports `doctor-ddos-detect-blind`
as a warning, and the log carries one WARN line at the onset and one INFO line
when traffic returns. The warning names which case it saw:

| Case | What to check |
|------|---------------|
| ddos-detect runs as an external endpoint | Remove the `bus { endpoint ddos-detect { external { ... } } }` block. (`process separate;` never gets this far: the commit refuses it for ddos-detect.) The feed is a same-process subscription, so an out-of-process ddos-detect never receives it. Today an external ddos-detect never arms. `ze plugin ddos-detect` refuses to start: it exits 1, and the daemon log says that the plugin works only inside the daemon and which `internal` endpoint to write. `ze doctor` reports that block as `doctor-plugin-external-unsupported` |
| No sample from the feed for a whole window | `ze show interface rate` |
| The feed reports no interface | `ze show interface` |
| Zero received packets and bytes on every interface | `ze show interface rate`. An idle lab or standby router shows this legitimately |

The warning clears on the first sample with traffic. `ddos detect enabled false`
silences it, because a disabled detector subscribes to no feed.
<!-- source: internal/plugins/ddos/detect/blind.go -- observeFeed, rateFeedFinding, blindMessage -->
<!-- source: internal/component/plugin/cli/main.go -- inProcessOnlyError -->
<!-- source: internal/plugins/ddos/detect/doctor.go -- checkRateFeed -->

Prometheus metrics:
- `ze_ddos_detect_characterize_total{family}` -- characterization outcomes per family.
- `ze_ddos_detect_characterize_fallback_total` -- characterizations with no usable flow data.
- `ze_flowexport_recent_ring_drops` -- recent-flow ring entries overwritten before being read.
<!-- source: internal/plugins/ddos/detect/metrics.go -- ze_ddos_detect_characterize_* -->


## Feature overview

- [DDoS and Anomaly Detection](https://ze-software.net/release/master/features/#feature-anomaly-detection) — Identify unusual traffic and decide how to respond to an incident.


## Main guide

- [DDoS and Anomaly Detection guide](https://ze-software.net/release/master/guides/anomaly/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
