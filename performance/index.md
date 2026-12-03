Benchmarks

# Performance.

Measured, not claimed.

Benchmark numbers need context: these numbers measure one scenario, on one machine, under artificial conditions. They show relative differences between implementations, not absolute performance. If it matters to you, run `le perf` on your own hardware with your own workload.

`BGP benchmark`

`le perf` establishes two BGP sessions with a device under test: a sender injects 100,000 routes, a receiver times their arrival. The harness runs each router separately in Docker on the same host. The benchmark covers Ze, BIRD, FRR, GoBGP, RustyBGP, freeRtr, rustbgpd and OpenBGPD.

Go carries an estimated 10-15% CPU overhead against C/Rust implementations. That number comes from code-path analysis, not a measured benchmark -- Ze has not been benchmarked at DFZ scale (1M+ prefixes).

- **Commit:** `6803c60c8a` (2026-11-22, `live-forwarding`, 8 GB Colima VM)
- **Convergence:** 103ms to propagate 100,000 routes (±3ms; p99 63ms)
- **Throughput:** 970,873 routes/sec sustained during propagation (±28,277 r/s)
- **Withdrawal:** 592ms from withdrawal sent to receiver idle (±1ms)
- **Full results:** [All DUTs, all runs, full methodology](https://ze-software.net/performance/bgp/)
- **Go samples:** [Hot-path Go micro-benchmarks tracked over time (ns/op, B/op, allocs/op)](https://ze-software.net/performance/samples/)

```
# build all DUT images, then run
$ ./le perf run

# test specific DUTs only
$ ./le perf run dut "ze bird"

# regenerate docs/performance.md from results
$ ./le perf compare --doc test/perf/results/*.json > docs/performance.md
```

`Prerequisites`

Docker (Colima on macOS). `le perf` works against any BGP implementation, not just Ze -- point it at your own DUT.

- [Benchmarking guide architecture, flags, JSON output](https://ze-software.net/guides/benchmarking/)
- [BGP performance tests with Ze sender, receiver, DUT, JSON](https://ze-software.net/use-cases/bgp-performance/)

## Performance evidence in the labs.

Where else the numbers show up.

### [BGP Protocol Interop](https://ze-software.net/labs/bgp-interop/)

`Daemon` `Docker`

- Ze exchanges routes with **FRR, BIRD and GoBGP** in the BGP lab.
- The benchmarks time route propagation. The lab checks which routes and attributes each peer receives.

### [VPP Dataplane Evidence](https://ze-software.net/labs/vpp-dataplane/)

`Daemon` `Docker`

- Ze programs **FIB, traffic, and firewall** into a real VPP daemon
- Dataplane throughput backs the numbers in the VPP guide

### [VLAN QoS Wire-Level Proof](https://ze-software.net/labs/vlan-qos/)

`Daemon` `AF_PACKET`

- 802.1p **PCP tagging** verified on the wire
- Not just kernel-state acceptance -- captured packets
