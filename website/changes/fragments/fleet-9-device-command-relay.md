---
spec: fleet-9-device-command-relay
topic: Fleet
feature: fleet-management
pages: docs/architecture/api/commands.md, docs/features/fleet-management.md, docs/guide/audit.md, docs/guide/authorization.md, docs/guide/command-reference.md, docs/guide/fleet-config.md, docs/guide/monitoring.md
compare: none: no comparison page or comparison data file was changed by this spec
checked: website/compare/bgp/api.md, website/compare/bgp/projects.md, website/compare/nos.md, website/compare/nos/architecture.md, website/compare/nos/management.md, website/compare/nos/products.md, website/compare/nos/security.md, website/faq/faq.md, website/project/index.md, website/quality/quality.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fleet-management/index.md
---

## Before

A managed Ze device behind address translation or restrictive firewall rules could fetch configuration updates and send inventory, health, and metric reports over its outbound TLS session to its hub, but operators on the hub could not run operational commands, inspect command help, complete command lines, or stream live monitors onto connected devices. Managed devices silently dropped unknown hub requests, `show fleet devices` and `show fleet device` carried no command-relay grant state, and no hub alarm flagged relay-capable devices running without a grant. Command completion also stopped after a path value typed before a child action word, panics in built-in or streamed command handlers stopped the daemon, and refused command attempts before dispatch emitted no per-command audit record.

## After

Hub operators can now execute read-only (`run`), operational (`operate`), help (`help`), label-targeted group-read (`label <k=v> run`), and live streaming (`monitor fleet command device <name> run`) commands against connected managed devices over their existing managed TLS sessions across CLI, SSH, web, REST, gRPC, and MCP. On each device, `bus hub client <name> relay-profile <profile>` (including built-in `read-only` and `admin`) grants and bounds what the hub may execute without changing local operator access; invalid names refuse commit/reload/validate while `ze start` keeps the configuration channel up and raises `doctor-managed-relay-profile-invalid`. Devices run up to four concurrent relayed operations (`64` across the hub), enforcing `4 MiB` response output limits (`1 MiB` per wire line), `5-minute` execution deadlines, `10-second` monitor consumer stall timeouts, and `2-second` on-request Tab/`?` completion timeouts, while `relay-held` tracks cancelled commands whose handlers have not yet returned. Devices block nested relays, interactive sessions, per-user config artifact workspaces, `| save`, `request fleet disable`, hub-link `update/delete data key`, and full store restores over the relay, and both hub and device record `command.relay` entries in the fleet and local audit logs without logging inner command arguments (capping pre-relay hub refusals at `24` per account per hour with counted summary entries). `show fleet devices` and `show fleet device` publish `relay-grant` and `relay-profile`, and `relay-not-granted` alerts on relay-capable devices lacking a usable grant. Across the daemon, Tab completion now continues past path values (with browser inputs capped at `1,024` bytes), panics in built-in handlers and stream edges are recovered into `recovered` crash reports without terminating the daemon, and `show fleet audit` shows hub-wide entries lacking a device name to callers authorized across every device.

## Corrects

none

## Exposure

Relayed commands evaluate both hub-side per-device visibility and class projections (`read`, `operate`, `console` in the `edit` policy section, failing closed without a local scope authorizer) and device-side `relay-profile` enforcement bound to the internal `fleet-relay` identity (never delegating relay authority to RADIUS or TACACS+, never deriving privilege from the hub actor string, and refusing `request fleet disable`, hub-link keys, and full store restores); stream monitors also reject missing caller authorizers when authorization is enabled.

## Upstream

none

## Asked by

none
