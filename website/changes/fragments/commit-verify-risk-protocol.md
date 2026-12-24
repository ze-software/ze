---
spec: commit-verify-risk-protocol
topic: Config
feature: configuration
pages: docs/guide/config-editor.md, docs/guide/api.md, docs/guide/operations.md, docs/plugin-development/protocol.md
compare: none: no comparison page in docs/comparison.md or website/compare/ covers commit-verify risk warnings
---

## Before

Running `commit verify` checked only static YANG and custom-section validation, so runtime plugin refusals and management-path warnings stayed hidden until a live commit ran. Plugins also had no view of the committing session's origin or egress route, so a plain remote `commit now` on a BGP, OSPF, IS-IS, static route, interface, firewall, or policy-route change could drop the operator's own SSH or API connection without warning.

## After

`commit verify` over SSH, Web, REST, and gRPC now runs the live non-mutating verify-only pipeline across participating plugins (internal and external) and prints structured warnings (`code`, `severity`, `subject`, `message`, `fix`) without applying state or installing staged capabilities. Remote commits pass the committing session's trusted socket origin and hub-resolved egress route to plugins; any warning with severity `"risk"` stops a plain remote `commit now` before apply and asks for `commit confirmed <seconds>` or `commit now force`. `force` overrides non-lockout risk warnings only—direct service ACL and interface-VRF lockouts remain hard-gated on `commit confirmed`. REST, gRPC, and gNMI accept `force` (`ze-commit-force` over gNMI) for non-lockout risk warnings and refuse `confirmed=true` (`ze-commit-confirmed=true` over gNMI) with HTTP 400 or `INVALID_ARGUMENT` because they do not open an automatic rollback window; use `commit confirmed <seconds>` over SSH or the web editor for confirmed commits.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
