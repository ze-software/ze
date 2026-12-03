---
spec: single-owner-lifecycle-1-plugin-process
topic: Plugins
feature: plugins
found-by: review
---

## Before

When a plugin exited without being restarted automatically (`failure-policy: ignore`, no declared policy, `respawn false`, or a restart refused before spawning a replacement), Ze left its dead process in the active slot along with its commands, address families, pipe aliases, and answer shapes. Calling its commands failed against a closed connection, config reloads touching its roots failed verification against that dead connection, and `ze signal reload` left configured down plugins stopped.

While a per-peer BGP OPEN policy plugin (such as `bgp-role`) was retired, failed a restart, exceeded its respawn limit, or was mid-restart, Ze stopped advertising its per-peer capability in outgoing OPEN messages and accepted incoming peer OPENs without running the policy check (RFC 9234 Sections 4.1 and 4.2).

Runtime RPC callers (`validate-open`, `filter-update`, `resolver-cache-clear`, `source-policy`, NLRI encode/decode, runtime inspection, and drift checks) could dispatch to a restarting plugin before its five-stage handshake reached running. Unsubscribing an in-process engine-event handler during a dispatch still allowed that handler to run once more from the in-flight snapshot. A plugin with `failure-policy: restart` that exited after `SIGTERM` arrived and before the stop drain began could still be respawned and torn down again, while reloads could still enter after the stop drain began. A forked external or separate-process plugin whose program exited immediately before TLS connect-back held startup or restart for the full connect-back timeout (30 s by default).

## After

When a plugin generation exits with no successor while the daemon is running, Ze retires its slot, commands, address families, pipe aliases, answer shapes, and loaded mark through the shared release path, then records why it stopped so `ze doctor` reports `doctor-plugin-stopped` with `ze request plugin restart <name>` as the fix. Calling the retired plugin's commands answers unknown command instead of failing on a dead connection.

When a configured plugin holding per-peer OPEN policy (such as `bgp-role`) goes down or is restarting, Ze keeps its per-peer capability declarations injected so outgoing OPEN messages still carry the capability (RFC 9234 Section 4.1), rejects incoming OPENs for matching peers fail-closed with Role Mismatch (NOTIFICATION code 2, subcode 11, RFC 9234 Section 4.2), and notes in `ze doctor` that peers configured with that plugin's OPEN policy are refused until it runs again. Both the kept declarations and the refusal clear automatically once a replacement reaches running or an accepted config reload removes the plugin; a rejected reload preserves them.

Every config reload (with or without a config difference) now restarts configured down plugins not removed by the candidate in dependency order before verifying and applying changes, while preserving boot-dropped optional-only plugins until needed and never lifting a respawn-limit disable (only `ze request plugin restart <name>` lifts that disable). If a down plugin cannot start or still owes predecessor cleanup, the reload is refused whole with nothing applied and names the plugin and restart command.

Runtime RPC callers now select only plugins that have reached the running stage. Engine-event unsubscribe marks subscriptions retired immediately without blocking so an in-progress dispatch skips them before invocation, and in-process subscribers guard their own torn-down state under their locks. Once a daemon stop signal arrives, Ze refuses crash-triggered and operator respawns immediately and skips mid-stop retirement so closing sessions keep their capabilities until teardown; already-admitted reloads still finish during the config fence, and once the stop drain begins Ze refuses new reloads and startup phases. Forked plugins that exit before TLS connect-back now fail immediately naming their exit status and surface that status in `ze doctor`.

## Corrects

none

## Exposure

Routers with eBGP peers configured with a BGP Role (or another per-peer OPEN-policy plugin) were exposed to accepting an incoming OPEN without Role validation during any window in which the policy plugin was down, past its respawn limit, or restarting. Peers without a configured BGP Role, and routers whose policy plugin remained running without restart, were not exposed.

## Upstream

none

## Asked by

none
