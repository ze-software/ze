# Behavioural Anomaly Detection

> **Pre-Alpha.** This page describes behaviour that may change.

Ze's behavioural anomaly detector reports on source addresses, destination addresses and destination ports. It compares each entity with its own history and correlates signals into one incident. For addresses, it also compares behaviour with other addresses in the same prefix cohort. Each port is identified by protocol and port number and has its own baseline. The volumetric DDoS subsystem monitors interface floods.
<!-- source: internal/plugins/anomaly/detect/detector.go -- scoreSources, scoreDests, scorePorts -->

For the volumetric subsystem, see [DDoS detection and mitigation](../ddos-mitigation/index.md).

## Turn on detection and its flow source

The detector needs `flow-export conntrack`. It reads flow records, and conntrack export is the only source of them in Ze. No collector is needed.

```ze
flow-export {
    conntrack {
        enabled true;
    }
}
anomaly {
    detect {
        enabled true;
    }
}
```

`traffic usage` is no substitute. It counts bytes per address, and the detector needs the source, destination and port of each flow.

Without conntrack export the detector runs and reports no incident. `ze doctor` then warns with `doctor-anomaly-detect-no-feature-source`. This command fixes it:

```ze
set flow-export conntrack enabled true
```

See [Flow export](../flow-export/index.md) for the conntrack settings.

There are two cases where that command does not work:

- **VPP.** Ze has no source of flow records on VPP. Conntrack reads the Linux kernel, which sees none of the traffic VPP forwards, so Ze refuses the command with `interface backend vpp`. VPP works, but it is not supported in the first release.
- **A build without flow export.** A ze built without the tag `ze_flowexport` has no conntrack export.

In both cases `ze doctor` names the reason, and the fix is to turn the detector off with `set anomaly detect enabled false`.
<!-- source: internal/component/trafficfeature/feature.go -- ingest keeps flow records only -->
<!-- source: internal/plugins/flowexport/exporter.go -- exportFlows publishes them -->
<!-- source: internal/plugins/anomaly/detect/doctor.go -- checkFeatureSource -->

## Traffic-feature facts layer

The anomaly detector reads from a neutral facts layer. The DDoS detector does not use it: it reads interface rates and flow records. `trafficfeature` is an independent consumer of the observation feed that derives domain-neutral per-source feature signals. These are measurable facts rather than verdicts. Detection plugins apply judgement on top, and this layer never decides that traffic is an attack.

| Feature | Meaning |
|---------|---------|
| fan-out | Count of distinct destinations a source talked to in the window, used as a scanning or spread signal |
| out-in-ratio | Outbound bytes divided by inbound bytes for the source, used as an exfiltration signal; a pure sender with no inbound bytes is surfaced as `inf` |
| port-entropy | Shannon entropy, in bits, of the source's destination-port byte distribution; near 0 for a single port, higher for a scan |
| new-peer | The source was first observed within the recent new-peer window |
| rare-port | The source's dominant destination port is outside the well-known allowlist |
| beaconing | Interval-regularity score in [0,1] over the source's flow arrival times; higher is more clock-like and can indicate a C2 beacon |

The service is lazy and consumer-refcounted, so it costs nothing until a consumer attaches. It aggregates on a one-second tick and bounds memory with per-source cardinality and idle-eviction caps. Operators can read it directly:

```text
show traffic feature
show traffic feature | limit name 203.0.113.7   // one source
```

The output lists the top source IPs by activity with their feature vector and a `degraded` flag when no data has arrived yet.

## How detection scores a source

Each tick, the detector folds one traffic-feature snapshot into per-source, per-feature baselines and scores every source in two ways:

- **Self-deviation.** A z-score of the current value above the source's own running mean, in units of standard deviation, from an EWMA baseline. Below-baseline values score zero because only excess is anomalous. Each feature has a standard-deviation floor so a near-constant feature does not produce a divide-by-tiny-variance spike.
- **Cohort rarity.** How far the value sits above the source's cohort, other sources in the same source-prefix bucket. It is computed leave-one-out so an outlier is never compared against a baseline it dominates. Rarity is scored only once the cohort has at least `min-cohort-size` other members.

