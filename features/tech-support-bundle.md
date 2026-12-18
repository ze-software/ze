# Tech-Support Bundle (`ze request support archive`)

## Meta

| Field | Value |
|-------|-------|
| Name | Tech-Support Bundle (`ze request support archive`) |
| Kind | daemon |
| Subsystem | daemon |
| Scope | complete |
| Level | experimental |
| Components | internal/component/support, internal/plugins/support |
| Real-path tests | test/ui/support-basic.ci, test/ui/support-reason.ci, test/ui/support-module-filter.ci, test/ui/support-exclude.ci |
| Docs | docs/guide/production-diagnostics.md |
| Doc review | 2026-11-28: checked the guide's platform module against collectPlatform, module availability against the support and plugin server registrations, and local and daemon archive output against Answer, gather and writeArchive. |
| Defect review | 2026-11-28: the 2026-08-28 gate-excludes-part-of-its-population record names the support collector's FreeBSD disk accounting. collectDiskInfo now uses diskspace.Stat and diskUsageFromBlocks. The cross-platform verification gap remains recorded in that journal. |
| Extra criteria | supported: archive carries one JSON file per module with the documented schema = test/ui/support-archive-schema.ci |

## Description

`ze request support archive` collects 20 static modules covering the version, doctor findings, host and platform, configuration, crashes, disk, interfaces, routes, neighbors, environment, sysctls, runtime, kernel log, sockets, kernel modules, conntrack, file descriptors, DNS and firewall. Seven core modules collect process state such as recent logs and health checks. A running plugin server adds the event ring, plugin state and reload history. Use `ze request support archive --list-modules` to see the available modules. Locally, `--module` and `--exclude` select modules, `--since` narrows time-based logs, and `--reason` records why you collected the archive. By default Ze redacts secrets from the configuration. The local `--sensitive` flag includes them. The gzip-compressed tar file contains `manifest.json` and a JSON file for each successfully collected module. The manifest records collection errors. Locally Ze prints the archive path, or, with `\| json` typed after the command, the manifest. Through the daemon, the manifest gives the `archive-key` to read with `show data cat \| limit key <key>`. The built-in modules do not collect SMART disk health. <!-- source: internal/component/support/register.go -- static and runtime module registrations --> <!-- source: internal/component/plugin/server/support_modules.go -- registerSupportModules --> <!-- source: internal/component/support/support.go -- Answer, collectConfig, gather, writeArchive, storeAnswer --> <!-- source: internal/component/support/sanitize.go -- sanitizeConfig -->
