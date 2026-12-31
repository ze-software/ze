# The nightly performance check

Thomas reviewed the Blood language repository's advice on 2026-12-30 and ordered:
"do improve what you have found and do that sleep analysis". The detectors and
the fixes of their review, the tests that slept, the FlowSpec drain, the
review-round rule and the parked profile-guided build spec have landed. So has
item 3, the attribute pool shards: padding them gained nothing measurable on the
idle Linux server (2026-12-31), so the comment and the page were corrected and
the layout stays. This page holds the one item left, which needs a quiet Mac. No
spec owns it: it is a small direct fix.

## RESUME HERE

Work in the main checkout. Commit with `./le commit create`. Do not push. Remove
this page when item 4 has landed. Do not start Docker: item 4 waits until Thomas
has it running.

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
