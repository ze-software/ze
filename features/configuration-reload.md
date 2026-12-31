# Configuration Reload

## Meta

| Field | Value |
|-------|-------|
| Name | Configuration Reload |
| Page | docs/features/config-reload.md |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | partial |
| Scope gaps | reload safety that depends on component-specific journals, privileged dataplane rollback evidence |
| Level | experimental |
| Components | cmd/ze/hub/main_reload.go, internal/component/plugin/server |
| Real-path tests | test/reload/reload-add-peer.ci, test/reload/reload-remove-peer.ci, test/reload/reload-bad-config.ci, test/reload/reload-no-change.ci, test/reload/tx-protocol-rollback.ci, test/reload/tx-bgp-rollback.ci, test/reload/tx-protocol-sighup.ci, test/reload/bgp-bfd-added-live.ci, test/reload/bgp-bfd-removed-live.ci, test/reload/bgp-bfd-profile-edit-live.ci, test/reload/bgp-bfd-dynamic-toggle-live.ci, test/reload/bgp-bfd-shared-session-widens.ci, test/reload/bgp-rpki-attach-live.ci, test/reload/bgp-attach-receive-only-live.ci, test/reload/bgp-attach-grant-change-live.ci, test/reload/bgp-attach-no-route-refresh-restarts.ci, test/reload/bgp-attach-sent-direction-restarts.ci, test/reload/bgp-attach-dynamic-receive-only-live.ci, test/reload/bgp-dynamic-filter-swap-live.ci, test/plugin/attach-process-reload.ci |
| Docs | docs/features/config-reload.md |
| Doc review | 2026-12-31: `RefuseChangedDeclarations` refuses a reload that changes an external plugin, so the claim that one is replaced with rollback is corrected here and on the feature page. `runReloadContext`, `rollbackReload` and `verifyLocalAddressKept` match the rest. |
| Defect review | 2026-10-07: open: plan/journal/rollback-forgets-partial-apply.md row 7, plan/release/validation/spec-bgp-reload-rich-peer-no-bounce.md |

## Description

Live reload via SIGHUP with automatic reconciliation. Reload stages edited config as a candidate version and promotes it to active only after runtime reload succeeds. Plugin-server transactions, config-provider roots, and subsystem reload roll back on failure. A reload that adds, removes, or changes an external plugin is refused until Ze restarts. Remaining reload safety depends on component-specific journals and privileged dataplane evidence. A commit or a reload that takes an address off its interface while BGP still names it is refused, and the refusal gives the commands that let it pass ([an address that BGP still uses](../docs/guide/config-reload.md#an-address-that-bgp-still-uses)). <!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept --> <!-- source: internal/component/plugin/server/reload_declarations.go -- RefuseChangedDeclarations -->
