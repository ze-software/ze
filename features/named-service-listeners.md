# Named Service Listeners

## Meta

| Field | Value |
|-------|-------|
| Name | Named Service Listeners |
| Kind | daemon |
| Subsystem | daemon |
| Scope | partial |
| Scope gaps | parse-time conflict check over endpoints left at their YANG default |
| Level | experimental |
| Components | internal/component/config/listener.go, internal/component/config/loader_extract.go, internal/component/doctor/checks_listener.go |
| Real-path tests | test/parse/listener-conflict-wildcard.ci, test/parse/listener-conflict-api.ci, test/parse/listener-no-conflict.ci |
| Docs | docs/guide/configuration.md |
| Doc review | 2026-11-28: `CollectListeners` and `ValidateListenerConflicts` check explicit conflicts including dual-stack wildcards. `ServerEndpoint.Listen` brackets IPv6 addresses. The configuration guide describes SSH’s all-or-none bind and endpoint-specific startup exceptions. |
| Defect review | 2026-10-07: plan/journal/gate-excludes-part-of-its-population.md (2026-08-23) defaulted endpoints, carried as a Scope gap; plan/journal/ipv6-address-built-by-concatenation.md (2026-08-10) ServerEndpoint.Listen bare-colon join, unfixed |
| Extra criteria | supported: an IPv6 listener binds with a bracketed address = test/parse/listener-ipv6-literal.ci |

## Description

Each of web, SSH, MCP, looking glass, telemetry, REST, gRPC and the plugin hub models its listen endpoints as a named YANG list. Each entry names a listener. SSH binds its entries together or releases them all. At startup, the looking glass can serve other endpoints when one has a TLS problem. At config parse time `CollectListeners` refuses two configured endpoints that share an `ip:port`, across services, and a dual-stack `::` endpoint beside an IPv4 endpoint on the same port, whose bind could never succeed (`dualStackPair`; a service registered with `RegisterListenerV6Only` binds `::` IPv6-only and is exempt). A plugin whose endpoints are not a `ze:listener` list, such as a container's published ports, adds them through `RegisterListenerContributor`, and an endpoint that covers a port range conflicts with any endpoint on a port inside it. It does not fill in YANG defaults, so an endpoint left at its default is compared only by `ze doctor` (`CollectListenersWithDefaults`), and `ServerEndpoint.Listen` brackets an IPv6 host when joining it to its port. <!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping listener --> <!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension listener --> <!-- source: internal/component/config/listener.go -- CollectListeners, ValidateListenerConflicts, CollectListenersWithDefaults, RegisterListenerContributor, portsOverlap --> <!-- source: internal/component/doctor/checks_listener.go -- CollectListenersWithDefaults caller --> <!-- source: internal/component/config/loader_extract.go -- ServerEndpoint.Listen -->
