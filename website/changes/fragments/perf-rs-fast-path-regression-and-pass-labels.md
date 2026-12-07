---
spec: perf-rs-fast-path-regression-and-pass-labels
topic: BGP
---

## Before

On the BGP route-server fast path, writing a forwarded UPDATE allocated a new Adj-RIB-Out entry object for every installed prefix, allocated closure captures on each NLRI walk, and queried the recovery-owner delivery graph once per withdrawn prefix. In benchmark reports, `le perf send` did not record whether a run measured live forwarding or sender-first RIB propagation, so `le perf compare` let a newer propagation result displace the live-forwarding row for the same DUT and displayed the propagation time as the main figure.

## After

Adj-RIB-Out entries now come from per-table 256-slot chunks with a free list, NLRI walk visitors are bound once per pooled write (reaching zero steady-state allocations per forwarded write), and the recovery-owner lookup runs once per owning source per write; 100,000-route live forwarding measures 103 ms +/- 3 ms (matching BIRD at 101 ms +/- 3 ms with zero routes lost). Every `le perf send` JSON result now records its `"pass"` (`live-forwarding` or `rib-propagation`), `le perf compare` keys and renders both passes side by side across Markdown, HTML, and doc outputs (labeling pre-field files `not recorded` and rejecting unknown pass names), and `le perf send` handles passive-listen receiver handshakes and `--reconnect-wait` for peers held idle after resets.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
