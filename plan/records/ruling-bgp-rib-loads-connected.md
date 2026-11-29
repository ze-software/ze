# Ruling: the BGP RIB loads the connected routes source without a `connected { }` block

- **Date:** 2026-11-28
- **Owner:** Thomas Mangin
- **Context:** With the `bgp-rib` plugin loaded and no top-level `connected { }` block, Ze selected no best path for a received route whose next hop sat on a directly connected subnet. Next-hop admission resolves through the shared Loc-RIB, and the only writers of interior routes into it (connected, static, OSPF, IS-IS and the route-install RPC) load from their own config. The interop scenario `show-rib-under-frr-load` failed with "show bgp rib best | first 50 carried 0 rows, expected 50", and `bgp-addpath-best-path-pmacct` failed for the same reason. The only notice an operator got was the `bgp-rib-unresolved-next-hop` doctor check.

## Decision

The main session put two options to Thomas:

- **Option A:** `bgp-rib` resolves next hops against directly connected networks without the operator writing `connected { }`: the BGP RIB loads the connected routes source automatically, shown as implied. This matches RFC 4271 Section 3.2 and Section 9.1.2.1, and what FRR and BIRD do (FRR's zebra installs connected routes from interface addresses with no stanza; BIRD resolves a single-hop next hop through `if_connected`).
- **Option B:** keep the connected source explicit and add warnings.

Thomas's words, as voice-transcribed, answering that choice:

> "Yes fix"

The main session read it as choosing Option A, and set Option B aside. This record was written by the implementing agent from the brief the main session gave it, which carried the options and the answer above. The main session holds the conversation and corrects this record if its reading differs.

## Confirmation

On 2026-11-29 the main session showed Thomas the Design decisions row of `docs/architecture/route-selection.md` as written, with what it rules out and the operator example (a `bgp { }` config, a next hop on a local /24, no `connected { }` block: the route is selected and `connected` is listed as implied by `bgp-rib`). His answer, voice-transcribed: "Yes, that's what I understand as well". The reading of Option A above stands.

## What this requires

1. A config that holds BGP and no `connected { }` block loads the connected routes plugin, and a received next hop on a directly connected subnet resolves and can be selected.
2. The dependency is declared by the `bgp-rib` plugin's own registration. No engine or config code names either plugin.
3. A written `connected { }` block keeps working as before, and the implied load never runs a second instance.
4. The load is shown as implied, with `bgp-rib` as its reason.

## What this departs from

The comment in `internal/plugins/connected/register.go` that read "StartAfter, never a load" described connected's edge toward the redistribute orchestrator. That edge is unchanged. What changes is that a plugin now loads connected: before this ruling only its own config root did.

## How it was built

- `bgp-rib` names `connected` in its `OptionalDependencies`, with no `ConfigNeeds` entry, so dependency resolution pulls it whenever it is registered (`internal/component/bgp/plugins/rib/register_connected_linux.go`).
- The edge is declared on Linux only. Connected pulls the interface component, and that component has an OS backend on Linux alone: on another system it refuses the boot for want of a backend, so a bare edge would stop every BGP daemon there. Off Linux the BGP RIB behaves as it did before this ruling. A standing rule settles the limit: production is Linux, and a limitation that exists only on macOS waits until after the first release (`ai/META-DECISIONS.md`, "Goal and scope").
