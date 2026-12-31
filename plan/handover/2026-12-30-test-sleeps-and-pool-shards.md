# The pool shards on the Mac and the nightly performance check

Thomas reviewed the Blood language repository's advice on 2026-12-30 and ordered:
"do improve what you have found and do that sleep analysis". The detectors and
the fixes of their review, the tests that slept, the FlowSpec drain, the
review-round rule and the parked profile-guided build spec have landed. This page
holds the two items left, which both need a quiet Mac. No spec owns them: each is
a small direct fix.

## RESUME HERE

Work in the main checkout. Commit with `./le commit create`. Do not push. Remove
this page when items 3 and 4 have landed. Do not start Docker: item 4 waits until
Thomas has it running.

### 3. The attribute pool shards, on the Mac

On the idle Linux server, 128 bytes of padding between the shards gained nothing
measurable (2026-12-31), so the comment and the page were corrected and the
layout stays. The Mac has 128-byte cache lines where the server has 64. Thomas
settles it there himself when the machine is quiet:

    cd ~/Code/github.com/ze-software/ze/main
    sed -n '/^```bash$/,/^```$/p' plan/handover/2026-12-30-test-sleeps-and-pool-shards.md | grep -v '^```' > /tmp/pool-shards.sh
    bash /tmp/pool-shards.sh

It takes about five minutes, changes no source file, and refuses on a busy
machine (`bash /tmp/pool-shards.sh force` runs anyway). `~` in its table means no
measurable difference, and a negative percentage is a gain. The geomean line alone
is no evidence, because it averages the noise too.

If the padding gains there, weigh it against Linux, which is what production
runs. Either way, add the Mac's result to `docs/architecture/pool-architecture.md`,
"Sharding".

```bash
# Benchmarks the attribute pool with and without 128 bytes between its shards,
# in turns. The padded version reaches the compiler through an overlay.
set -eu
root=$PWD
pool=internal/component/bgp/attrpool
out=$HOME/ze-pool-shards/$(date +%Y%m%d-%H%M%S)
rounds=${ROUNDS:-8}
benchtime=${BENCHTIME:-2s}

if [ ! -f "$pool/pool.go" ]; then
	echo "Run this from the Ze checkout: cd ~/Code/github.com/ze-software/ze/main"
	exit 1
fi
cores=$(getconf _NPROCESSORS_ONLN)
load=$(uptime | sed 's/.*averages*: *//; s/[, ].*//')
if [ "${1:-}" != force ] && awk "BEGIN { exit !($load > $cores / 4) }"; then
	echo "The machine is busy: load $load on $cores cores, and this needs at most $((cores / 4))."
	echo "Close what is running, or accept a less reliable answer: bash $0 force"
	exit 1
fi

mkdir -p "$out"
awk '{ print } /^\tinternHits  *atomic\.Int64/ { print "\t_ [128]byte" }' "$pool/pool.go" >"$out/pool.go"
if [ "$(grep -c '\[128\]byte$' "$out/pool.go")" != 1 ]; then
	echo "The last field of shard in $pool/pool.go is no longer internHits: correct the awk line in $0."
	exit 1
fi
printf '{"Replace":{"%s":"%s"}}\n' "$root/$pool/pool.go" "$out/pool.go" >"$out/overlay.json"

echo "Building both versions..."
go test -c -o "$out/plain.test" "./$pool"
go test -c -overlay "$out/overlay.json" -o "$out/padded.test" "./$pool"
if cmp -s "$out/plain.test" "$out/padded.test"; then
	echo "Both builds are identical: the space was not compiled in, so there is nothing to compare."
	exit 1
fi

cd "$out"
i=1
while [ "$i" -le "$rounds" ]; do
	echo "Round $i of $rounds"
	# Swap the order each round, so heat does not always slow the same version.
	if [ $((i % 2)) = 1 ]; then order="plain padded"; else order="padded plain"; fi
	for v in $order; do
		"./$v.test" -test.run '^$' -test.bench Concurrent -test.benchtime "$benchtime" >>"$v.txt"
	done
	i=$((i + 1))
done
rm -f plain.test padded.test

if command -v benchstat >/dev/null; then
	benchstat plain.txt padded.txt | tee result.txt
else
	echo "benchstat is not installed. To compare the two files:"
	echo "  go install golang.org/x/perf/cmd/benchstat@latest"
	echo "  cd $out && benchstat plain.txt padded.txt"
fi
echo "Results: $out"
```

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