A continuous feature fires at the larger of its self-deviation and cohort-rarity score when that reaches `deviation-threshold`. The binary features, new-peer and rare-port, each contribute exactly one unit of evidence, enough to satisfy the correlation gate without dominating a continuous signal.

### Correlation into one incident

A source is anomalous for a tick only when at least `min-features-to-correlate` features fire together. The fired z-scores are fused into one incident score: the strongest at full weight plus a discounted sum of the rest through `corroboration-weight`. The score is capped so a benign multi-feature move cannot saturate into a critical incident. The incident carries a graded severity derived from the score.

### Confirm and clear lifecycle

An incident is confirmed only after `confirm-duration` consecutive anomalous ticks and cleared only after `clear-consecutive` consecutive normal ticks. This drives an `AnomalyDetected`, `AnomalyOngoing`, and `AnomalyCleared` event stream plus a bounded recent-incident ring.

## Poisoning and false-positive guards

**Freeze-learn.** The per-source baseline is updated with the current tick only when the source is not anomalous, or while it is still warming up. A sustained attack cannot drift the source's baseline upward until it looks normal again.

**No first-sight false positive.** A newly seen source has no baseline to deviate from. Self-deviation is suppressed until the baseline has accumulated a short warmup of samples. Early values seed the baseline before the detector can flag the source.

## Viewing anomaly incidents

```text
show anomaly detect
```

The command reports whether the detector is enabled and lists the recent-incident ring. Each incident includes the entity, cohort, fused score and severity, timestamp, and fired features with their z-scores.

The detector records confirmations, so the ring says when each incident started and never says when it ended.

## Incident lifecycle store

The `anomaly-observe` plugin keeps the other half: it opens a record when an incident is confirmed and closes it with an end time when the incident clears, so a finished incident has a readable duration.

```ze
anomaly {
    observe {
        incident-ring-size 1000;        # incidents retained in memory
        stale-incident-timeout 3600;    # seconds before an open incident is closed anyway
    }
}
```

The store is always on when the plugin is loaded, and an empty `observe {}` block takes both defaults. Three properties matter to an operator:

- **A finished incident stays visible.** Finalized records remain in the ring with their end time until the ring evicts them, which is what makes a duration readable at all.
- **The ring is bounded.** At most `incident-ring-size` records are held. When it is full the oldest finalized record is dropped first, so the incident still in progress is never the one lost.
- **An incident that never clears is still closed.** A source that goes silent is evicted by the detector without a clear event. Any record left open longer than `stale-incident-timeout` is finalized by a one-second sweep, so the active count cannot climb forever.

Read the lifecycle with:

```text
show anomaly observe
```

The output reports whether the plugin is running, how many incidents are still active, and the ring newest-first. Each record carries the entity, cohort, fired features, score, severity, start time, active flag, and, once the incident is over, its end time.

## Shadow-first responder

The `anomaly-shape` responder can act on confirmed source incidents. Destination and port incidents remain available for investigation. It defaults to shadow mode, where it logs the action it would take and installs nothing. Set it explicitly to `armed` before it can alter traffic.
<!-- source: internal/plugins/anomaly/shape/responder.go -- actsOn, onDetected -->

The responder acts only on the incidents that are reported to it, and the detector of the same router reports them. When the responder is armed and `anomaly detect enabled` is not true, `ze doctor` warns with `doctor-anomaly-shape-no-detector`. The fix turns the detector on, with `flow-export conntrack` when that is not enabled. On VPP, or in a build without flow export, nothing can feed the detector, so the fix is `set anomaly shape mode shadow`.
<!-- source: internal/plugins/anomaly/shape/doctor.go -- checkDetector, detectorRemedy -->

```ze
policy {
    address-group protected {
        cidr [ 192.0.2.0/24 2001:db8:5::/48 ];
    }
    address-group standby { }
}
anomaly {
    shape {
        mode shadow;        # default; armed installs live per-source rules
        action limit;       # rate-limit (default) or drop
        limit-rate 1000;
        limit-unit second;
        auto-revert-ttl 300;
        blast-radius-cap 16;
        allowlist [ @protected @standby 198.51.100.7 ];
    }
}
```

