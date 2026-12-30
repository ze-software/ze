# Policy Routing

## Meta

| Field | Value |
|-------|-------|
| Name | Policy Routing |
| Page | docs/guide/policy-routing.md |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | complete |
| Level | experimental |
| Components | internal/plugins/policyroute |
| Real-path tests | test/policy/policy-boot-apply.ci, test/policy/policy-interface-list.ci, test/policy/policy-interface-list-counters.ci, test/policy/policy-next-hop.ci, test/policy/policy-reload.ci, test/policy/policy-reorder.ci, test/policy/policy-set-table.ci, test/policy/policy-tcp-flags.ci, test/policy/policy-tcp-mss.ci, test/plugin/ni-policy-instance.ci |
| Docs | docs/guide/policy-routing.md |
| Doc review | 2026-12-30: verified the rule order in `docs/guide/policy-routing.md`, `docs/architecture/policyroute/policy-routing.md` and this file against `parsePolicyRoute` (`internal/plugins/policyroute/config.go`) and `movedRules` (`internal/plugins/policyroute/verify_risk.go`). 2026-12-28: verified `docs/guide/policy-routing.md`, `docs/architecture/policyroute/policy-routing.md`, and `features/policy-routing.md` against `then { network-instance <name>; accept|continue; }` (`internal/plugins/policyroute/placement.go`, `internal/plugins/policyroute/translate.go`, `internal/plugins/policyroute/rules_linux.go`). Earlier 2026-11-29 review stands: the level is experimental. |
| Defect review | 2026-11-28: component-rebuilt-during-reload (2026-11-08) is resolved in the code of 2026-12-22: replaceRules keeps identical entries, adds before removal and changes ze_pr between the two, and the allocator keeps each number in use (TestPolicyNumbersKeepTheirMeaning). one-members-bad-input-fails-every-member (2026-09-09) remains open: parseIfaceSpec accepts bare *, lowerIfaceMatch refuses its empty name, and ApplyAll reconciles the owners together. |

## Description

Policy-based routing via nftables packet marking and kernel ip rules. Steers traffic to alternate routing tables, network instances, or next-hops based on L3/L4 match criteria (address, port, protocol, TCP flags, set references). Actions: accept (bypass), drop, table N (fwmark + ip rule), network-instance NAME (steer directly into a network instance's kernel table paired with accept or continue), next-hop (auto-managed table from 2000-2999), tcp-mss clamping. The rules of a policy run in the order they are written, and `insert` moves one. Interface binding by name or wildcard prefix (e.g., `l2tp*`). A policy that names several interfaces matches traffic on any of them. Ze installs one nftables rule per named interface. Config reload reconciles nftables tables, ip rules, and auto-managed routes, and a table or next hop that stays in use keeps its mark. A configuration can name up to 500 different next hops. Ze writes the route of a next hop again when its interface returns. A start with no policy removes the policy routing that an earlier Ze left after a crash. <!-- source: internal/plugins/policyroute/marks.go -- nextHopsMax --> <!-- source: internal/plugins/policyroute/repair.go -- startRepairWorker --> <!-- source: internal/plugins/policyroute/left.go -- policyState.removeLeftAtStart --> <!-- source: internal/plugins/policyroute/config.go -- parsePolicyRoute --> <!-- source: internal/plugins/policyroute/register.go -- plugin registration --> <!-- source: internal/plugins/policyroute/placement.go -- resolveNetworkInstanceTable --> <!-- source: internal/plugins/policyroute/translate.go -- config to nftables translation --> <!-- source: internal/plugins/policyroute/rules_linux.go -- ip rule and auto-route management --> Compile-out-able with the `ze_policyroute` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown. <!-- source: feature-gates.txt -- ze_policyroute -->
