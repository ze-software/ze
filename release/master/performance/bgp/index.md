# Performance Comparison

**Last reviewed 21 December 2026.** The latest measurements here are from
22 November 2026. Each result describes a configuration on one host. The
routers performed different work. These measurements cannot establish
relative implementation speed, language overhead or capacity at scale.

## Methodology

Ze-perf establishes two BGP sessions with a device under test (DUT): a sender
and a receiver. The sender injects routes and records when each was sent. The
receiver parses incoming UPDATEs and records when each prefix arrived.
Propagation latency = time received minus time sent, matched by prefix.

Each benchmark runs multiple iterations. Results show the **median** across
iterations with standard deviation. Outlier iterations (beyond 2 stddev from
median convergence time) are automatically discarded.

Comparisons require every raw input row to have zero routes lost and a recorded
convergence measurement before selecting the latest sample or writing output.
Missing or null convergence is not zero; an explicitly measured zero is valid.
An older lossy sample cannot be hidden by a newer clean one. This publication
rule does not retrospectively establish the provenance of historical figures.

## Environment

| Field | Value |
|-------|-------|
| Platform | darwin/arm64 |
| Virtualization | Docker (Colima VM, 8 GB RAM / 4 vCPU) |
| Date | 2026-11-22 |
| Commit | `6803c60c8a` |
| Pass | `live-forwarding` |
| Routes | 100,000 |
| Seed | 42 |
| Iterations | 3 measured, 1 warmup |

## DUT Setup

The November run used Docker on a development laptop. Two peers sent and
received IPv4 routes through each router in turn. The sender used AS 65001,
the receiver AS 65002 and the router AS 65000.

The links show the configurations and build inputs at commit `6803c60c8a`.
The results do not record the identity of every running binary. These
versions describe the build recipes available then.

