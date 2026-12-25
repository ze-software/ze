# IRR BGP Import Filtering

## Meta

| Field | Value |
|-------|-------|
| Name | IRR BGP Import Filtering |
| Page | docs/guide/irr-filtering.md |
| Kind | daemon |
| Subsystem | bgp |
| Scope | complete |
| Level | stub-backed |
| Components | internal/component/bgp/plugins/filter_irr, internal/plugins/irr, internal/component/resolve/irr |
| Real-path tests | test/plugin/filter-irr.ci, test/plugin/filter-irr-fail.ci, test/plugin/filter-irr-update.ci, test/plugin/irr-restart-keeps-bgp-list.ci, test/plugin/filter-irr-two-sets-one-as.ci, test/plugin/filter-irr-named-set.ci, test/plugin/filter-irr-group-policy.ci, test/plugin/filter-irr-dynamic-member.ci, test/plugin/filter-irr-peer-waits.ci, test/plugin/filter-irr-peer-waits-unreachable.ci, test/plugin/filter-irr-dynamic-waits.ci, test/reload/irr-one-session-changes-set.ci, test/reload/irr-opt-out-commit-window.ci |
| Docs | docs/guide/irr-filtering.md |
| Stub evidence | test/plugin/filter-irr.ci, test/plugin/filter-irr-fail.ci, test/plugin/filter-irr-update.ci, test/plugin/irr-restart-keeps-bgp-list.ci, test/plugin/filter-irr-two-sets-one-as.ci, test/plugin/filter-irr-named-set.ci, test/plugin/filter-irr-group-policy.ci, test/plugin/filter-irr-dynamic-member.ci, test/plugin/filter-irr-peer-waits.ci, test/plugin/filter-irr-peer-waits-unreachable.ci, test/plugin/filter-irr-dynamic-waits.ci, test/reload/irr-one-session-changes-set.ci, test/reload/irr-opt-out-commit-window.ci |
| Doc review | 2026-12-23: read against `irrPlugin.answerPeerReady`, `explainMissing`, `discoverASN` and `staleFindings`. The guide says that a peer starts once its list is stored, what a waiting peer shows, that a running session keeps running and is asked for its routes again, and which warnings a failed or empty refresh raises. |
| Defect review | 2026-10-07: journal command-takes-an-untyped-positional-value row naming filter_irr taken as open |
| Extra criteria | supported: prefix lists built from a real IRR mirror or recorded answers = test/plugin/filter-irr-recorded-mirror.ci |

## Description

`bgp-filter-irr` gives each BGP session the import prefix-list of its own IRR AS-SET and rejects received prefixes outside it. The AS-SET is the peer's, else its group's, else the one PeeringDB registers, else the prefixes registered to the AS itself. `bgp-filter-irr:AS-CUSTOMER` names one in the filter. Two sessions of one AS can enforce two AS-SETs, and the members of a dynamic group are filtered too. A peer starts once its lists are stored, and its row in `show bgp peer` says what it waits for. <!-- source: internal/component/bgp/plugins/filter_irr/policy.go -- irrSettings, irrPolicy --> It fetches nothing: the `irr` plugin fetches, schedules (`system irr refresh-interval`) and stores every list, and the filter reads the stored copies, so a restart enforces the lists it enforced before with no IRR query. Ze contacts no built-in whois or PeeringDB server: `system irr server` and `system irr source-address` must be written when any BGP or firewall IRR filter is configured (and `system peeringdb url` and `system peeringdb source-address` when a filter resolves a bare AS number); tab completion offers the known IRRd whois servers (`whois.radb.net`, `rr.ntt.net`, `rr.arin.net`) and the PeeringDB URL (`https://www.peeringdb.com`) with comments. At startup, an absent server or source leaves every stored list enforced without contacting any external service and reports the `set` lines under `doctor-service-not-started`. Includes status, prefix inspection and dry-run checks; `update irr` and `clear irr` refresh and remove the stored lists. <!-- source: internal/component/bgp/plugins/filter_irr/stored.go -- storeReader --> <!-- source: internal/plugins/irr/datasets.go -- writeDataset --> <!-- source: internal/plugins/irr/validate.go -- validateIRRServerTree --> <!-- source: internal/component/resolve/irr/known_servers.go -- KnownWhoisServers -->
