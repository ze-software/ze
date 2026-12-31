# Named Service Listeners

## Meta

| Field | Value |
|-------|-------|
| Name | Named Service Listeners |
| Kind | daemon |
| Subsystem | daemon |
| Scope | partial |
| Scope gaps | parse-time conflict check over a service whose server list is empty, which listens on its default endpoint |
| Level | experimental |
| Components | internal/component/config/listener.go, internal/component/config/loader_extract.go, internal/component/doctor/checks_listener.go |
| Real-path tests | test/parse/listener-conflict-wildcard.ci, test/parse/listener-conflict-api.ci, test/parse/listener-no-conflict.ci |
| Docs | docs/guide/configuration.md |
| Doc review | 2026-12-31: `CollectListenersWithDefaults` now runs at validation, commit and reload, so the sentence that left an empty list to `ze doctor` is corrected, gNMI is added, and a conflict is said to need one network instance. The listener sections of the configuration guide were read, and its sentence on `::` is corrected. |
| Defect review | 2026-10-07: plan/journal/gate-excludes-part-of-its-population.md (2026-08-23) defaulted endpoints, now read for an entry that omits its address or port and carried as a Scope gap for an empty list; plan/journal/ipv6-address-built-by-concatenation.md (2026-08-10) ServerEndpoint.Listen bare-colon join, fixed by d794af6e2a |
| Extra criteria | supported: an IPv6 listener binds with a bracketed address = test/parse/listener-ipv6-literal.ci |

## Description

Each of web, SSH, MCP, looking glass, telemetry, REST, gRPC, gNMI and the plugin hub models its listen endpoints as a named YANG list. Each entry names a listener. SSH binds its entries together or releases them all. At startup, the looking glass can serve other endpoints when one has a TLS problem. At config parse time `CollectListeners` refuses two configured endpoints that share an `ip:port` in one network instance, across services, and a dual-stack `::` endpoint beside an IPv4 endpoint on the same port, whose bind could never succeed (`dualStackPair`; a service registered with `RegisterListenerV6Only` binds `::` IPv6-only and is exempt). A plugin whose endpoints are not a `ze:listener` list, such as a container's published ports, adds them through `RegisterListenerContributor`, and an endpoint that covers a port range conflicts with any endpoint on a port inside it. An entry that omits its address or its port is compared at the YANG default the service binds. A service whose list is empty listens on its default endpoint. `ze config validate`, a commit, a reload and `ze doctor` compare that one too (`CollectListenersWithDefaults`); a daemon start does not, and there the service that cannot bind stays down. `ServerEndpoint.Listen` brackets an IPv6 host when joining it to its port. <!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping listener --> <!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension listener --> <!-- source: internal/component/config/listener.go -- CollectListeners, ValidateListenerConflicts, CollectListenersWithDefaults, RegisterListenerContributor, portsOverlap --> <!-- source: internal/component/doctor/checks_listener.go -- CollectListenersWithDefaults caller --> <!-- source: internal/component/config/loader_extract.go -- ServerEndpoint.Listen -->