When armed, it installs a per-source firewall rule, a rate limit by default or a drop, for the anomalous source. Its safety properties are:

- **Per-entity arming.** Each source is armed independently as a whole owner set. Re-arming an already armed source refreshes its timer without reinstalling or double-counting.
- **Timed auto-revert.** Every armed rule carries an `auto-revert-ttl`. The rule is withdrawn when the TTL elapses regardless of any clear event, and an ongoing incident extends the deadline. A cleared incident withdraws the rule early.
- **Blast-radius cap.** At most `blast-radius-cap` sources are armed at once. Beyond the cap, arming is refused and logged.
- **Kill switch.** Engaging the kill switch reverts every armed rule and forces the responder back to shadow.
- **Allowlist.** Sources overlapping any allowlist prefix are never armed. `allowlist` uses `policy:address-member`, so it accepts canonical IPv4 and IPv6 CIDR prefixes, bare host addresses (normalized to `/32` or `/128`), `@<name>` references to static CIDR `policy address-group` definitions, and lone `none` (protecting nobody). An empty placeholder group such as `@standby` is accepted beside real members and contributes nothing until filled, while an all-empty allowlist is refused. Malformed non-prefix entries are refused at validation and commit rather than silently dropped, and prefixes with host bits set are refused with the network address fix. Live `dns`, `url`, `country`, and `dynamic` groups are refused at commit.

`anomaly-shape` reads `policy` through `ConfigReads` and registers the `"anomaly/shape"` scoped startup block. Editing a referenced `policy address-group` alone updates the active allowlist on reload. At daemon start, a bad group reference or malformed allowlist entry leaves only `anomaly/shape` off with `doctor-service-not-started` instead of running the responder with a narrowed allowlist, while unrelated services start. Commit, reload, and `ze config validate` refuse the same configuration strictly.
<!-- source: internal/plugins/anomaly/shape/config.go -- ParseConfigWithGroups, parseShapeSections, resolveAllowlist, validateShapeTree -->
<!-- source: internal/plugins/anomaly/shape/register.go -- init -->

Inspect the responder state with:

```text
show anomaly shape
```

The output reports the mode, configured action, kill-switch state, armed count, and armed sources. A source is under `armed` only when the kernel confirmed its rule.

### When the firewall does not take a change

If the firewall refuses the rule of one source, nothing limits or drops that source, and the rules of the other sources stay. Ze tries the refused rule again every 10 seconds. It stops when the incident clears, when no signal about the source came for `auto-revert-ttl`, or when you engage the kill switch or change the `anomaly shape` configuration. A refused source takes no place under `blast-radius-cap`, and its retry waits while the cap is full. If the kernel does not confirm that a rule was installed or removed, Ze also tries again every 10 seconds. The kill switch forces shadow mode at once, even when a removal must be tried again.

`show anomaly shape` then has more keys. Each is absent when there is nothing to report:

| Key | Meaning |
|-----|---------|
| `unconfirmed` | Sources whose rule is not confirmed active |
| `withdrawing` | Sources whose rule is not wanted any more, and can still be in the kernel |
| `refused` | Sources whose rule the firewall refused, and that Ze tries again |
| `error` | Why the last change failed |

`ze show doctor` reports it as `doctor-anomaly-shape-rules-not-applied`. The cause can be a table of another feature, because the firewall applies all tables together.
<!-- source: internal/plugins/anomaly/shape/rules.go -- settle, refuse, retryFire, retryRefused -->
<!-- source: internal/plugins/anomaly/shape/show.go -- handleShowAnomalyShape -->
<!-- source: internal/plugins/anomaly/shape/doctor_rules.go -- answerRulesCheck -->

## Configuration reference

### anomaly detect

