# Performance Samples

Curated hot-path Go benchmarks tracked over time for execution time (`ns/op`), bytes allocated (`B/op`), and heap allocations (`allocs/op`).

- Latest commit: `522c4b254d8e` (2026-11-29T00:19:27Z)
- Host: Apple M4 Max (darwin/arm64)
- Go version: `go1.27.4`
- Recorded runs: 1
- Raw data: `data/perf-samples.json`

| Benchmark | Package | ns/op (median) | B/op (max) | allocs/op (max) | Status |
| --- | --- | ---: | ---: | ---: | --- |
| `BenchmarkAppendTextASPath` | `internal/core/bgp/attribute` | 41.4 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkAppendTextAggregator` | `internal/core/bgp/attribute` | 15.6 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkAppendTextCommunity` | `internal/core/bgp/attribute` | 51.9 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkBufMuxGetReturn` | `internal/component/bgp/reactor` | 22.8 | 105 / 2048 | 0 / 0 | ok |
| `BenchmarkBufferParseUpdLineBytes` | `internal/core/textbuf` | 64.0 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkBufferParseUpdLineString` | `internal/core/textbuf` | 67.4 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkCheckPrefixLimitsInstalled` | `internal/component/bgp/reactor` | 220.4 | 0 / 16 | 0 / 0 | ok |
| `BenchmarkCheckPrefixLimitsInstalledChurn` | `internal/component/bgp/reactor` | 344.6 | 8 / 64 | 2 / 2 | ok |
| `BenchmarkCheckPrefixLimitsOffered` | `internal/component/bgp/reactor` | 139.8 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkCollapseAS4FastPath` | `internal/component/bgp/wireu` | 28.6 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkDecode` | `internal/plugins/vrrp/packet` | 27.9 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkEncode` | `internal/plugins/vrrp/packet` | 16.6 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkFilterDispatch_ZeroAlloc` | `internal/component/bgp/reactor` | 455.0 | 1 / 64 | 0 / 0 | ok |
| `BenchmarkFilterModifyEgress` | `internal/component/bgp/reactor` | 1241.5 | 281 / 2048 | 2 / 6 | ok |
| `BenchmarkForwardDirect` | `internal/component/bgp/reactor` | 2289.0 | 2112 / 3072 | 7 / 8 | ok |
| `BenchmarkFwdPoolTryDispatch` | `internal/component/bgp/reactor` | 139.4 | 997 / 1024 | 0 / 0 | ok |
| `BenchmarkNewWireUpdate` | `internal/component/bgp/wireu` | 0.5 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkRecordAnswerRows` | `internal/component/plugin` | 49.3 | 13 / 384 | 0 / 0 | ok |
| `BenchmarkRoundTrip` | `internal/component/bfd/packet` | 29.8 | 0 / 32 | 0 / 0 | ok |
| `BenchmarkSplitCIDR/ipv4` | `internal/core/bgp/nlri/nlrisplit` | 1773.5 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkSplitCIDR/ipv6` | `internal/core/bgp/nlri/nlrisplit` | 888.3 | 0 / 0 | 0 / 0 | ok |
| `BenchmarkWireUpdateEnsureParsed` | `internal/component/bgp/wireu` | 32.5 | 208 / 256 | 1 / 1 | ok |
