# FlowSpec-to-Firewall Bridge

## Meta

| Field | Value |
|-------|-------|
| Name | FlowSpec-to-Firewall Bridge |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | partial |
| Scope gaps | RFC 8955 and RFC 8956 predicates the ledger marks Partial |
| Level | experimental |
| Components | internal/plugins/flowspec-firewall |
| Real-path tests | test/plugin/flowspec-fw-add.ci, test/plugin/flowspec-fw-withdraw.ci, test/plugin/flowspec-fw-withdraw-removes-table.ci, test/plugin/flowspec-fw-protocol-sctp.ci, test/plugin/flowspec-fw-untranslatable-keeps-others.ci, test/plugin/flowspec-fw-legacy-table-removed.ci |
| Interop | bgp/bgp-flowspec-sctp-gobgp |
| RFCs | rfc8955, rfc8956 |
| Docs | docs/guide/flowspec-protected-router.md |
| Doc review | 2026-12-31: compared the guide's table and chains with `tableName` and the chains in state.go, and read what December changed in the guide about refused rules. |
| Defect review | 2026-10-07: journal table-ownership row judged stale by the audit; no plan/immediate spec names internal/plugins/flowspec-firewall |
| Extra criteria | supported: a translated rule drops matching packets in nftables = internal/plugins/flowspec-firewall/rfc8955_packet_zero_integration_linux_test.go::TestSelectedFlowSpecZeroPacketRateKernel |

## Description

`flowspec-firewall` plugin converts BGP FlowSpec rules into rules of a dedicated `ze_flowspec` firewall table, which is an nftables table on the kernel firewall backend. <!-- source: internal/plugins/flowspec-firewall/state.go -- tableName, tableOf -->
