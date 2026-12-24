Benchmarks

# Performance.

Last reviewed 21 December 2026.

These results describe one workload on one machine. The routers performed different work. Use your own policies, peer count and hardware to estimate capacity.

`BGP benchmark`

On 22 November 2026, six configurations each delivered 100,000 IPv4 routes between two peers with zero loss in three retained live runs. Ze used its route-server fast path. BIRD and FRR used ordinary eBGP.

Median convergence was 103 ms for Ze and 101 ms for BIRD. Both had a standard deviation of 3 ms. The difference is inconclusive. The run did not identify the bottleneck.

In a separate `rib-propagation` pass, Ze delivered 0 of 100,000 routes. The figures here cover only `live-forwarding`. The raw result files are not published.

- **Ze commit:** `6803c60c8a` (2026-11-22, 8 GB Colima VM, 4 vCPUs)
- **Convergence:** 103ms to propagate 100,000 routes (±3ms; p99 63ms)
- **Throughput:** 970,873 routes/sec averaged over convergence (±28,277 r/s)
- **Withdrawal:** 592ms from withdrawal sent to receiver idle (±1ms)
- **Full results:** [Configurations, results and methodology](https://ze-software.net/release/master/performance/bgp/#results)
- **Go samples:** [Hot-path Go micro-benchmarks tracked over time (ns/op, B/op, allocs/op)](https://ze-software.net/release/master/performance/samples/)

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

- [Benchmarking guide architecture, flags, JSON output](https://ze-software.net/release/master/guides/benchmarking/)
- [BGP performance tests with Ze sender, receiver, DUT, JSON](https://ze-software.net/release/master/use-cases/bgp-performance/)

## Performance evidence in the labs.

Where else the numbers show up.

### [BGP Protocol Interop](https://ze-software.net/release/master/labs/bgp-interop/)

`Daemon` `Docker`

- Ze exchanges routes with **FRR, BIRD and GoBGP** in the BGP lab.
- The benchmarks time route propagation. The lab checks which routes and attributes each peer receives.

### [VPP Dataplane Evidence](https://ze-software.net/release/master/labs/vpp-dataplane/)

`Daemon` `Docker`

- Ze programs **FIB, traffic, and firewall** into a real VPP daemon
- The lab checks what Ze programs, not speed: the throughput figures in the VPP guide are IPng Networks' own

### [VLAN QoS Wire-Level Proof](https://ze-software.net/release/master/labs/vlan-qos/)

`Daemon` `AF_PACKET`

- 802.1p **PCP tagging** verified on the wire
- Not just kernel-state acceptance -- captured packets
