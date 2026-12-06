---
spec: exabgp-bridge-show-neighbor
topic: ExaBGP Migration
feature: exabgp-compatibility
---

## Before

Migrated ExaBGP scripts calling `show neighbor` (API 4) or `peer [<selector>] show` (API 6) through the `ze exabgp plugin` bus endpoint wrapper received an `error` refusal because neighbor inspection was untranslated. In addition, an external script restricted by `bus { endpoint <name> { send { to [ ... ]; } } }` calling `status` (`show bgp peer * detail`) received all configured peers instead of only the peers within its bus grant.

## After

ExaBGP scripts running as bus endpoints through `ze exabgp plugin` can now inspect their authorized BGP peers with API 4 `show neighbor [<ip>] [summary|extensive|configuration] [json]` (ExaBGP 5.0.15 profile) and API 6 `peer [<selector>] show [summary|extensive|configuration]` (ExaBGP 6.0 JSON array, including `DISABLED` vs `IDLE`, session message and validated prefix counts, and authorized configured-only static peers). Both `show bgp peer <sel> detail` and `show bgp peer <sel> detail | session-facts` enforce canonical per-peer bus authorization for plugin senders while omitting authentication secrets, and standalone stdin/stdout mode continues to refuse neighbor inspection by name with the bus-endpoint fix.

## Corrects

none

## Exposure

External plugin endpoints (including migrated ExaBGP scripts) configured with a narrowed `bus { endpoint <name> { send { to [ ... ]; } } }` target list were previously able to read all live peers through `show bgp peer * detail` (used by `status`). Unrestricted bus endpoints and authenticated operator CLI/API callers were unaffected. Both `show bgp peer <sel> detail` and `show bgp peer <sel> detail | session-facts` now enforce canonical per-peer bus authorization for plugin senders and refuse unidentified senders fail-closed.

## Upstream

none

## Asked by

none
