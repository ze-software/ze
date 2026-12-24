---
kind: note
level:
stage:
---
**Name what bounds every measured number.** Before reporting, acting on, or picking a winner from a benchmark, identify the limiting resource (CPU, lock, disk, network, load generator, setting) from profiles or counters — never guesses — and rule out errors/dropped routes, work outside the timed region, default-configured baselines, noise larger than the gap, and pieces too small to move end-to-end latency. Without run count, spread, and limiter, label the number inconclusive (`docs/guide/benchmarking.md`, "Before you report a number").
