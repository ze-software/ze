# The Ze blog

Design notes, deep dives, and engineering essays on how Ze is built. For week-by-week shipping notes, read the [changelog](../project/changes/).

## Latest article

- [Putting Ze on my home router hardware](testing-ze-on-my-home-router/index.md) (2026-12-07): Taking a VyOS home router configuration onto an Intel N100 appliance, getting working internet on the first try, listing the CLI bugs left before release, and showing what Ze's testing catches upstream.

## Architecture and performance

Memory reuse, wire formats, and configuration design inside Ze.

- [Debugging a live router at two in the morning](debugging-a-live-router/index.md) (2026-11-27): How Ze gives operators three simple debugging commands and lets an AI assistant narrow down an outage over CLI or MCP without guessing through logs.
- [Giving ExaBGP scripts the performance Python could not](exabgp-bridge-performance/index.md) (2026-11-27): How Ze redesigned its ExaBGP bridge around a positional ASCII wire line, direct unicast rendering and a zero-allocation text buffer parser so ExaBGP scripts handle full routing tables.
- [How Ze isolates faults and keeps diagnostics alive](fault-isolation-and-live-diagnostics/index.md) (2026-11-27): How Ze pairs task-level panic containment, optional separate plugin processes, lock-free diagnostics and bounded memory rings so a local fault stays contained and observable.
- [One configuration engine, many protocols](one-engine-any-plugin/index.md) (2026-11-22): How Ze uses YANG to validate changes across plugins, orders their application and lets operators roll back an unconfirmed remote change.
- [How Ze reuses memory for BGP UPDATEs](how-ze-manages-memory/index.md) (2026-08-04): From the Amiga demo scene to BGP UPDATEs, earlier experience informs how Ze reuses memory and avoids unnecessary allocation in Go.

## Testing and verification

How Ze establishes protocol compliance, chaos resilience, and reproducible failure proofs.

- [Putting Ze on my home router hardware](testing-ze-on-my-home-router/index.md) (2026-12-07): Taking a VyOS home router configuration onto an Intel N100 appliance, getting working internet on the first try, listing the CLI bugs left before release, and showing what Ze's testing catches upstream.
- [Deterministic simulation testing for BGP](deterministic-simulation-testing-bgp/index.md) (2026-11-27): How Ze adapts TigerBeetle VOPR-style swarm fuzzing, wire-level stream faults, white-box reactor checks and automatic shrinking for BGP in Go, and where standard Go differs from a deterministic hypervisor like Antithesis.
- [Breaking BGP on purpose with Le Chaos](le-chaos/index.md) (2026-11-27): How Le Chaos tests BGP routing under deterministic faults, from virtual-clock simulations and a live HTMX dashboard to Linux netlink interface flaps and synchronous MCP control.
- [The proof is the expensive part](the-proof-is-the-expensive-part/index.md) (2026-08-06): Ze aims to meet every applicable mandatory RFC requirement. Interoperability labs and tests tied to the RFC text help establish what the running router does and which claims remain unverified.

## Development methodology

How Ze is built with AI: repository conventions, development rules, and generated documentation.

- [How better models and repository rules accelerated Ze](a-year-of-building-ze-with-ai/index.md) (2026-11-27): Eleven months of Ze's Git history show two curves moving together: more capable AI models, and months spent building repository rules and the le tooling that now let agents handle high-level work unsupervised.
- [Keeping documentation in step with the code](reference-from-the-system/index.md) (2026-08-22): Ze generates public reference from its code and records, with links to the decisions behind them. Operators and future AI sessions can use the same maintained account of the system.
- [AI coding has not had its Rails moment](ai-coding-has-not-had-its-rails-moment/index.md) (2026-08-10): AI coding needs shared conventions for connecting requirements and design decisions to their implementation, and for keeping those relationships current.
- [The repository is half the AI harness](the-repository-is-the-ai-harness/index.md) (2026-08-09): Ze's development rules define what an AI agent must achieve and how to check the result, including the qualities a working demonstration can leave untested.
- [AI slop is human slop](ai-slop-is-the-wrong-test/index.md) (2026-08-03): Slop happens when a human ships unchecked code, whether a person or an AI wrote it. Ze uses coding agents heavily, so every change has to pass protocol tests, independent review and engineering judgement.
