# Test sleeps, one quadratic loop and the pool shards

Thomas reviewed the Blood language repository's advice on 2026-12-30 and ordered:
"do improve what you have found and do that sleep analysis". The detectors, the
review-round rule and the parked profile-guided build spec have landed. This page
holds the rest. No spec owns it: each item is a small direct fix.

## RESUME HERE

Work in the main checkout. Commit each item on its own with
`./le commit create`. Do not push. Remove this page when items 1 to 4 have
landed.

### 1. Tests that sleep, then expect that something happened

These go red on a loaded machine. Wait for the condition instead, and keep every
assertion as strong as it is. Then run `./le test health update`, which lowers
the `unexplained-sleep` floor.

| Test | It sleeps | It expects | Wait that fits |
|------|-----------|------------|----------------|
| `internal/component/bgp/plugins/cmd/announce/registry_test.go` `TestRegistryDurationAutoWithdraw` | 100 ms | a 50 ms announcement expired | poll the registry |
| `internal/component/config/system/update_test.go` `TestUpdateCheckStartStop` | 50 ms | a first check ran over HTTP | poll `Status` |
| `internal/component/iface/pppoe_client_test.go` `TestPPPoEClientLifecycle` | 50 ms | the state is `up` | poll `status` |
| `internal/component/iface/rate_test.go` `TestRateTracker_StartStop` | 50 ms | `Stop` returned | a channel closed after `Stop` |
| `internal/component/resolve/dns/resolver_test.go` `testDNSServer` | 10 ms | the server answers | the server's started callback |
| `internal/component/web/handler_isis_test.go` `TestISISSSEEmitsAndCloses` | 50 ms | the first event was written | a synctest bubble, if the handler blocks durably |
| `internal/component/web/handler_ospf_test.go` `TestOSPFSSEEmitsAndCloses` | 50 ms | the same | the same |
| `internal/component/web/snapshot_views_test.go` `TestSSESnapshotNewlineSafety` | 50 ms | the same | the same |

Linux only, to be proved on the server: the 200 ms sleeps after
`startTestMonitor` in `internal/component/iface/monitor_integration_linux_test.go`
(five), and the one after `startMonitorOnBus` in
`link_flap_integration_linux_test.go`. First read whether `StartMonitor` has
subscribed by the time it returns. If it has, the sleeps can go.

### 2. A quadratic drain

`releaseParkedValidations` in
`internal/component/bgp/plugins/rs/server_validation.go` removes the front of
`batch.parked` on every pass, so each pass moves the rest. The source's FlowSpec
rules are the only bound. Make the drain linear, with the same order, warnings
and count, and with nothing left parked. `markProcessed` is called only from the
defer in `processForward`, so nothing should add to the list during the drain:
read that again before relying on it.

The other two loops of this shape need no change: `authlimit.grantLocked` works
on a list capped by `maxClientWaiters`, and `retryRefused` in
`internal/plugins/anomaly/shape/rules.go` stops at the blast-radius cap.

### 3. The attribute pool shards

A `shard` in `internal/component/bgp/attrpool/pool.go` was 232 bytes when its
layout was computed for a 64-bit build on 2026-12-30. Its last fields are
counters that `intern` writes on every call, and the next shard's lock follows
them. With 64-byte cache lines, 14 of the 15 neighboring pairs share a line; with
128-byte lines, all 15 do. The page and the comment say that each lock's reader
count has its own line, which holds between locks and not between a lock and its
neighbor's counters.

No cost has been measured. On a quiet Mac, alternate the concurrent benchmarks of
`internal/component/bgp/attrpool/benchmark_test.go` with and without padding, at
least five times each. Keep the padding only if the gain is larger than the
spread. Correct the comment and
`docs/architecture/pool-architecture.md`, "Sharding", either way.

### 4. The nightly performance check

`test/perf/history/ze.ndjson` holds one run, and `le perf track --check` refuses
to compare fewer than two. On Thomas's Mac, with Docker running and the machine
quiet, `./le perf record evidence` adds the second. Docker was not running and
the load was above 50 when this page was written.

## The sleep analysis

The Go tests held 920 `time.Sleep` calls on 2026-12-30. A scan and a reading of
the calls it could not explain gave:

| Group | Finding |
|-------|---------|
| Explained by their place: a wait on a condition, a synctest bubble, or a marker | 660 |
| Unexplained, now held under a floor | 260 |

Most of the 260 are one of three kinds: a stub that is slow on purpose, a window
that shows that nothing more happens, or a real timer. They need a marker, not a
repair. A window that shows nothing happens cannot fail on a slow machine, so it
hides a defect rather than raising a false alarm. The sleeps of item 1 are the
ones that raise false alarms.

A general lint rule for slow loops was considered and dropped: the scan found
three loops that remove the front of a list and one repeated map lookup in
shipped code, and only the loop of item 2 can grow.
