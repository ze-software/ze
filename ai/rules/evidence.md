# Evidence and Guards

**When:** stating what code does or a measured number means, acting on recorded claims, writing or reviewing a guard, or writing a string listing data a registry holds
**Severity:** blocking
**Related:** writing, planning, protocol

## Directives

**Watch for six failure modes that feel checked from the inside:**
- **Coherence is not evidence:** name the keystone fact and read its producer rather than trusting a consistent story.
- **Zero hits is not absence:** run the search pattern against a known control first.
- **A peer's correction is still a claim:** verify it at the producer before acting or relaying it to Thomas.
- **A pending result is not a result:** wait until the producer reports before recording or acting on a verdict.
- **The named example is the worst sample:** check the full set a claim covers, not the instance its author already picked.
- **Judge a guard at its consumer:** read the function that turns data into a verdict, never only the parser or renderer producing the data.

**Name what bounds every measured number.** Before reporting, acting on, or picking a winner from a benchmark, identify the limiting resource (CPU, lock, disk, network, load generator, setting) from profiles or counters — never guesses — and rule out errors/dropped routes, work outside the timed region, default-configured baselines, noise larger than the gap, and pieces too small to move end-to-end latency. Without run count, spread, and limiter, label the number inconclusive (`docs/guide/benchmarking.md`, "Before you report a number").

**Separate observed facts, derived conclusions, and inferences** (label inferences explicitly) in reports, audits, and specs. Carry forward every search cap, skipped build tag, or partial scope so a truncated scan is never reported as complete.

## No Fabrication

**Before you claim code behaves a certain way, or recommend work premised on it, you MUST read the function that produces the behavior.** Naming the caller, the config that reaches it, or a comment beside it does not discharge this. A claim whose producer you have not read MUST be labelled "unverified", and you MUST NOT recommend work on it.

**Current verification claims MUST name canonical source and the command that produced the directly observed result, including scope, failures, and skips.** A volatile session path MUST NOT serve as retained proof. An unchanged check already observed in the current work MUST NOT be rerun merely to renew its timestamp.

**Quote owner requirements verbatim on a durable page** (dated, unedited if from conversation) and point specs, comments, and tests at that page instead of paraphrasing them (`docs/architecture/config/apply-ordering.md` shows the shape). Summaries drift like a second copy.

**You MUST read the implementation source this session before you write a spec or a design.** `writeDesignEvidence` (`internal/le/hookruntime/writeedit.go`) requires current source records for the design's existing producer subjects, bound to path, content digest and harness context. An unrelated read, stale digest or generic LSP marker proves nothing about the subject. The hook is a backstop you MUST NOT treat as evidence that the source was understood.

**A line number MUST NOT appear in a document unless a generator maintains it.** Nothing refreshes a hand-typed one and nothing can tell it has gone wrong, so name the file and the symbol instead. A file earns the exception by declaring `GENERATED ... do not edit` in its first ten lines, which is what `writeLineCitation` reads rather than a list of filenames.