| Parameter | Default | Range | Description |
|-----------|---------|-------|-------------|
| `enabled` | `false` | bool | Enable the detector |
| `deviation-threshold` | `3.0` | 1.0-100.0 | Sigma at or above which a feature fires |
| `min-features-to-correlate` | `2` | 1-6 | Features that must fire together to form an incident |
| `min-cohort-size` | `4` | 2-1024 | Minimum other cohort members before rarity is scored |
| `corroboration-weight` | `0.5` | 0.0-1.0 | Discount applied to corroborating features in the fused score |
| `confirm-duration` | `3` | 1-3600 | Consecutive anomalous ticks required to confirm an incident |
| `clear-consecutive` | `10` | 1-100 | Consecutive normal ticks required to clear an incident |
| `baseline-window` | `300` | 10-86400 | Baseline horizon in ticks, used to derive the EWMA alpha |
| `cohort-prefix-len-v4` | `24` | 8-32 | Source-prefix bucket length for IPv4 cohorts |
| `cohort-prefix-len-v6` | `48` | 16-64 | Source-prefix bucket length for IPv6 cohorts |

### anomaly observe

| Parameter | Default | Range | Description |
|-----------|---------|-------|-------------|
| `incident-ring-size` | `1000` | 1-100000 | Incidents retained in memory; the oldest finalized one is evicted first |
| `stale-incident-timeout` | `3600` | 1-86400 s | An incident open longer than this is finalized without a clear event |

### anomaly shape

| Parameter | Default | Range | Description |
|-----------|---------|-------|-------------|
| `mode` | `shadow` | shadow, armed | `shadow` logs the would-be action; `armed` installs live rules |
| `action` | `limit` | limit, drop | `limit` rate-limits the armed source; `drop` drops it |
| `limit-rate` | `1000` | 1+ | Rate for the limit action |
| `limit-unit` | `second` | second, minute, hour, day | Rate unit |
| `limit-burst` | `0` | uint | Burst allowance |
| `auto-revert-ttl` | `300` | 5-3600 s | Safety ceiling; a rule is reverted this long after the last signal |
| `blast-radius-cap` | `16` | 1-1024 | Maximum number of concurrent live actions |
| `kill-switch` | `false` | bool | Revert all armed rules and force shadow mode |
| `allowlist` | none | list of `policy:address-member` | Protected sources that are never armed (canonical prefixes, bare hosts, static `@group`, or lone `none`). Malformed entries and host bits are refused |

## See also

- [DDoS detection and mitigation](../ddos-mitigation/index.md) covers the volumetric subsystem, which has its own inputs.
- [Firewall](../firewall/index.md) covers the nftables backend used by the responder.
- [Monitoring](../monitoring/index.md) covers Ze health, metrics, and operational visibility.

<!-- source: internal/component/trafficfeature/feature.go -- per-source facts and bounded snapshots -->
<!-- source: internal/plugins/anomaly/detect/detector.go -- scoring, confirmation, and freeze-learn lifecycle -->
<!-- source: internal/plugins/anomaly/observe/store.go -- incident lifecycle ring, eviction, and stale sweep -->
<!-- source: internal/plugins/anomaly/shape/responder.go -- shadow-first response and safety controls -->


## Related tasks

- [Mitigate an attack](https://ze-software.net/release/master/guides/ddos-mitigation/) — Choose a response to a traffic spike.
- [Inspect signals](https://ze-software.net/release/master/guides/command-reference/#show-traffic-feature) — Read observations used by anomaly detection.
- [Apply FlowSpec](https://ze-software.net/release/master/guides/flowspec-protected-router/) — Translate a received rule into a firewall action.
- [Reflect FlowSpec rules](https://ze-software.net/release/master/guides/flowspec-route-reflector/) — Distribute rules to iBGP routers.


## Feature overview

- [DDoS and Anomaly Detection](https://ze-software.net/release/master/features/#feature-anomaly-detection) — Identify unusual traffic and decide how to respond to an incident.


## Implementation evidence

- [Volumetric DDoS Detection and Mitigation](https://ze-software.net/release/master/reference/feature-status/#feature-volumetric-ddos-detection-and-mitigation) — Check support, known limits and tests.
- [Behavioral Anomaly Detection](https://ze-software.net/release/master/reference/feature-status/#feature-behavioral-anomaly-detection) — Check support, known limits and tests.
- [Autonomous Anomaly Response](https://ze-software.net/release/master/reference/feature-status/#feature-autonomous-anomaly-response) — Check support, known limits and tests.
- [Traffic Feature Signals](https://ze-software.net/release/master/reference/feature-status/#feature-traffic-feature-signals) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