| Router and configuration | Build input | Work on the measured path |
| --- | --- | --- |
| [Ze](https://github.com/ze-software/ze/blob/6803c60c8a/test/perf/configs/ze.conf) | [6803c60c8a](https://github.com/ze-software/ze/blob/6803c60c8a/test/interop/Dockerfile.ze) | Route-server fast path with `bgp-rs`, bypassing the system RIB and FIB |
| [BIRD](https://github.com/ze-software/ze/blob/6803c60c8a/test/perf/configs/bird.conf) | [3.4.0](https://github.com/ze-software/ze/blob/6803c60c8a/test/interop/Dockerfile.bird) | Ordinary eBGP with import and export allowed |
| [FRR](https://github.com/ze-software/ze/blob/6803c60c8a/test/perf/configs/frr.conf) | [10.7.1](https://github.com/ze-software/ze/blob/6803c60c8a/internal/le/interoplab/discover.go#L25) | Ordinary eBGP with permit route maps |
| [GoBGP](https://github.com/ze-software/ze/blob/6803c60c8a/test/perf/configs/gobgp.toml) | [4.11.0 with Ze's export reload patch](https://github.com/ze-software/ze/blob/6803c60c8a/test/interop/Dockerfile.gobgp) | Passive peers with default policy |
| [RustyBGP](https://github.com/ze-software/ze/blob/6803c60c8a/test/perf/configs/rustybgp.toml) | [0.2.0](https://github.com/ze-software/ze/blob/6803c60c8a/test/interop/Dockerfile.rustybgp) | Passive peers with default policy |
| [OpenBGPD](https://github.com/ze-software/ze/blob/6803c60c8a/test/perf/configs/openbgpd.conf) | [9.3](https://github.com/ze-software/ze/blob/6803c60c8a/test/interop/Dockerfile.openbgpd) | Passive peers with inbound and outbound announcements allowed |

The same sender and receiver do not imply equivalent path selection or
forwarding work. The run did not identify the bottleneck. The historical
tables below predate these configurations and have less complete provenance.

### Route-path variant (`fib dummy`)

The stock Ze DUT runs the route-server path (`bgp-rs` and `bgp-adj-rib-in`).
Its routes do not pass through the protocol RIB, the system RIB, or a FIB writer.
To exercise the full control-plane route path without kernel FIB programming, select the route-path overlay:

```bash
PERF_CONFIGS_DIR=test/perf/configs-route-path ./le perf run dut ze
```

The overlay runs `bgp-rib`, `rib` (pulled in by `fib { dummy { } }`), a covering static route for the sender's next hop, and `fib-dummy`.
Neither peer sets `rs-client true`, so `bgp-rib` owns best-path selection and dissemination.
Around each pass (`live-forwarding` and `rib-propagation`), the perf runner reads `show fib dummy | counters | json` before and after the pass.
It fails the pass as incomplete unless `routes-held` returns to its pre-pass value and both `installs` and `removals` rise by `routes * (1 + repeat)`.

Each result JSON records its configuration directory in `config-dir`.
Both `./le perf record history` and `./le perf record evidence` refuse any overlay result.
Committed route-server history in `test/perf/history/` never receives a route-path figure.
Record throughput figures only from a known host (the owner's Mac).
Running the variant elsewhere verifies that the route path reaches the writer.

## Results

### ipv4/unicast (2026-11-22, 8 GB VM, commit `6803c60c8a`, `live-forwarding`)

All six configurations delivered 100,000 of 100,000 routes in each of
three retained live iterations. Median convergence was 103 ms for Ze's
route server and 101 ms for BIRD's ordinary eBGP configuration. Each had a
standard deviation of 3 ms. The 2 ms difference is inconclusive.

**Separate failed pass.** Ze delivered 0 of 100,000 routes in
`rib-propagation`. The table covers only `live-forwarding`. The VM ran
out of memory building rustbgpd. The freeRtr checkout was unavailable.
Neither build failure measures routing performance.

| DUT | Convergence | +/- | Throughput (r/s) | +/- | p99 | +/- | Withdrawal | +/- |
|-----|-------------|-----|------------------|-----|-----|-----|------------|-----|
| bird | 101ms | 3ms | 990,099 | 29,408 | 67ms | 2ms | 545ms | 1ms |
| ze | 103ms | 3ms | 970,873 | 28,277 | 63ms | 2ms | 592ms | 1ms |
| rustybgp | 129ms | 5ms | 775,193 | 30,046 | 106ms | 3ms | 571ms | 0ms |
| gobgp | 635ms | 8ms | 157,480 | 1,984 | 599ms | 9ms | 1,146ms | 31ms |
| openbgpd | 645ms | 46ms | 155,038 | 11,056 | 616ms | 46ms | 1,037ms | 21ms |
| frr | 847ms | 12ms | 118,063 | 1,672 | 826ms | 12ms | 663ms | 2ms |

### ipv4/unicast (2026-06-05, 4 GB VM)

Fixed RPKI validation gate (was adding 30s pending delay without cache servers)
and throughput stddev (now derived from convergence via error propagation).

The freeRtr rows on this page used a configuration that left `scantime` at its
default of one second. freeRtr waits that long between route calculations when
more updates arrive during one. The convergence figure can include such waits,
so it does not measure how fast freeRtr processes routes.

| DUT | Convergence | +/- | Throughput (r/s) | +/- | p99 | +/- | Withdrawal | +/- |
|-----|-------------|-----|------------------|-----|-----|-----|------------|-----|
| ze | 62ms | 10ms | 1,612,903 | 260,145 | 43ms | 13ms | 596ms | 15ms |
| bird | 65ms | 0ms | 1,538,461 | 0 | 28ms | 3ms | 518ms | 0ms |
| rustybgp | 327ms | 17ms | 305,810 | 15,898 | 266ms | 2ms | 683ms | 18ms |
| frr | 595ms | 11ms | 168,067 | 3,107 | 568ms | 11ms | 637ms | 12ms |
| gobgp | 1,198ms | 20ms | 83,472 | 1,393 | 1,145ms | 22ms | 1,319ms | 7ms |
| freertr | 2,218ms | 56ms | 45,085 | 1,138 | 2,209ms | 57ms | 1,145ms | 4,609ms |

### ipv4/unicast (2026-06-05, 4 GB VM, pre-fixes)

Throughput stddev inflated by reciprocal transform (raw per-iteration stddev).
Ze penalized by RPKI validation gate enabling without cache servers (30s fail-open).

| DUT | Convergence | +/- | Throughput (r/s) | +/- | p99 | +/- | Withdrawal | +/- |
|-----|-------------|-----|------------------|-----|-----|-----|------------|-----|
| bird | 29ms | 0ms | 3,448,275 | 97,221 | 35ms | 0ms | 513ms | 0ms |
| ze | 53ms | 18ms | 1,886,792 | 939,982 | 57ms | 16ms | 571ms | 22ms |
| frr | 548ms | 7ms | 182,481 | 2,414 | 549ms | 6ms | 633ms | 5ms |

### ipv4/unicast (2026-05-24, post-optimization)

After pool dedup, buffer-first encoding, and forwarding fast-path work. Only
the Ze and BIRD rows were measured on 24 May. The other six rows are the
22 April measurements, repeated for reference, so this table does not compare
routers measured in one run. The raw result files behind the tables on this
page are not published.

| DUT | Convergence | +/- | Throughput (r/s) | +/- | p99 | +/- |
|-----|-------------|-----|------------------|-----|-----|-----|
| bird | 44ms | 1ms | 2,272,727 | 62,858 | 28ms | 5ms |
| ze | 71ms | 2ms | 1,408,450 | 44,964 | 54ms | 4ms |
| rustbgpd | 179ms | 5ms | 558,659 | 15,247 | 151ms | 12ms |
| rustybgp | 252ms | 14ms | 396,825 | 20,283 | 233ms | 13ms |
| openbgpd | 472ms | 0ms | 211,864 | 0 | 461ms | 0ms |
| frr | 537ms | 10ms | 186,219 | 3,764 | 532ms | 10ms |
| gobgp | 1,147ms | 13ms | 87,183 | 1,031 | 1,118ms | 14ms |
| freertr | 2,294ms | 146ms | 43,591 | 7,872 | 1,992ms | 619ms |

### ipv4/unicast (2026-04-22, initial)

First benchmark run, before any optimization work.

| DUT | Convergence | +/- | Throughput (r/s) | +/- | p99 | +/- |
|-----|-------------|-----|------------------|-----|-----|-----|
| bird | 50ms | 0ms | 2,000,000 | 32,675 | 26ms | 0ms |
| ze | 91ms | 27ms | 1,098,901 | 461,693 | 81ms | 27ms |
| rustbgpd | 179ms | 5ms | 558,659 | 15,247 | 151ms | 12ms |
| rustybgp | 252ms | 14ms | 396,825 | 20,283 | 233ms | 13ms |
| frr | 537ms | 10ms | 186,219 | 3,764 | 532ms | 10ms |
| gobgp | 1,147ms | 13ms | 87,183 | 1,031 | 1,118ms | 14ms |
| freertr | 2,294ms | 146ms | 43,591 | 7,872 | 1,992ms | 619ms |

## Reading the Results

**Convergence** is the time from the first UPDATE sent to the last UPDATE
received. Lower is better. This is the primary metric: the time until all routes
are propagated.

**Throughput** is routes received per second, averaged over the convergence
window. Higher is better. Zero means all routes arrived in a single burst
(sub-second convergence with coalesced TCP delivery).

**p50/p99** are per-route latency percentiles. p50 is the median route's
latency; p99 is the slowest 1%. The gap between p50 and p99 shows how
consistent the DUT's forwarding is.

**+/-** columns show standard deviation across iterations. Small stddev means
consistent performance; large stddev means the measurement is noisy.

**Withdrawal** is the time from sending route withdrawals to the receiver
going idle. Lower is better. Measures how fast the DUT propagates route
removals.

**Lost** must be zero for a comparison. Any lost routes mean the DUT failed to
forward some prefixes, so its convergence cannot be ranked. Raw result JSON and
NDJSON retain the loss for diagnosis; comparison and trend renderers refuse it.

## Reproducing

To collect a new sample and compare its result files, use the same pass,
route count and address family for each router. Record the image digests
and configuration alongside the results.

```bash
./le perf run dut "ze bird"
./le perf compare test/perf/results/*.json
```

Requires Docker (Colima on macOS). See [Benchmarking Guide](../../guides/benchmarking/index.md)
for details on environment variables (`DUT_ROUTES`, `DUT_REPEAT`, `PPROF`, etc.).
