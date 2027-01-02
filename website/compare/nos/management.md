# Management, automation, UI and API

## Management, automation, UI, and API matrix

<!-- comparison:management -->

<!-- source: internal/component/config/cli/cmd_edit.go -- cmdEditWithStorage -->
<!-- source: internal/component/config/confirm/confirm.go -- Window -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollback -->
<!-- source: internal/component/config/cli/cmd_diff.go -- cmdDiffImpl -->
<!-- source: internal/component/api/rest/server.go -- registerRoutes -->
<!-- source: internal/component/gnmi/server.go -- NewServer -->
<!-- source: internal/component/mcp/tools.go -- generateTools -->
<!-- source: cmd/ze/hub/service_web.go -- startWebServer -->

## Evidence appendix: management, automation, UI, and API

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:management-evidence -->

<!-- source: internal/component/cli/contract/commit.go -- commitSubcommands -->
<!-- source: internal/component/cli/commit_window.go -- errCommitConfirmedNeedsDaemon, WindowCommit.Run -->
<!-- source: internal/component/config/confirm/monitored.go -- Window.Monitored -->
<!-- source: internal/component/config/cli/cmd_history.go -- cmdHistoryImpl -->
<!-- source: cmd/ze/hub/config_upload_ssh.go -- registerSSHConfigUpload -->
<!-- source: internal/component/web/handler_config_commit.go -- HandleConfigChanges -->

### Gaps and unclear items

- **Ze refused configuration at start:** After snapshot `3451913435`, Ze starts the last configuration version that ran on the router (`recovery` pointer), leaves the refused text untouched, refuses commits, and reports `doctor-config-rescue` (`cmd/ze/hub/rescue.go`, `cmd/ze/hub/rescue_report.go`, `cmd/ze/ze_core_start_recovery.go`). VyOS [records a failed load](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/helpers/vyos-boot-config-loader.py) and exits. It tries no earlier configuration. After an upgrade it can return to the previous image, if the operator set `system option reboot-on-upgrade-failure`. freeRtr [applies the lines it accepts](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgInit.java#L1268-L1303) and logs the errors. Outside this matrix, Junos activates an operator-saved rescue configuration when boot cannot activate the current configuration (`UI_DEVICE_IN_RECOVERY_MODE`, `docs/architecture/core-design.md` Facts).
- The [Ze SSH server](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/cmd/ze/hub/service_ssh.go#L190-L204) registers a configuration upload subsystem and has no NETCONF handler.
- **Ze commit-confirm without a daemon:** `commit confirmed` works in daemon sessions and in file mode. A session editor refuses it when no daemon runs that configuration ([commit_window.go](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/cli/commit_window.go) `errCommitConfirmedNeedsDaemon`).
- **Ze commit that watches the connection:** After snapshot `3451913435`, Ze adds `commit monitored <seconds>` ([monitored.go](https://github.com/ze-software/ze/blob/ad4957671dc46ba387d84d5eac6ab8ded031064e/internal/component/config/confirm/monitored.go) `Window.Monitored`). Ze rolls the change back when the operator's SSH session stops answering heartbeats or a new login does not work, and keeps it when both held until the end. It works only from a client of Ze (`ze cli`, `ze config edit <name>` or `ze ssh`), and a login with a one-time password cannot use it ([Commit Monitored](../../../guides/config-editor/#commit-monitored)).
- VyOS generates commands from its [service definitions](https://github.com/vyos/vyos-1x/tree/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions). These provide no gNMI or NETCONF server option.
- The [VyOS SSH template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/ssh/sshd_config.j2#L20-L40) registers SFTP as its only subsystem. Linux network events named NETCONF refer to Netlink messages.
- VyOS documents editing and saving the configuration in the [GraphQL playground](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/services/api/graphql/README.graphql#L2-L56). Users send API requests in a browser. The reviewed VyOS repositories hold no other browser editor. The [HTTP application](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/services/vyos-http-api-server#L248-L264) has no built-in MCP endpoint.
- freeRtr exposes [command operations over HTTP](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpHost.java#L1086) and a [web terminal](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/term.js#L1). The [command handler](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpHost.java#L1068) treats POST as GET. The reviewed source tree contains no mention of OpenAPI or Swagger. The CLI offers a `json` table mode ([userFormat.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userFormat.java)).
- **freeRtr rollback:** `configure revert` restores running to startup ([userExec.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userExec.java)) and a session-drop auto-revert exists ([userLine.java](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userLine.java)), and `configure replace` applies the differences to any saved file. It keeps one backup copy, with no numbered revisions.
- The freeRtr [looking glass](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc/lookingglass/rou4.tcl#L1-L7) uses a Tcl script to run CLI commands. Its [Java module](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/module-info.java#L6-L14) exports no packages. We found no separate public plugin SDK.
- The freeRtr [service registry](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servGenList.java#L304) and [management endpoints](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpUtil.java#L1327) include neither a gNMI nor an MCP server.

</details>
