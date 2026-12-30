# The pool shards and the nightly performance check

Thomas reviewed the Blood language repository's advice on 2026-12-30 and ordered:
"do improve what you have found and do that sleep analysis". The detectors and
the fixes of their review, the tests that slept, the FlowSpec drain, the
review-round rule and the parked profile-guided build spec have landed. This page
holds the two items that need a quiet Mac. No spec owns them: each is a small
direct fix.

## RESUME HERE

Work in the main checkout. Commit each item on its own with
`./le commit create`. Do not push. Remove this page when items 3 and 4 have
landed. Do not start Docker: item 4 waits until Thomas has it running.

On 2026-12-30 both were left again: the load was 27, other sessions had test runs
in the queue, and Docker was not running.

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
quiet, `./le perf record evidence` adds the second.

## The sleep analysis

The Go tests held 920 `time.Sleep` calls on 2026-12-30, and 260 of them gave no
reason. After the fixes and with a stricter detector, 244 give none, and the
floor in `test/health/sensitivity-baseline.json` holds them there.

Most of the 244 are one of three kinds: a stub that is slow on purpose, a window
that shows that nothing more happens, or a real timer. They need a marker, not a
repair. A window that shows nothing happens cannot fail on a slow machine, so it
hides a defect rather than raising a false alarm. One of these windows could wait
on a signal instead: `TestISISReceivedLSPBadChecksumDropped` could wait for the
bad-checksum counter.

A general lint rule for slow loops was considered and dropped: the scan found
three loops that remove the front of a list and one repeated map lookup in
shipped code. The one that could grow is fixed, with a second of the same shape
beside it.
