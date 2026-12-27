---
spec: api-config-session-commit-conflicts
topic: API
feature: rest-grpc-api
pages: docs/guide/api.md, docs/guide/gnmi.md
compare: none: no comparison table describes API config session merge or conflict semantics
checked: website/compare/bgp/api.md, website/compare/bgp/projects.md, website/compare/nos/management.md, website/project/index.md
found-by: review
---

## Before

REST, gRPC, and gNMI configuration sessions committed their entire candidate
configuration snapshot over the running configuration without checking whether
another CLI, web, or API session had committed since the session opened. When
two operators or automation scripts edited the router concurrently, the second
API commit silently overwrote every change the first commit had applied, even
on completely unrelated sections of the configuration. Validation and
management lockout checks also ran against the session's pre-merge copy outside
the commit lock, a failed runtime reload left the staged candidate pointer in
storage, and concurrent commits without a confirmed-commit window had no
in-process serialization.

## After

REST, gRPC, and gNMI configuration sessions now track and commit only their own
recorded delta relative to the configuration that was committed when the
session opened, without creating per-user draft files on disk. Inside commit
serialization, Ze reloads the latest committed configuration: if another commit
changed only disjoint keys or sections, Ze merges the session's delta onto the
latest committed configuration, validates the merged candidate, runs the
management commit lockout guard on the merged result, and applies it so both
commits survive. If another commit changed or removed an overlapping key,
section, or ancestor, Ze refuses the commit and preserves the prior committed
configuration: REST returns HTTP `409 Conflict` with a three-part error and a
`conflicts` array (`path`, `type`, `previous-value`, `committed-value`,
`your-value`, with secret leaves masked fail-closed) while keeping the session
open; gRPC returns `ABORTED` with recovery steps while keeping the session
open; and gNMI `Set` returns `ABORTED` with `Get`/retry guidance and
automatically discards its ephemeral session. Passing `force` (`{"force":
true}`, `Force: true`, or `ze-commit-force=true`) remains scoped to non-lockout
risk warnings and never bypasses stale conflicts. Failed runtime reloads now
clear the staged candidate pointer, uncommitted interactive drafts never block
API commits, and interactive SSH and web sessions continue to detect stale
conflicts against API commits and prompt with the diff.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
