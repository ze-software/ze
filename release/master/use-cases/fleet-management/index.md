# Fleet configuration management

Manage a fleet of Ze routers from a central Ze hub over authenticated TLS connections: enroll devices against the hub's CA, push live configuration edits with zero daemon restart, prevent accidental out-of-band drift while managed, and resolve emergency local edits through audited adopt or revert workflows.

## Role and topology

```text
                    Central Ze Hub (10.0.0.1:1791, TLS)
                    stores client-edge-01.conf, client-edge-02.conf
                          /                              \
       TLS + per-client secret                    TLS + per-client secret
                        /                                  \
                 edge-01 (managed)                   edge-02 (managed)
                 local edits frozen                  local edits frozen
                 boots from cache if hub down        boots from cache if hub down
```

## Hub configuration

The hub exposes a dedicated `server` listener for managed clients on a separate port from its local plugin listener. Every secret must be at least 32 characters (based on `docs/guide/fleet-config.md`):
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- server and client blocks of the hub -->
<!-- source: internal/component/config/loader_extract.go -- minTokenLength, extractHubServerConfig -->

```ze
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 1790;
            secret "local-plugin-secret-of-32-characters";
        }
        server central {
            ip 0.0.0.0;
            port 1791;
            secret "remote-plugin-secret-of-32-character";
            client edge-01 { secret "edge-01-secret-of-at-least-32-chars"; }
            client edge-02 { secret "edge-02-secret-of-at-least-32-chars"; }
        }
    }
}
```

## Managed client configuration (stored on the hub)

Save each device's full configuration on the hub as `client-<name>.conf` (for example `client-edge-01.conf`). Keep the `client edge-01` block inside the pushed config so the device stays bound to the hub after applying updates:
<!-- source: internal/component/managed/hub/managed.go -- ManagedConfigService.HandleConfigFetch -->
<!-- source: internal/component/config/loader_extract.go -- extractHubClientConfig -->

```ze
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 1790;
            secret "local-secret-of-at-least-32-characters";
        }
        client edge-01 {
            address 10.0.0.1;
            port 1791;
            secret "edge-01-secret-of-at-least-32-chars";
            source-address auto;
        }
    }
}
```

## Enrollment and live rollout workflow

1. Export the hub's local CA certificate and import the client configuration on the running hub:
<!-- source: internal/component/pki/show.go -- handleShowPKILocalCAPEM -->
<!-- source: internal/component/config/storage/cli/main.go -- importConfigsThroughDaemon -->

```bash
ze show pki local-ca pem > hub-root.pem
ze data import client-edge-01.conf
```

2. Provision and start the managed device (pass `--hub-trust-first-use` for initial lab setup, and add `--system-name-server "192.0.2.53 source-address auto"` when the hub is written as a hostname because Ze never reads `/etc/resolv.conf`):
<!-- source: cmd/ze/ze_core_start.go -- cmdStartManaged, readManagedBootstrap -->
<!-- source: internal/plugins/init/main.go -- managedInitFromFlags -->
<!-- source: internal/component/managed/tls.go -- clientTLSConfig, FirstUseTLSConfig -->

```bash
ze init --managed --hub-ca hub-root.pem
ze start
```

3. Edit and push live configuration changes from the hub without restarting the remote daemon:

```bash
ze config edit client-edge-01.conf
# or re-import an updated file:
ze data import client-edge-01.conf
```

Committing on the hub sends `config-changed` over TLS to `edge-01`, which validates and applies the new running configuration immediately. If the hub is unreachable at boot, the managed device boots from its last cached configuration.
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedServer.NotifyConfigChanged -->
<!-- source: internal/component/managed/client.go -- RunManagedClient, handleConfigChangedRequest -->
<!-- source: cmd/ze/hub/managed.go -- applyManagedPush -->
<!-- source: cmd/ze/ze_core_start.go -- cacheFirstConfig -->

## Emergency local edits and divergence resolution

While a device is managed, its own configuration is frozen: local commits and rollbacks are refused, and so are an import or a restore that would replace it. Restoring a whole store and importing a configuration name the store does not hold yet are not refused; the [fleet configuration guide](../../guides/fleet-config/) lists every exception. During an incident where the hub cannot be reached, an operator can unfreeze the device locally, make an emergency change, and reconnect later:
<!-- source: internal/component/config/storage/freeze.go -- refuseFrozenConfigLocked -->
<!-- source: internal/component/config/storage/import_config.go -- ImportConfig -->
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- cmdRestoreFullThrough -->
<!-- source: internal/component/managed/cmd_fleet.go -- handleFleetDisable, handleFleetEnable -->

```bash
# On edge-01: leave managed mode to unfreeze local edits, then rejoin when ready
ze request fleet disable
# ... emergency local edit ...
ze request fleet enable
```

When `edge-01` reconnects with a different active hash, the hub holds automatic pushes and records the divergence for explicit resolution:
<!-- source: internal/component/managed/baseline.go -- Diverged -->
<!-- source: internal/component/managed/client.go -- uploadHeld -->
<!-- source: internal/component/managed/hub/managed_held.go -- ManagedServer.handleConfigHeld -->

```bash
# On the hub: inspect the masked diff and device/hub versions
ze show fleet divergence list
ze cli -c "show fleet divergence | limit name edge-01"

# Either adopt the device's emergency edit into the hub's authoritative copy:
ze update fleet divergence name edge-01 adopt version <device-version>

# Or revert the device back to the hub's authoritative copy:
ze request fleet divergence name edge-01 revert version <device-version> hub-version <hub-version>
```

Both `adopt` and `revert` are hash-pinned against concurrent edits and recorded in `show audit`.
<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceAdopt, handleDivergenceRevert -->

## Verification commands

```text
ze cli -c "show fleet | status"
ze show fleet divergence list
ze cli -c "show fleet divergence | limit name edge-01"
ze config history client-edge-01.conf
ze doctor
```

## Lab evidence

- **Managed fleet functional suite (`test/managed/`):** `./le test functional managed`
- Key scenarios include `client-first-boot.ci`, `client-cached-boot-hub-down.ci`, `fleet-config-change-live.ci`, `fleet-freeze-refuses-commit.ci`, `fleet-divergence-adopt.ci`, `fleet-divergence-revert.ci`, `fleet-divergence-scope.ci`, `fleet-status.ci`, and `data-restore-client-live.ci`.

## Current limits

- **Full per-device files (no templates or canary waves):** Each managed client has its own complete `client-<name>.conf`; Ze does not render config templates or run staged canary rollouts across groups.
- **1 MiB divergence upload cap:** Configurations larger than 1 MiB are not uploaded automatically on divergence and must be reconciled manually via `ze data cat` and `ze data import`.
- **Running hub required for adopt/revert:** Divergence resolution commands require a running hub so audit records are always written.
- **Keep the client block in pushed configs:** Pushing a configuration that omits `bus { hub { client <name> { ... } } }` disconnects the device from future hub updates.
<!-- source: pkg/fleet/envelope.go -- HeldConfigMax -->
<!-- source: internal/component/managed/cmd_divergence_show.go -- readDivergenceList -->

## Related guides

- [Fleet management](../../features/fleet-management/)
- [Fleet configuration guide](../../guides/fleet-config/)
- [Audit log guide](../../guides/audit/)
