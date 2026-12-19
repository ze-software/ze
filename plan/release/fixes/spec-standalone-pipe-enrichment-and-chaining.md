# Spec: Standalone pipe enrichment and chaining

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Standalone `ze pipe origin` silently omits available origin data. Passing filtered JSON between two processes can make the second filter reject the rows. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-19 |

## Task

Make a standalone origin lookup add the available network fields to an IP
address. Let a second `ze pipe` process use the resulting rows after the first
process filters them. Preserve the original fields and the history of filters.
Prove both fixes together through the shell, and separately so that a failure
in one cannot hide a failure in the other.

## Resume here

Thomas confirmed both failures belong in this spec and paused at the research
checkpoint on 2026-12-19. No design has been approved and no code has changed.

First settle how to recognize prior filter history on arbitrary JSON input.
The proposal is to recognize only a nonempty top-level `pipe` list of steps
with a nonempty string `op` and an optional string `arg`. An application can
produce exactly that shape too. Decide how to protect that case, the existing
user-field collision refusal and the `raw` escape before specifying the merge.

Then define the offline DNS input and failure behavior, write the acceptance
criteria and tests for both defects, and complete the design review. The
mechanisms below describe a proposed direction. The next session can resume
from this record alone.

## Required Reading

- [ ] `ai/doors/system.md` and `cmd/ze/README.md`. → Constraint: The local
  entry point must work without starting a daemon or depending on a plugin
  registered in a different process.
- [ ] `internal/component/command/README.md` and `docs/architecture/api/commands.md`,
  Design decisions. → Constraint: Each operation acts on the answer before it.
  Leave command-specific operations such as `limit` with the producer.
- [ ] `docs/architecture/api/json-format.md`, the response envelope, and
  `docs/features/formatting.md`, The offline way. → Constraint: Keep the
  documented JSON representation and preserve exact integers.
- [ ] `docs/architecture/resolve.md`, Design decisions. → Constraint: An
  offline process needs an explicit DNS source. Never fall back to the
  machine's resolver configuration or send addresses to a default public server.

## Current Behavior

Reproduced locally on 2026-12-19 with the existing `./ze` launcher.
With a list containing one up peer at 127.0.0.1, `ze pipe 'where state = up'`
followed by `ze pipe first 1` fails with “several lists (data, pipe)”.
Adding `raw` to the first chain lets the second process read the row but
loses the first filter's history. A single chain can already select the
field that `resolve` added.

There is also a silent wrong answer. With two rows, `ze pipe count` followed
by `ze pipe count` prints one. The second process counted the single history
entry. In one chain, `validateCountDocumentFollowers` in
`internal/component/command/pipe.go` rejects a second count because the
first produced a document. A prior step must never supply rows.

The origin defect follows from the startup path. A loopback lookup alone
cannot prove it because loopback has no public origin. The test in
`cmd/ze/pipe_surfaces_test.go`, `TestStandalonePipeAddressOperatorsWalkArbitraryFields`,
installs both resolvers before it calls the command. It proves the walk
works once configured and cannot detect missing startup wiring.

## Existing Mechanisms

| Mechanism | Where | What it does today | Use in this fix |
|-----------|-------|--------------------|-----------------|
| Standalone chain | `cmd/ze/ze_core_pipe.go` `runPipe` and `internal/component/command/pipe.go` `ProcessStandalonePipesChecked` | Checks operations and reads up to 256 MiB from stdin. Address operations inspect all IP-valued fields. | Extend the standalone entry path. Keep one parser for quoted chains and single stages. |
| Offline DNS | `internal/component/resolve/cli/cmd_cymru.go` `cmdCymru` | Builds a DNS client from an explicit server and closes it after use. | Reuse its resolver construction and lifetime for offline lookups. |
| Origin lookup | `cmd/ze/hub/main_system.go` `cymruOriginAdapter.LookupOrigin` and `internal/component/resolve/cymru/cymru.go` `LookupOrigin` | The hub connects the DNS service to the command. The lookup currently treats a failed origin query like an empty reply. | Share the existing lookup. Distinguish a failed query from a valid negative answer at the standalone boundary. |
| Address decoration | `internal/component/command/pipe_origin.go` `LookupOrigin`, `originJSON` | With no resolver it returns an empty result. With a result it adds missing ASN, AS name and prefix fields alongside the address. | Retain the recursive walk and preserve existing keys. |
| Row selection | `internal/component/command/answer_shape.go` `rowsInKeyed` and `pipe.go` `applyTake` | Two candidate lists cause a refusal, even when one is filter history. | Keep the ambiguity check for actual data lists. Separate history before row selection. |
| Filter history | `internal/component/command/pipe.go` `collectPipeMeta`, `injectPipeMeta` | Wraps an array under `data`, adds `pipe` to an object and refuses an existing `pipe` key. | Extend standalone handling to retain previous steps and append new ones exactly once. Never execute a recorded step. |

## Data Flow

1. The shell passes bytes between processes. The second process receives
   neither the first command's registry nor its resolver.
2. The first filter emits rows and a list of steps. The next row operator
   sees both lists. Even if it selects the correct list, the metadata writer
   would refuse the existing key.
3. The standalone address walk has no origin resolver. The daemon and web
   startup paths install one in their own processes only.

## Risks & Assumptions

| ID | Assumption or risk | Basis and impact | Validation or mitigation | Status |
|----|--------------------|------------------|--------------------------|--------|
| A-1 | Input may contain an application field named `pipe`. | Treating every such field as history would hide data. | Exercise ordinary fields, malformed metadata and a genuine second row list. | Open |
| A-2 | A missing origin can be a valid DNS answer. | A test that accepts unchanged output would miss a disconnected resolver. | Serve a known positive record, an absent record and a failing query locally. Check the query and the resulting rows. | Open |
| A-3 | A successful one-process chain can hide a process boundary failure. | The parser sees only one chain and writes metadata once. | Compare output from independent processes with one equivalent chain. | Open |
| R-1 | The only list is filter history. | Counting a count returns one. | Test a count document with one and with several history steps. | Reproduced |
