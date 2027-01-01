# Managed Configuration

**Status:** Implemented. The client half (outbound connection, fetch, cache, reconnect) and the
hub-serving half are both wired. The hub serves managed clients through a dedicated managed-config
TLS listener that reuses the shared auth + MuxConn primitives (see "Architecture" below).
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedServer (dedicated listener + serving loop) -->
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer (wires ManagedServer from hub config) -->

**Purpose:** Centralised configuration over TLS, with a local persistent cache for partition resilience.

---

## Design decisions

These decisions describe the approved designs for managed listener reload and post-release fleet web editing.

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload: the next handshake presents the certificate the configuration names, the listener keeps its socket and no session is closed, as the web and looking glass listeners do. The certificate stays in the configuration's `pki` block. In Thomas's words (voice-transcribed): "Keep the certificate in the configuration." and "In that case on commit we can perform the certificate change on the listener." | Keeping a changed managed certificate until the next restart; refusing a reload because it changes the managed certificate; rebinding the managed listener or closing its sessions to change its certificate; keeping the managed certificate anywhere but the configuration's `pki` block | plan/release/features/spec-fleet-1-device-registry.md | 2026-11-23 |
| Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”. An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline, through the post-release fleet web surface. | Requiring first contact or a pre-existing file for that web operation, or letting a fleet device editor write the hub configuration | plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md | 2026-11-25 |

---

## Vision

A managed client's config contains everything: BGP sessions, plugin settings, AND the hub connection info. The `bus { hub { client <name> { address; port; secret } } }` block declares who the client is and where its hub lives (client blocks use `address` for the remote address). After the first boot (provisioned via `ze init`), the cached config is self-describing -- `ze start` reads it and knows everything.

Every ze instance has at least one `server` block for local plugins and SSH. The hub infrastructure is universal -- managed config is just one more use of it.

---

## Hub Block Design

### Unified Named Blocks

All hub configuration uses explicit `server` and `client` keywords under `bus { hub { } }`:

| Keyword | Direction | Has `ip`/`address`+`port` | Purpose |
|---------|-----------|------------------------|---------|
| `server <name>` | Accepts connections | `ip`+`port` (listen address) | Local plugins, SSH editor, remote managed clients |
| `client <name>` (under `server`) | N/A | N/A | Declares an accepted remote client with its secret |
| `client <name>` (at hub level) | Connects outbound | `address`+`port` (remote address) | Fetch config from a remote hub |

### Examples

**Standalone instance** (local plugins only):

```
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 1790;
            secret "local-secret-...";
        }
    }
}
```

**Central hub** (serves local plugins AND remote managed clients):

```
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 1790;
            secret "local-plugin-secret-...";
        }
        server central {
            ip 0.0.0.0;
            port 1791;
            secret "remote-plugin-secret-...";
            client edge-01 { secret "..."; }
            client edge-02 { secret "..."; }
        }
    }
}
```

**Managed client** (local plugins + remote config):

```
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 1790;
            secret "local-secret-...";
        }
        client edge-01 {
            address 10.0.0.1;
            port 1791;
            secret "...";
            source-address auto;
        }
    }
}
```

### Key Rules

- Every ze instance has at least one `server` block (for local plugins and SSH)
- A `server` block listens; a hub-level `client` block connects outbound
- `client` blocks nested under `server` declare accepted remote clients (with per-client secrets)
- Hub-level `client` blocks declare outbound connections to remote hubs
- A `server` block uses `ip`+`port` for listening; a `client` block uses `address`+`port` for connecting
- Multiple `server` blocks allowed (different secrets for different plugin groups)
- The plugin acceptor binds the FIRST `server` block and nothing else. The managed listener binds every block that declares `client` entries. One address cannot carry both, so the block that serves managed clients needs its own port. The acceptor takes the address first. The managed listener is then skipped with an Error log. Every managed client that dials it is refused by an acceptor which routes only to a plugin waiter. `ze doctor` reports the collision under `doctor-hub-managed-collision`
- The client name in `client edge-01 { }` IS the client's identity

<!-- source: internal/component/plugin/acceptor.go -- hubAcceptorServer -->
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer -->
<!-- source: internal/component/plugin/doctor/check_managed_listener.go -- diagnoseManagedListener -->

---

## Architecture

### Dedicated managed listener (reuses auth + transport)

The hub already provides the auth and transport primitives:
- Per-client token authentication (`#0 auth {"token":"...","name":"..."}`) via `AuthenticateWithLookup`
- MuxConn multiplexed RPCs (`#id verb [json]\n`)
<!-- source: internal/component/plugin/ipc/tls.go -- AuthenticateWithLookup, StartListeners -->
<!-- source: pkg/plugin/rpc/ -- MuxConn -->

Managed clients do NOT flow through the plugin `PluginAcceptor`: that acceptor routes an
authenticated connection to an `ExpectPlugin(name)` waiter, and only engine-spawned plugin
processes register as waiters, so a managed client (which connects inbound at any time, with no
waiter) would be dropped. Instead the hub runs a **dedicated managed-config TLS listener** bound
to each `server` block that declares `client` entries. It reuses `AuthenticateWithLookup` (per-
client secret) and MuxConn, so no new auth or wire protocol is introduced.
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedServer -->

Managed configuration adds:
- Per-client secrets in `server` blocks (instead of one shared secret)
- `config-fetch` and `config-changed` RPCs answered by the managed listener
- Client configs stored as entries in the hub's live tree

The daemon retains the managed server and calls its synchronous `Stop` before
returning its borrowed store. The outbound client also has a cancel-and-join
owner. Shutdown waits for `CheckManaged` and `CommitOver` callbacks already using
storage, including candidate writes before reload admission. A pending full-store
restore cannot replace the store while these managed operations still use it.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: internal/component/managed/hub/managed_serve.go -- Stop -->
<!-- source: internal/component/managed/client.go -- RunManagedClient -->

### Device registry

The managed server keeps one record per device name across its serving
blocks. An authenticated session supplies its start time and source address.
The hub records the end of the session and the latest config fetch and
acknowledgement. The `show fleet devices` table and the
`show fleet device | limit name <name>` document join these facts with the current
client declaration, including a declared device before its first connection.
Removing a declaration before the device has any history drops its row.
Devices with retained history remain available by name. Removing or restoring
a declaration preserves unreadable record bytes until an authenticated event
replaces them.
<!-- source: internal/component/managed/hub/managed_registry.go -- ManagedDevice, ManagedDeviceRecord, ManagedRegistrySnapshot -->

The current hub version is the hash of the configuration file the hub serves
that device. The first registry read computes it, and the storage observer
invalidates only the changed client's hash. The reader hashes outside the
session lock. The device table lists the held-record keys once to determine
which devices have diverged. A named detail reads only that device's
configuration and held key. A held key counts even when its contents cannot
be decoded. Name completion reads the sorted names from memory.
<!-- source: internal/component/managed/hub/managed_registry_versions.go -- registrySnapshot, registryDevice, currentConfigVersion, MarkManagedConfigChanged -->
<!-- source: internal/component/managed/hub/managed_registry.go -- ManagedDeviceNames -->
<!-- source: internal/component/managed/hub/managed_held.go -- HeldClients -->
<!-- source: internal/component/managed/cmd_devices.go -- rowForDevice, deviceConfigState -->

The record also keeps what the device last stated of the command relay
(`ManagedRelayState`). The state survives a disconnect and a restart of the hub:

| State | The device |
|-------|------------|
| Unknown | has not fetched since the hub keeps this state |
| `unsupported` | fetched and stated nothing, or stated something this hub cannot read. The hub logs the second case when the state changes |
| `not-granted` | can run commands for its hub, and lets it run none |
| `granted` | names the profile that limits the commands of the hub |

A `config-fetch` without `relay` sets `unsupported`. A `ping` without it changes
nothing. `show fleet devices` and `show fleet device` answer the state in
`relay-grant` (`granted`, `not-granted` or `not-known`) and `relay-profile` (the
name, `none` or `not-known`). Both read `not-known` for the unknown and the
unsupported state. The state only informs: the device judges each command by its
own grant.
<!-- source: internal/component/managed/hub/managed_relay_state.go -- ManagedRelayState, relayStateOf, recordRelayState -->
<!-- source: internal/component/managed/cmd_devices.go -- relayColumns -->
<!-- test: internal/component/managed/cmd_devices_test.go TestShowFleetDevicesRelayGrant -->

Each `ManagedDeviceRecord` also holds optional pointers to immutable
`ManagedInventorySnapshot` and `ManagedHealthSnapshot` values, each pairing a
validated report with the hub's UTC receipt timestamp. Both snapshots survive
disconnect and hub restart, remain absent (`nil`) for older records or devices
that have never reported, and are deep-cloned on snapshot so callers cannot
mutate live or writer-retained state. Three read-only commands expose them on
every command surface: `show fleet device inventory`, `show fleet
device health`, and `show fleet health`.
Each of the two per-device commands answers a list with one row for each device
the caller may read, the devices and the order of `show fleet devices`, and
marks a device the hub only remembers `removed`. `| limit name <name>` narrows
that list to one row. A device the caller may not read is left out of the list, and is
refused as unknown when it is named. A registry that cannot be read is refused,
never answered as an empty list. When the cause is the stored configuration of
a device the caller may not read, the refusal leaves the cause out, because it
names that device. The hub logs it and raises
`doctor-managed-device-config-unreadable`, once for each device in ten minutes.
Both per-device commands
report explicit `reported` and `status` fields alongside `connected` and
`received-at`: `show fleet device inventory` sets `status` to
`reported` or `not-reported`, whereas `show fleet device health`
sets `status` to `not-reported`, `healthy`, `degraded`, or `down`. The estate
summary classifies each
declared device once into `healthy`, `degraded`, `down`, or `unreported`,
retains a disconnected device's last reported health with `connected` set to
false, and lists degraded or down devices in name order.
<!-- source: internal/component/managed/hub/managed_registry.go -- ManagedInventorySnapshot, ManagedHealthSnapshot, recordInventoryReport, recordHealthReport -->
<!-- source: internal/component/managed/cmd_reports.go -- selectFleetDevices, handleFleetDeviceInventory, handleFleetDeviceHealth, handleFleetHealth -->
<!-- source: internal/component/managed/cmd_devices.go -- registryReadRefusal -->
<!-- source: internal/component/managed/hub/managed_doctor.go -- deviceConfigUnreadable -->
<!-- source: internal/component/managed/cmd_devices.go -- readableFleetDevices, fleetDeviceLimit -->

### Roles

| Role | Config | Description |
|------|--------|-------------|
| Hub (serves config) | `server central { client edge-01 { secret } }` | Accepts managed clients, serves their configs |
| Managed client (provisioning) | `ze init --managed` with the hub address, the client's secret and how to trust the hub | One-time setup, stored in the tree |
| Managed client (running) | `client edge-01 { address; port; secret }` in cached config | Connects to hub, fetches config |
| Standalone | Only `server local { }` blocks, no hub-level `client` | Local plugins, no remote hub |

`ze init --managed` provisions identity and hub connection information in the
tree: the instance name, the hub address, the client's secret, and how the
first start authenticates the hub (below). `ze start` reads that store and
connects when managed mode is enabled. After the first fetch, the cached
config carries its own `client` block. CLI flags (`--server`, `--name`,
`--token`) can override these values for troubleshooting.

| What `ze init --managed` takes | How | Store key |
|-------------------------------|-----|-----------|
| Instance name | prompt, line 5 | `meta/instance/name` |
| Hub address, `host:port` | prompt, line 6 | `meta/managed/hub/address` |
| The client's secret, 32 characters or more | prompt, line 7 | `meta/managed/hub/token` |
| The hub's certificate authority root | `--hub-ca <file>`, a PEM file | `meta/managed/hub/ca` |
| Trust on first use | `--hub-trust-first-use` | `meta/managed/hub/trust` = `first-use` |
| First-start DNS server IP(s) | `--system-name-server` or `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` | `meta/managed/hub/dns-server` |

The hub address and the secret may be left empty: nothing is stored, and the
first start names them with `--server` and `--token`. `--hub-ca` and
`--hub-trust-first-use` need `--managed` and exclude each other. `ze init`
refuses an address that is not `host:port`, a secret shorter than a hub
accepts, a `--hub-ca` file that is not exactly one PEM certificate of a
certificate authority, a `--system-name-server` value written as a hostname
rather than an IP address, and a managed hub written as a hostname (anything
other than an IP literal or `localhost`) when no first-start DNS server is
supplied, showing both ways out before storing anything.

On first start (before any configuration is cached), `ze start` resolves the
first-start DNS server strictly as `--system-name-server` (CLI) >
`ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` (env) >
`meta/managed/hub/dns-server` (store). If the hub address is a hostname and no
DNS server is available (such as on a legacy provisioned device), `ze start`
refuses before dialing and names the `--system-name-server` command to run. The
temporary DNS client is installed only for `fetchInitialConfig`, the wait of a
first start included, and cleared
before the daemon starts, so the first-start DNS server is never queried again
once the fetched configuration takes over.
<!-- source: internal/plugins/init/main.go -- managedInitFromFlags, resolveInitSystemNameServer, runInitPublishedProfile -->
<!-- source: cmd/ze/ze_core_start.go -- resolveFirstStartDNSSpec, checkFirstStartDNS, installFirstStartDNS, fetchInitialConfig -->
<!-- source: pkg/zefs/keys.go -- KeyManagedHubAddress, KeyManagedHubToken, KeyManagedHubCA, KeyManagedHubTrust, KeyManagedFirstStartDNS -->

### Per-Client Secrets

The hub accepts up to 4,096 distinct client names across its server blocks.
An operator can label a client under `bus hub server <block> client <name>`.
Blocks that declare the same client must give it the same labels. The hub
checks the label sets independently of each listener's authentication token.
<!-- source: internal/component/config/loader_extract.go -- ExtractHubConfig, readManagedClientLabels -->

At `#0 auth`, the hub looks up the token against the `client` entries nested under the `server` block whose listener accepted the connection. A client cannot use another client's token, and a client is admitted only on the address of the block that declares it: on any other managed listener it is an unknown name, whatever token it sends. A client that must be reachable through two blocks is declared under both.
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedListener, handleConn -->

| Server config | Client config | Effect |
|--------------|--------------|--------|
| `server central { client edge-01 { secret "abc"; } }` | `client edge-01 { secret "abc"; }` | Match, accepted |
| `server central { client edge-01 { secret "abc"; } }` | `client edge-01 { secret "xyz"; }` | Mismatch, rejected |
| No `client edge-01` in any server | Any | Rejected: unknown client |
| `server central { client edge-01 { secret "abc"; } }`, and the client dials `server other` | `client edge-01 { secret "abc"; }` | Rejected: unknown client on that listener |

The managed listener authenticates with the per-client secrets alone and no
shared secret, so a name with no `client` entry has no expected token.
`AuthenticateWithLookup` refuses an empty expected token whatever the client
sends: an empty token would otherwise compare equal to it, and any name would
connect. Every refusal is logged at WARN under `doctor-managed-client-rejected`
and recorded for doctor (below) under the claimed name, never with the token.
<!-- source: internal/component/plugin/ipc/tls.go -- AuthenticateWithLookup -->
<!-- source: internal/component/managed/hub/managed_doctor.go -- authRefused -->

### Device connections and configuration history

A hub keeps one registry entry for each declared client name, including a
device that has never connected. Each entry admits one session. A duplicate
connection leaves the first session and its connection time intact. A
successful admission records the client address without its TCP port. A
disconnect records when that session ended. A reconnect preserves the time
of the first connection and records the start of the new session.
<!-- source: internal/component/managed/hub/managed_registry.go -- ManagedDeviceRecord, admitOnListener, disconnectDevice -->
<!-- source: internal/component/managed/hub/managed_serve.go -- NewManagedServer, handleConn -->

Each fetch records the version the device named and whether the hub served
configuration, answered that the device is current, or encountered a read
error. Each acknowledgement records its version and outcome. The hub
records a holding acknowledgement when it has a copy of the version the
device runs. It records a refusal when that copy is missing.

The hub also keeps the version the device last said it runs
(`running-version`). A fetch sets it to the version the device presented, and
an acknowledgement sets it only when the device applied the configuration. A
refused or a holding acknowledgement leaves it, because the device then still
runs what it ran. The version of the last fetch (`device-version`) cannot stand
for it: a device fetches before it applies, and does not fetch again after. The
hub stores the value in the device record, so a restart keeps it. It learns of
an edit made on the device from the next fetch. A record saved before this
value existed has none until the device fetches, which it does each time it
connects.
<!-- source: internal/component/managed/hub/managed_registry.go -- recordFetch, recordAck -->
<!-- source: internal/component/managed/hub/managed_registry_test.go -- TestRegistryRunningVersionFollowsTheDevice -->
<!-- source: internal/component/managed/hub/managed_serve.go -- handleRequest, handleConfigAck, holdShownFromCopy -->

### What doctor reads from the managed listener

`startManagedServer` hands the managed server the plugin acceptor's address
(`ManagedServerConfig.Acceptor`, the first `server` block). The server
publishes its record after `Start` attempts its configured addresses, and
`Stop` withdraws it. Doctor reads the record through `ManagedRuntimeHealth`.
A startup failure that prevents publication remains visible with its cause.
When a configuration drops a client, its last named rejection clears.
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer -->
<!-- source: internal/component/managed/hub/managed_doctor.go -- ManagedRuntimeHealth, managedDoctorState, notifyDropped, appendChainHealth, appendAuditHealth -->
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedListenerUnbound, checkManagedClientRejected, checkManagedHistoryCheckpoint, checkManagedHistoryCapacity, checkManagedHistoryCorrupt, checkManagedChainDrift, checkManagedChainUnreadable, checkManagedAuditWrite, checkManagedAuditDropped, checkManagedAuditCorrupt -->

| Event | Recorded as | Doctor code |
|-------|-------------|-------------|
| Managed server startup fails before publishing the registry | the startup error and its repair | `doctor-managed-server-unavailable` (error) |
| A listen address that does not bind, other than the acceptor's own | the address and the socket or certificate error with its repair | `doctor-managed-listener-unbound` (error) |
| A listen address the plugin acceptor already holds | not recorded; logged at ERROR, and the local `hub-managed-listener` check reports it from the config | `doctor-hub-managed-collision` |
| A second session under a name already connected | that client's last refusal | `doctor-managed-client-rejected` (warning) |
| A `config-ack` with an error | that client's last refusal, cleared by the next successful ack | `doctor-managed-client-rejected` (warning) |
| A client line exceeding `managedReadMax` (`ManagedRejectOversize`) | connection closed; recorded as that client's last refusal | `doctor-managed-client-rejected` (warning) |
| A configured name with a token that is not its secret | that client's last refusal | `doctor-managed-client-rejected` (warning) |
| A name with no `client` entry | the 16 most recent such names, the oldest forgotten first | `doctor-managed-client-rejected` (warning) |
| A remote address whose TLS handshake ends with one of the six certificate-rejection alerts | up to 16 remote addresses (without port) kept for one hour, with count, first/last times, presented certificate, devices last seen from that address, and a forgotten-count row; cleared when an authenticated session opens from that address | `doctor-managed-certificate-refused` (warning) |
| Any other connection that ends before naming a client (non-certificate fatal TLS alerts, TLS version/cipher mismatch, plain TCP close, non-TLS bytes, timeout, malformed first line) | up to 16 remote addresses apart from the certificate-refused class, kept for one hour, with count, first/last times, error, and a forgotten-count row; cleared on authentication | `doctor-managed-client-rejected` (warning) |
| All 32 unauthenticated handshake slots occupied at once (`managedMaxHandshakes`) | saturation time, count, and the remote addresses holding slots | `doctor-managed-handshake-saturated` (warning) |
| A device history write failure under `meta/fleet/device/<name>/record` (or failed removal of a foreign key) | per-device failure with key and store error, cleared by the next successful write or removal | `doctor-managed-device-record-unwritable` (error) |
| A stored device record that fails read or strict JSON decode at startup | per-device failure with key and decode error, cleared when a new event replaces it or `ze data rm` deletes it | `doctor-managed-device-record-unreadable` (error) |
| A hub metric history checkpoint or deletion-intent flush fails | failure timestamp, error detail, and age since the last successful checkpoint; dirty samples stay in memory for retry | `doctor-managed-history-checkpoint-failed` (error) |
| Hub metric history shortens retention oldest-first under per-device or hub-wide byte caps | used bytes, configured budgets, and shortened effective retention while recent samples and latest observations remain kept | `doctor-managed-history-capacity-pressure` (warning) |
| A persisted fleet metric history latest record or compressed shard fails startup validation | per-device failure with key and decode error; healthy shards stay readable and the next valid sample report replaces it | `doctor-managed-history-corrupt` (warning) |
| A client's SHA-1 configuration hash chain fails to converge after both diff resync and full replay (non-verify failure) | per-client drift entry (`ManagedChainDoctorEntry`) with UTC failure time, client and expected chain hashes, and bounded failure reason; cleared when chains agree again or the client holds | `doctor-managed-chain-drift` (warning) |
| A persisted hub chain key (`meta/managed/client/<name>/chain`) fails read, strict JSON decode, or write | per-client unreadable entry (`ManagedChainUnreadableEntry`) naming the key and error; never treated as absent and healed on the next confirmed full replay | `doctor-managed-chain-unreadable` (warning) |
| A `config-changed` a connected client was not given (the notification could not be built, or the client did not accept it) | an event on the report bus naming the client and the cause | `doctor-managed-client-notify-dropped` |
| The configuration stored for a device cannot be read while a fleet command is answered | an event on the report bus naming the device and the cause, once for each device in ten minutes | `doctor-managed-device-config-unreadable` |
| A `config-fetch` answer that failed to send over a live managed connection | an event on the report bus naming the client and the transport error, with no secret | `doctor-managed-config-fetch-undelivered` |
| Hub fleet audit page or manifest persistence fails | failure count, timestamps, and error text. Previously published history remains readable until a later write succeeds | `doctor-managed-audit-write-failed` (error) |
| Hub fleet audit admission queue drops events under load, or a device reports an offline receipt outbox overflow gap | drop count or gap count, last timestamp, and affected device | `doctor-managed-audit-dropped` (warning) |
| Persisted hub fleet audit manifest or page keys fail startup read, size, or strict JSON decode | unreadable key count, timestamp, and last error. Healthy pages remain readable | `doctor-managed-audit-corrupt` (warning) |
<!-- source: internal/component/managed/hub/managed_serve.go -- noteConfigFetchDeliveryFailure -->
<!-- source: internal/component/managed/hub/doctor_codes.go -- CodeDoctorManagedConfigFetchUndelivered, CodeDoctorManagedAuditWriteFailed, CodeDoctorManagedAuditDropped, CodeDoctorManagedAuditCorrupt -->

### Config Storage (Hub Side)

Client configs are entries in the hub's live tree, keyed by client name at
`file/active/client-<name>.conf` (the
`client-` prefix avoids collision with the hub's own config file).
<!-- source: internal/component/managed/hub/managed_serve.go -- ClientConfigKey -->

The admin can edit these through a live SSH editor owned by the hub:
`ze config edit client-<name>.conf` beside a running hub connects to the hub's
own editor and names that file. The commit runs on the hub's store handle, with
no reload of the hub, records a new active version and fires the write observer
below, so the client is told. The file must exist first; an import or a restore
gives it its first version. The attached console, the web editor and the API
config sessions edit the hub's own configuration only.
<!-- source: internal/component/config/cli/cmd_edit.go -- runStoredEditor -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: internal/component/cli/editor_commit.go -- publishCommitted -->

The approved post-release fleet device Config tab adds a separate, authorized named-device editor. It can provision the first version or edit a later one before the device connects. It keeps each candidate scoped to its operator and declared target. The existing general web editor continues to edit the hub configuration.

The editor refuses the session when no serving block declares the client the
file is named for, and when the daemon serves no client at all, as the import,
the restore and the rollback do: the commit would record a version that no
client ever fetches. The refusal carries the reason and the fix of the import,
from the same producer. The hub reads the declared clients when the session
opens, so the answer is the one the data commands get. It does not ask whether
the client is connected. The hub may write the configuration of a declared
client at any time, and a client that is away fetches it when it connects.
This rule decides which files a hub writes. It does not decide which users may
open the editor.
<!-- source: cmd/ze/hub/session_factory.go -- undeclaredClientSessionRefusal -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- UnservedClientConfigRefusal, unservedClientRefusal -->
<!-- source: internal/component/managed/hub/managed_serve.go -- Serves -->

A running hub also takes a client config from a file: `ze data import
client-<name>.conf` beside it, or `update data config name client-<name>.conf
content <base64>` on any command surface, commits a new version through the
same store handle.
<!-- source: internal/component/config/storage/cli/main.go -- importConfigsThroughDaemon -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- handleDataConfigUpdate -->

Offline writers require the hub to be stopped because
the writable store handle holds an exclusive lifetime lock. Read-only
inspection remains available while the hub runs. `ze data rm` beside a running
hub sends its removal to the hub as `delete data key`, which removes
runtime-state keys only, so a client config (a configuration key) is still
removed with the hub stopped. A running hub also accepts `request data restore
path <file> config client <name>` when the selected configuration requires no
saved filter inputs. The RPC writes and promotes a version of
`client-<name>.conf` under the store guard, with no reload of the hub. The write
observer below pushes `config-changed`. It refuses a client that no serving
block names, because that key would be written and never served. When the
selected config requires saved IRR or firewall DNS records, the hub refuses
before staging. Config fetch transports only text, so it cannot reproduce the
selected policy on the client.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- restoreSelectedConfigFromSource -->

The hub's `Storage.SetWriteObserver` callback maps a written client-config key
back to the client's name and marks that client as owed `config-changed`,
without blocking the storage writer. A client fetches the updated configuration
after the notification or on its next connection.
<!-- source: internal/component/managed/hub/managed_serve.go -- Start -->
<!-- source: internal/component/config/storage/storage.go -- Storage -->

A change is never lost between the write and the push. The mark is held per
connected client until a notify worker takes it, so a burst of writes cannot
overflow anything, and several writes for one client before a worker reaches
it become one push. One worker pushes to a given client at a time: a client
that does not answer holds that one worker for the push timeout (10 seconds)
and never the pool, so every other client is still told at once.

A connected client that does not accept the notification is disconnected. It
would otherwise stay connected on its previous config with nothing left to
tell it. Closing the connection makes it reconnect under "Reconnect" below,
and a client fetches its config each time it connects. The event
`doctor-managed-client-notify-dropped` records that it happened. A client that
is not connected is owed nothing: it fetches when it connects.
<!-- source: internal/component/managed/hub/managed_serve.go -- NotifyConfigChanged, takePendingForWorkerWithTime, pushConfigChangedWithTime -->

The managed listener exposes Prometheus metrics: `ze_managed_clients_declared` (gauge),
`ze_managed_clients_connected` (gauge), `ze_managed_handshakes_pending` (gauge),
`ze_managed_config_fetch_total{result}`, `ze_managed_config_changed_pushed_total`,
`ze_managed_device_records_written_total{result}`, `ze_managed_config_held_total{result}`,
`ze_managed_chain_mismatches_total`, and `ze_managed_chain_resyncs_total{method,result}`.
<!-- source: internal/component/managed/hub/managed_serve.go -- NewManagedServer, metric registration -->

### Device history on the hub

On startup the hub loads the JSON records under `meta/fleet/device/<name>/record`.
It lists every recorded device offline until a new session authenticates.
A declaration with no recorded event appears in the registry without writing
a key. A device name must fit one store key segment. The hub rejects a slash,
a name equal to a single dot, or consecutive dots in a declared name.

Session, fetch and acknowledgement events update memory first. One writer
coalesces pending events by device and saves the latest facts. A clean stop
drains the final disconnections. The counter `ze_managed_device_records_written_total`
reports saves by result (`ok` or `failed`). An interrupted hub can lose events still
waiting for the writer. A failed write leaves the live facts visible with
`persisted` false and the next event retries it. Doctor names the device and
the store error. A stored record with unknown fields or an invalid value
stays visible with `unreadable` true until a new event replaces it. Both the
device list and the detail of one device carry `unreadable`, because the other
facts of such a device are empty as they are for one that never connected.

Deleting a device record with `ze data rm meta/fleet/device/<name>/record`
also clears the running hub's copy. An undeclared device disappears from
the list. A declared device keeps its labels and, while connected, its current
session time and source address. When the session ends those facts still show
that it connected. Its next event writes the new history.
Overwriting a record through a data command makes the hub restore its own
history. The hub removes a newly written key for an unknown device. Each
automatic correction writes an info log naming the affected key once it succeeds.
If the correction fails, doctor reports the key and the store error.
The store reports a successful runtime-key deletion while it still serializes
changes to that key. The registry clears the corresponding history immediately.
The writer publishes its own successful save directly into the registry under
the same guard. A repair of malformed history restores the retained original
bytes. If the original read failed, doctor reports the failure until the
operator removes the key or a device event supplies new facts.
Optional `inventory` and `health` snapshots ride on the same `ManagedDeviceRecord`
value as immutable pointers so older records without either field load cleanly
as unreported, restart validation applies the same strict report checks as live
receivers, and operator deletion reconciliation retains reports that arrived
after the deletion was observed while dropping earlier ones.
<!-- source: internal/component/managed/hub/managed_record_store.go -- loadDeviceRecords, syncDeviceRecord, decodeDeviceRecord -->

### Config Storage (Client Side)

The managed client's local tree caches the config received from the hub. The config itself contains everything needed:

| What | Where |
|------|-------|
| Client name | Block name in `client <name> { }` at hub level |
| Hub address | `address` + `port` in the same block |
| Auth token | `secret` in the same block |
| BGP config | `bgp { }` block |
| Local plugins | `server local { }` block |
| Managed mode toggle | `meta/instance/managed` in the live store |
| Baseline: the hash of the last configuration the hub made active | `meta/managed/base-version` in the live store (see "The baseline and the hold") |
| Configuration hash chain state (`version` + 40-hex SHA-1 `chain`) | `meta/managed/chain-state` in the live store (see "Configuration hash chain and diff-based resync") |
<!-- source: pkg/zefs/keys.go -- KeyInstanceManaged, KeyManagedBaseVersion, KeyManagedChainState -->

The `meta/instance/managed` flag says whether the device follows its hub. Two
commands change it, and with it the hub connection, without changing the
config.

`request fleet disable` stores the flag as false, then ends the hub connection.
The daemon cancels its hub client and waits for it, so a configuration the
client was applying is applied, and its baseline stored, before the connection
closes. The command needs no hub, no connection and no client, so it is the way
out for a managed device whose configuration names no hub. The hub itself may
not run it on a device, whatever its grant allows: the command would close the
connection that has to carry its answer, and the hub could not put the device
back. Its handler refuses a command of the hub (see "What a device lets its hub
run").

`request fleet enable` stores the flag as true, then starts the hub client
again, with no restart. The client is built from the version of the
configuration the daemon runs at that moment, the one the active pointer
names, never from what the daemon read at boot. The command is
refused, and the flag left as it was, while that configuration names no
hub-level `client` block. Its fix is the one `doctor-hub-client-missing` gives.

A daemon that started managed owns its hub client for its whole life, whether
or not its configuration named a hub at start. The owner runs one client at
most, on a context no other worker of the daemon shares, refuses a second
start, and is joined before the daemon returns its store. A daemon that started
with the flag false owns no hub client. There `request fleet enable` stores the
flag and answers that the hub connection starts at the next `ze start`: an
unmanaged start runs services a managed start does not, and a hub client is
never attached to it. `request fleet disable` on such a daemon stores the flag.

The daemon runs one disable or enable at a time, from its flag write to the
end of its stop or its start. Two commands sent at once
therefore never leave the flag saying one thing and the client doing the
other: the flag and the client agree once each command has answered.

With no daemon running, `ze request fleet disable` and `ze request fleet
enable` write the flag into the store and the next `ze start` follows it.
While a daemon owns the store the same line is sent to that daemon. A flag
written by another route (`update data key`, `ze data write`) decides the next
start and is read by the running client before its next connection attempt. It
does not end a connection in use.

`show fleet | status` reports the flag. From a running daemon it also reports
`client` (`running`, `stopping` while a stop is in progress, `stopped`, or
`not-started` for a daemon that started unmanaged), `connection`
(`connected`, `not-connected`), `holding` (`holding`, `not-holding`), and the
hash-chain fields `chain-hash` (40-hex SHA-1 digest or `none`), `chain-state`
(`in-sync`, `mismatched`, `uninitialized`, or `no-daemon`), and `last-resync`
(`none`, `diff`, or `full-replay`). `relay-grant` (`granted` or `not-granted`) and
`relay-profile` (the name, or `none`) say what the running configuration lets the
hub run, also while no client runs. `relay-held` counts the commands of the hub that
were ended and have not stopped. A daemon that started unmanaged reports
`not-granted` and `0`. The report never waits for a stop to finish.

`frozen` is true only when the store refuses an operator's change to the
device's own configuration (see "The freeze"): the device is managed and its
daemon runs a stored configuration, or no daemon runs and the device is
managed. A daemon started from a file or from standard input is never frozen,
so it reports `frozen` false even while `managed` is true.
<!-- source: internal/component/managed/cmd_fleet.go -- disableOnDaemon, enableOnDaemon, requireDeclaredHub, changeFleetLocal, FleetTarget, daemonClientReport -->
<!-- source: internal/component/managed/cmd_fleet.go -- readFleetStatus, frozenHandle -->
<!-- source: internal/component/config/storage/freeze.go -- refuseFrozenConfigLocked, OwnConfigFrozen -->
<!-- source: cmd/ze/hub/managed_owner.go -- managedClientOwner, startWith, stopWith, join, shutdown, state, reportedState -->
<!-- test: internal/component/managed/cmd_fleet_test.go TestFleetStatusReportsRelayGrant -->
<!-- source: cmd/ze/hub/main.go -- RunWithManagedClient, runYANGConfig -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStartManaged, extractManagedClientConfig -->
<!-- source: internal/component/managed/client.go -- RunManagedClient -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container request -->

The running client follows the hub block of each config it applies. After a
pushed or fetched config is committed and acknowledged, the client reads that
config's hub-level `client` block again. When the name, `address`, `port`,
`secret`, `ca` or source address differ from the connection in use, it closes
that connection and reconnects at once with the new values, with no restart. A
config that leaves the block alone keeps the connection, and a config the
daemon refused changes nothing. A config with no hub-level `client` block asks
for no hub connection: the client stops following its hub and logs that it did,
which is what a restart on that config would do. The hub can no longer correct
that client, so `ze doctor` on the client reports it under
`doctor-hub-client-missing`: a managed client (`meta/instance/managed` is true)
whose configuration names no hub. The fix is on both sides: add the block to
the client's configuration on the hub, then provision the client again with
`ze init --managed --force` so that its next start fetches it.
<!-- source: internal/component/managed/doctor.go -- checkHubClientDeclared -->
<!-- source: internal/component/managed/client.go -- adoptEndpoint, RunManagedClient -->
<!-- source: cmd/ze/ze_core_start.go -- hubClientEndpoint -->

### The baseline and the hold

A managed client must not lose a configuration change made on the client
itself. The client therefore records which configuration its hub last gave it,
and applies nothing from the hub while it runs a different one.

**The baseline** is the version hash of the last configuration that became
active on the client from its hub. The store holds it under
`meta/managed/base-version`, as the 16 characters of the hash and a newline.
The hash is computed from the configuration the store holds as active, read
back after the write. It is never computed from the bytes the hub sent, so a
write that changed the text cannot make a client differ from its hub.
<!-- source: internal/component/managed/baseline.go -- StoreBaseline, RecordActiveAsBaseline, BaselineVersion -->

Three places write the baseline, and nothing else does:

| When | Writer | When the write fails |
|------|--------|----------------------|
| A hub push whose reload succeeded | `applyManagedPush`, through `recordPushBaseline` | The push stays acknowledged as applied, because the daemon runs it. One warning is logged under `doctor-managed-diverged` |
| The first start, when the fetched configuration is cached and before the client connects again | `cacheFirstConfig` | The start is refused with an operator error whose fix is `ze show data check`. The configuration stays cached, so the next start runs it with no baseline |
| A fetch that the hub answers `current` | `settleBaseline` | One warning is logged under `doctor-managed-diverged`. The connection is kept, and the next fetch records it |
<!-- source: cmd/ze/hub/managed.go -- applyManagedPush, recordPushBaseline -->
<!-- source: cmd/ze/ze_core_start.go -- cacheFirstConfig -->
<!-- source: internal/component/managed/client.go -- settleBaseline -->

A push that was refused, or whose reload failed, made nothing active and
leaves the baseline as it was. `ze init --managed --force` replaces the whole
store, so the baseline goes with it.
<!-- source: internal/plugins/init/main.go -- Run, the --force flag -->
<!-- test: internal/plugins/init/managed_hub_test.go TestInitForceRemovesBaseline -->

**The comparison.** Before each fetch, on a new connection and after each
`config-changed`, the client reads two hashes from its store: the hash of the
configuration the daemon runs, and the baseline. The configuration the daemon
runs is the version that the active pointer names. It is the plain file only
while no version is pointed. The client sends the first hash as the version of
its `config-fetch`. One rule, `Diverged`, compares the two: both are recorded,
and they are different.

| What the store says | The hub answers | What the client does |
|---------------------|-----------------|----------------------|
| No baseline, or the active hash equals the baseline | A configuration | It validates, applies and acknowledges as in "Config Change (Two-Phase)". The push records the new baseline. A local commit that landed during the fetch is kept: the stage refuses the push, and the client fetches once more over that edit and holds |
| Anything | `current` | It applies nothing. When the active hash is not the baseline already, it records the active hash as the baseline. A client that was holding then sends a `config-ack` with `ok:true` |
| The active hash differs from the baseline | A configuration whose `discard-version` is the active hash | It applies the configuration as a hub push, which records the new baseline (see "Revert" below) |
| The active hash differs from the baseline | A configuration with no `discard-version`, or one naming another hash | It holds |
| Anything | `no-config` | It applies nothing, sends no `config-ack` and waits (see "A hub with no configuration for the client" below). When the active hash differs from the baseline it sends the hub its copy, as a client that holds does |
| The active configuration or the baseline cannot be read | Nothing: no fetch is sent | It applies nothing, sends a `config-ack` with `ok:false` that says it could not compare, logs one warning under `doctor-managed-diverged`, and keeps the connection |
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline, settleBaseline, holdFetched, applyReverted, refuseUncompared -->
<!-- source: internal/component/managed/baseline.go -- Diverged, ActiveVersion, activeConfig -->

**A client that holds** does these things, and no others:

- It does not decode, validate, store or apply the configuration the hub
  returned, unless the answer's `discard-version` is the hash it runs: that
  is a revert, and it stops holding (see "Revert" below). Otherwise the
  fetch is only how the client learns that the hub holds another
  configuration.
- It sends its hub a copy of the configuration it runs, with `config-held`,
  before it answers (see "The hub's copy of a hold" below).
- It sends a `config-ack` with `ok:false` and `holding:true`. The error text
  starts with `holding:`, carries the active hash and the baseline, and says
  whether the copy was sent. It carries no configuration content.
- It logs one warning under `doctor-managed-diverged`, with the active, the
  baseline and the offered hashes. Its fix names the hub commands only while
  the hub keeps a copy of the active version (the hub's `held-version`, or an
  upload the hub took: `uploadHeld` answers `kept`, `heldFix` picks the fix);
  otherwise it names the manual routes.
  <!-- source: internal/component/managed/client.go -- uploadHeld, heldFix -->
- It keeps the connection and keeps answering the heartbeat. A hold is not a
  connection error: the backoff starts again when the hub answers the
  session's first fetch, so a client that closed the connection would
  reconnect and hold again about once a second. A device whose local commits keep racing
  its hub's pushes pays that cost: each push whose two fetches both meet a
  local commit ends the connection (see "Config Change (Two-Phase)"), so it
  reconnects about once a second while the race lasts, and logs one Info line
  each round.
- It holds again at each later `config-changed`: it answers the notification,
  fetches and refuses. The hub therefore gets one refusal for each of its
  writes.

<!-- source: internal/component/managed/client.go -- holdFetched -->
<!-- test: internal/component/managed/client_held_test.go TestHoldAckSaysHolding -->

A client that holds applies nothing until a revert, so it does not follow a
change of the hub block either. A hub that moves, or changes that client's secret, while the
client holds loses it.
<!-- source: internal/component/managed/client.go -- holdFetched, handleConfigChangedRequest, applyFetched -->

**What the hub sees.** A `config-ack` with `holding:true` from a client
whose copy the hub keeps is not a refusal: the hub clears that client's
refused-configuration row, and the hold is shown from the copy. The copy must
be of the version the client named in its last `config-fetch` on that
connection, the one it runs (`managedSession`, `holdShownFromCopy`): a client
that edited again and whose newer copy was refused or too large still has
only its older copy on the hub, so its ack is recorded as a refusal. Otherwise the
hub records a failed `config-ack` as that client's last refusal, and `show doctor` on the hub lists it under
`doctor-managed-client-rejected` with the client's own text (see "What doctor
reads from the managed listener"). The hub reads nothing in that text. The row
is the one of any refused configuration, so its fix line is the fix of a
configuration the client could not validate. The client's text names
`ze doctor` on the client, which gives the two ways to end a hold. The hub
clears the row when that client next sends a `config-ack` with `ok:true`. A
client whose hold ends on a `current` answer sends one, with the hash of the
configuration it runs as the version, although it applied nothing: without it
the hub would go on listing a client whose hold was resolved. A client that
was not holding sends none for a `current` answer.
A holding client whose copy the hub does not keep (too large, refused, never
sent, or a client built before `config-held`) stays on that row, so no hold
is invisible on the hub.
<!-- source: internal/component/managed/hub/managed_serve.go -- handleRequest, handleConfigAck, holdShownFromCopy -->
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline -->
<!-- test: internal/component/managed/client_hold_test.go TestHoldEndedOnCurrentTellsTheHub, TestFirstBaselineSendsNoAck -->
<!-- test: internal/component/managed/hub/managed_held_test.go TestHoldingAckWithRecordClearsRefusal, TestHoldingAckWithoutRecordRecordsText -->

**The hub's copy of a hold.** A client that holds sends its hub the
configuration it runs, so the hub's operator can see the hold. The client
reads the bytes, their version hash and the stamp of the active version in
one read, so the copy is exactly the configuration whose hash it names. The
stamp is when that version was written into the client's store: a commit
writes the version it then runs, and a rollback runs again a version written
earlier, with that earlier time. A configuration with no active pointer has
no stamp, and the copy carries no `edited-at`.
<!-- source: internal/component/managed/baseline.go -- readHeldConfig, activeConfigStamped -->
<!-- source: internal/component/config/storage/pointer.go -- ReadActiveConfigStamped -->
<!-- test: internal/component/managed/baseline_test.go TestHeldReadAnswersActivationStamp -->

The client sends no copy when:

| Condition | Why |
|-----------|-----|
| The hub's `config-fetch` answer names the active version as `held-version` | The hub keeps that copy already, so a client that holds sends it once, not at each hub write |
| The configuration is larger than 1 MiB (1048576 bytes) | The upload runs on the client's notification loop. The client logs a warning under `doctor-managed-diverged` naming the manual routes, and its ack says why no copy was sent |
| An upload of this version failed earlier in this run of the client | The same bytes fail the same way. A new version is sent; the same one waits for the client to restart |
| This connection's hub answered `config-held` with an error that carries no `config-held-refused` code | A hub built before the verb answers it as an unknown method. The next connection tries once more |

One upload waits at most 5 seconds (`heldUploadTimeout`), below the hub's
10-second bound on a `config-changed` round-trip (`ManagedPushTimeout`): the
client answers no `config-changed` while it uploads. An upload that fails is
logged and the connection is kept. The fetch before it is the one round-trip
of the loop whose bound is not below the push bound (see "Connection
Lifecycle").
<!-- source: internal/component/managed/client.go -- uploadHeld, heldUploads, heldUploadTimeout -->
<!-- test: internal/component/managed/client_held_test.go TestHoldSkipsUploadWhenHubHoldsActive, TestHoldUploadRefusedOverBound, TestHoldUploadsAtBound, TestHeldUploadDeadline, TestHeldUploadNotRetriedAfterFailure, TestHeldUploadOncePerConnectionOldHub -->

The hub takes the name from the authenticated session. It refuses, with the
`config-held-refused` code and nothing written, a copy larger than 1 MiB
decoded (checked on the encoded length first), a copy whose bytes do not hash
to the version it names, and a copy that does not parse with the hub's
schema. The refusal of a copy that does not parse carries none of the
parser's words, because they can quote the configuration and its secrets,
and the refusal reaches the hub's log, the client and the client's hold
ack, which `show doctor` prints. A section of an external plugin the hub did
not start is accepted, and the plugin is noted in the record. The record is one JSON value under
`meta/config/client-<name>.conf/held` (`version`, `config`, `edited-at`,
`received-at`, `unchecked-plugins`, and `revert` once a revert is decided),
written under the writer lock of `client-<name>.conf`, and a newer copy
replaces it whole, without the revert decision of the copy it replaces. It is in the store,
so it survives a hub restart, and each `config-fetch` answer that carries a
configuration names it as `held-version`. A record that does not decode is an
error, never "no record"; the fetch then names no `held-version`, so the
client's next copy replaces it. Each copy counts in
`ze_managed_config_held_total{result}` (`stored`, `refused`).
<!-- source: internal/component/managed/hub/managed_held.go -- handleConfigHeld, takeHeld, checkHeldConfig, heldRecords, ReadHeldRecord -->
<!-- source: internal/component/managed/hub/managed.go -- HandleConfigFetch -->
<!-- test: internal/component/managed/hub/managed_held_test.go TestHeldArmWritesRecordUnderAuthName, TestHeldArmRefusesOversize, TestHeldArmRefusesHashMismatch, TestHeldUploadMalformedRefused, TestHeldUploadRefusalQuotesNoConfiguration, TestHeldUploadUncheckedPluginSection, TestHeldArmReplacesRecord, TestHeldRecordDecodeStrict, TestFetchAnswersHeldVersion -->

The record is removed when the hub answers `current` to that client, when
the client acknowledges a configuration with `ok:true` (either proves the hub
and the client hold the same configuration, and the second is how a revert
ends), and by adopt. A rename of
`client-<name>.conf` is refused while its record exists, because the copy
would be left under a name no client fetches. A rollback or an import of the
same configuration is not refused: it keeps the name and changes only what
the hub holds.
<!-- source: internal/component/managed/hub/managed_serve.go -- handleConfigAck -->
<!-- source: internal/component/config/storage/rename_config.go -- prepareConfigRename, heldRenameRefusal -->
<!-- test: internal/component/managed/hub/managed_held_test.go TestFetchCurrentClearsRecord, TestAckOKClearsRecord -->
<!-- test: internal/component/config/storage/rename_config_test.go TestRenameRefusedWithHeldRecord -->
<!-- test: internal/component/config/storage/rollback_config_test.go TestRollbackAndImportIgnoreHeldRecord -->
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- managedRejectedRow -->

**Adopt: the hub keeps the client's change.** `update fleet divergence name
<client> adopt version <hash>` makes the copy the configuration the hub
serves that client. `<hash>` is the copy's device hash the operator saw in
`show fleet divergence | limit name <client>`. Under one writer lock of `client-<name>.conf`, the
lock the `config-held` arm takes to write a copy, the hub:

1. refuses a client no server block declares, with the refusal every hub
   writer of an unserved client configuration answers. A client the caller may
   not read gets the same refusal ("Device-scope visibility projection and
   query commands")
2. reads the record, and refuses when there is none or when its hash is not
   `<hash>`: the client sent another copy after the operator looked
3. publishes the copy's bytes as a new active version of
   `client-<name>.conf` (`storage.CommitConfigWithGuard`), and refuses,
   keeping the copy, while a change of that configuration is staged
4. removes the record

One lock across the four steps is what keeps a newer copy out of the middle:
it lands before, and step 2 refuses, or after, and it is kept. When the lock
is released, the store's write observer tells the client that its
configuration changed. The client fetches with the hash it runs, which is now
the hub's, the hub answers `current`, and the hold ends as below. Adopt
writes nothing on the client: the client already runs that configuration.

In the daemon, adopt acts on the store the daemon owns through the
`DivergenceTarget` the hub installs, and the dispatcher records the
`fleet-divergence-adopt` audit action. Beside a running hub, the local
`ze update` sends the line to that daemon. With the hub stopped it is
refused, fix `ze start`: only the running hub records the audit action
`fleet-divergence-adopt`, so an adopt is taken only there.
A copy over the 1 MiB bound is never sent, so the hub holds nothing to adopt,
and the manual import of "End the Hold" in the guide stays the route.
<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceAdopt, adoptLocal, adoptHeld, adoptHeldLocked -->
<!-- source: internal/component/managed/hub/managed_held.go -- ReadHeldRecordWithGuard -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- ServedClientRefusal -->
<!-- test: internal/component/managed/cmd_divergence_adopt_test.go TestAdoptServesHeldBytes, TestAdoptRemovesHeldCopy, TestAdoptTakesOneGuard, TestAdoptNotifiesClient, TestAdoptRefusesStaleHash, TestAdoptRefusesStagedCandidate -->

**Revert: the client drops its change.** `request fleet divergence name
<client> revert version <hash> hub-version <hash>` decides that the client
discards the configuration it holds and takes the one the hub serves it.
`version` is the copy's device hash D and `hub-version` the hash V of the
configuration the hub serves the client, both as the operator saw them in
the show. Under the same writer lock, the hub refuses as adopt does (an
undeclared client or one the caller may not read, no record, a record of
another hash), reads the
configuration it serves the client and refuses unless it still hashes to V,
and writes the record back carrying the decision: D, V, the user and the
time (`HeldRecord.WithRevert`). V is always the operator's hash, never the
configuration as it stands when the decision is taken, so a hub write
between the show and the revert refuses the revert rather than binding it
to a configuration nobody saw. It writes no `client-<name>.conf`, so after the lock
is released the handler tells the client itself (`NotifyConfigChanged`). A
client that is not connected learns it at its next connection's fetch.

The hub's `config-fetch` answer carries the decision as `discard-version` =
D only while two things still hold: the client fetches with version D, and
the configuration the hub serves it still hashes to V
(`RevertDecision.OfferedFor`). The client, in `fetchAgainstBaseline`, beside
the hold, applies the answer only when `discard-version` is exactly the hash
it runs (`applyReverted`). It applies it through `ClientConfig.CommitOver`,
the one commit callback every hub configuration takes, which the device
daemon wires to `applyManagedPush` staged with
`storage.StageMachineCandidateOver`: the machine entry the freeze exempts,
which re-reads the active configuration under the configuration's writer
lock and stages nothing unless it still hashes to D (`activeCheck`), then
`recordPushBaseline`. A local commit that lands while the fetch is answered
therefore wins, as it does over an ordinary push (see "Config Change
(Two-Phase)"): nothing is applied, and the device fetches once more naming
that newer edit (`refetchOverLocalCommit`), so its hold, its upload and its
holding ack answer a fetch of the version it runs, which is what lets the hub
show the hold from the copy rather than record a refusal. That second fetch
cannot fetch again: if the store changed during it too, the device applies
nothing and sends nothing more, reports its hold from a fresh read of the
store (a device back on its baseline does not hold), logs that decision once
at Info, and ends the connection, at connect and on the notification loop
alike. The client reconnects with its normal backoff, without a "connection
lost" warning, and the reconnect's fetch decides again over what the device
then runs: it holds, uploads its copy and acks holding, or applies.
It acks `ok:true` once applied, which removes the record.
<!-- source: internal/component/managed/client.go -- applyReverted, refetchOverLocalCommit, logLocalCommitTwice, runConnection, RunManagedClient, ClientConfig -->
<!-- source: cmd/ze/hub/managed.go -- wireManagedCommit, applyManagedPush -->
<!-- source: internal/component/config/storage/pointer.go -- StageMachineCandidateOver --> A confirmed-commit window open on the client refuses the push as
today: the ack is `ok:false`, the client still holds, and the decision stays
for its next fetch.

The two bindings make a stale decision inert on both sides:

| What changed after the decision | Effect |
|---------------------------------|--------|
| The client's operator edited again (active D2) | The client fetches with D2, so the hub offers nothing; the client holds and sends D2, whose record replaces the one the decision was on. `show fleet divergence | limit name <client>` reports `revert` `none` |
| The hub's configuration for the client was written again (V2) | The hub offers nothing, the client holds, and the show reports `revert` `void`, with the revert to decide again as the fix of `revert-void` |
| The client names another hash than its own in `discard-version` | It holds, and `show fleet \| status` on it reports `revert-offered` `stale` |

A hub can make a holding client apply only a configuration bound to the
client's own hash. A client built before `discard-version` ignores the field
and keeps holding; it is resolved by hand. With the hub stopped, the local
`ze request` refuses with `ze start` as the fix: only the running hub's
dispatcher records the `fleet-divergence-revert` audit action, and a stopped
hub offers nothing to a client anyway. Beside a running hub, the local command
sends the line to it.
<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceRevert, revertLocal, revertHeld, revertHeldLocked -->
<!-- source: internal/component/managed/hub/managed_held.go -- RevertDecision, HeldRecord.WithRevert, WriteHeldRecordWithGuard, heldRecords.offer -->
<!-- source: internal/component/managed/hub/managed.go -- HandleConfigFetch -->
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline, applyReverted -->
<!-- source: internal/component/managed/cmd_divergence_show.go -- divergenceRowOf, revertVoidReason -->
<!-- test: internal/component/managed/hub/managed_held_test.go TestFetchOffersDiscardOnlyForDAndV, TestHeldArmReplacesAndDropsDecision, TestHeldRecordKeepsDecision -->
<!-- test: internal/component/managed/client_held_test.go TestDiscardAppliesWhenActiveMatches, TestDiscardIgnoredWhenActiveDiffers, TestDiscardRefusedApplyStillHolds -->
<!-- test: internal/component/managed/cmd_divergence_revert_test.go TestRevertStoresDecisionAndNotifies, TestShowDivergenceReportsVoidDecision -->

**What the client's operator sees.** `ze doctor` on the client reports
`doctor-managed-diverged`, a warning, from the `managed-diverged` check. The
check reads the store only, so it reports with the daemon running or stopped.
It reports nothing on a client that is not managed, on one with no baseline,
and on one whose two hashes are equal. `show fleet | status` reports both
hashes and whether they differ.
<!-- source: internal/component/managed/doctor.go -- checkManagedDiverged, diagnoseManagedDiverged -->
<!-- source: internal/component/managed/cmd_fleet.go -- readFleetStatus -->

**How a hold ends.** Two things end a hold. The first is the hub answering
`current` to the hash the client sent. That answer proves that the hub and
the client hold the same configuration, so the client records that hash as
its baseline and tells the hub with a `config-ack` (see "What the hub
sees"). Adopt and the manual import both end a hold this way: each makes the
hub hold the client's configuration. The second is a revert: a `config-fetch`
answer whose `discard-version` is exactly the hash the client runs, which the
client applies as a hub push (see "Revert" above). That is the one way the
hub makes a holding client apply a configuration, and only one the operator
decided on, bound to the configuration the client runs and to the one the
operator saw. No other message from the hub ends a hold.

**A client with no baseline is not holding.** A client provisioned before the
baseline existed, or again with `ze init --managed --force`, has none. It
applies its hub's configuration as before and records a baseline from then
on. The first fetch of such a client is the one fetch the baseline does not
protect.
<!-- source: internal/component/managed/baseline.go -- Diverged -->
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline, settleBaseline -->

### The freeze

While `meta/instance/managed` is `true`, the store refuses an operator's
change to the client's own stored configuration. The store writes one operator
error:

```
the configuration was not changed: this device is managed by a hub
local changes are frozen while it follows a hub, so that a hub push cannot overwrite one
fix: request fleet disable
```
<!-- source: internal/component/config/storage/freeze.go -- ErrConfigFrozen -->

Every route answers the same problem, reason and fix, and the fix is always
the last line. Some routes put the command or the step that failed in front
of the first line, such as `write candidate:` or `restore config <name>:`.
The import, restore and rollback commands and the SSH configuration upload,
which wrap every other failure under a fix of their own, answer the freeze's
refusal as the freeze wrote it, so their answer ends on `request fleet
disable` too. They recognise it by the mark the freeze puts on its own
refusals, not by its type, so an operator error from another layer, a reload
that refused the configuration, keeps the route's own first line.
<!-- source: internal/component/config/storage/freeze.go -- FreezeRefusal -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- daemonConfigImportRefusal -->
<!-- source: internal/component/config/storage/cli/data_rpc_rollback.go -- configRollbackRefusal -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- storedRollbackRefusal -->
<!-- source: cmd/ze/hub/config_upload.go -- Upload -->

**Where.** The refusal sits at the store's candidate staging step,
`WriteCandidateVersionWithGuard`, before any version is written. Every
versioned write an operator makes passes it: a session, console, web or API
commit, an SSH configuration upload, `update data config`, `request data restore ... config`, the rollback
command, and with the daemon stopped `ze config import` of a configuration
the store already holds, `ze data import` and `ze data restore ... config`. No
route carries a check of its own. With the daemon stopped,
`ze config rollback <N> <file>` is not one of them: it rolls back the disk file
it names, through a file editor, and never writes the store, and a configuration
read from a file is never frozen. The flag is read under the configuration lock
the staging already holds, so a refused write leaves no version and no
candidate pointer: a candidate left behind would make the next hub push fail.
<!-- source: internal/component/config/storage/pointer.go -- WriteCandidateVersion, WriteCandidateVersionWithGuard -->
<!-- source: internal/component/config/storage/freeze.go -- refuseFrozenConfigLocked, configFrozen, managedFlagRead -->
<!-- source: internal/component/config/cli/cmd_import.go -- cmdImportWrite -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough -->
<!-- source: internal/component/config/storage/restore.go -- restoreConfigLocked -->

**What is frozen.** Only the client's own stored configuration:

| Store handle | Frozen configuration |
|--------------|----------------------|
| A daemon started from its store (`BindConfigSource` with `ConfigSourceStored`) | The name the handle is bound to |
| A daemon started from a file or from standard input | None. That input is the authority, and such a daemon runs no hub client |
| A tool that opened the store with the daemon stopped | The name `meta/instance/name` selects, by the rule `ze start` uses (`InstanceConfigName`) |
| An explicit blob artifact, such as a backup | None. A backup carries the flag of the device it came from and is not that device |

Every other configuration in the same store stays writable. A hub that is
itself managed still writes the `client-<name>.conf` of each client it
declares, and records each as a version, while its own configuration is
refused.
<!-- source: internal/component/config/storage/freeze.go -- refuseFrozenConfigLocked, configFrozen, unboundConfigFrozen, OwnConfigFrozen, isBlobArtifact, sameConfigName -->
<!-- test: cmd/ze/hub/managed_hub_freeze_test.go TestManagedHubImportsDeclaredClientConfig -->
<!-- source: internal/component/config/storage/config_name.go -- InstanceConfigName -->

**What is exempt.** A writer that no operator decides stages through a
separately named entry, `StageMachineCandidate`, which does not read the
flag, or through its guarded form `StageMachineCandidateOver`, which every
hub push takes: the hub's push (`applyManagedPush`), the revert of an unconfirmed commit
on a running daemon (`confirmRevert`) and at boot (`restoreConfirmOnStart`),
the boot record of an explicit file (`initializeConfigSource`) and schema
recovery (`publishRecoveredConfig`). The signal reload stages the bytes the
source already holds through `StageSourceCandidate`, which skips the flag the
same way. A machine writer the freeze refused would stop a managed client from
following its hub or from recovering at boot.
<!-- source: internal/component/config/storage/pointer.go -- StageMachineCandidate, StageSourceCandidate -->
<!-- source: cmd/ze/hub/managed.go -- applyManagedPush -->
<!-- source: cmd/ze/hub/confirm_window.go -- confirmRevert, restoreConfirmOnStart -->
<!-- source: cmd/ze/hub/config_source.go -- initializeConfigSource, publishRecoveredConfig -->

**A flag the store cannot read refuses the write.** An absent flag means not
managed. A read that fails for any other reason refuses, naming
`meta/instance/managed` and the fix `ze show data check`. With the daemon
stopped, the same holds for `meta/instance/name` on a managed client.
<!-- source: internal/component/config/storage/freeze.go -- managedFlagRead, ownConfigNameRead, frozenUnknown -->
<!-- source: internal/component/config/storage/publication_intent.go -- readAdmissionKey, readAdmissionKeyLocked -->

**The freeze is best effort, and the hold is the guarantee.** The freeze tells
an operator early. It covers the writes that stage a version, and nothing
else. These routes change a managed client's configuration unrefused:

- a raw key write (`ze data write`, and `update data key` for a key it
  reaches), including a write of the active version pointer
  `meta/config/<name>/active` back to an earlier version the store holds
- a full-store restore
- a rename of a stored configuration
- the first import of a configuration name the store does not hold yet,
  which writes the key directly
- any change on a daemon started from a file or from standard input, whose
  input is not frozen at all

A change made that way is kept by the hold above: the client's active hash
then differs from its baseline, and it applies nothing its hub sends until
the two agree again. `test/managed/fleet-hold-keeps-local-edit.ci` proves it
with the active pointer written back to an earlier version while the client
is stopped and still managed.
<!-- source: internal/component/config/storage/import_config.go -- ImportConfig -->
<!-- source: internal/component/config/storage/pointer.go -- ReadActiveConfig, activePointerKey -->

---

## Protocol

### RPCs

After `#0 auth`, the hub knows the client's name. All RPCs are scoped to that name implicitly.

| Verb | Direction | Payload | Response |
|------|-----------|---------|----------|
| `config-fetch` | Client to hub | `{"version":"<hash-or-empty>","chain-hash":"<40-hex>","resync":"diff\|full","relay":{...}}` (`chain-hash`, `resync`, `relay` optional) | `ok {"version":"<hash>","mode":"diff","base-version":"<hash>","diff":"<base64>","chain-hash":"<40-hex>"}`, `ok {"version":"<hash>","mode":"full","config":"<base64>","chain-hash":"<40-hex>"}`, `ok {"status":"current","chain-hash":"<40-hex>"}` (with optional `"reanchor":true`), or `ok {"status":"no-config","reason":"<code>","text":"<words>","label":"<key>"}` (`label` optional) |
| `config-changed` | Hub to client | `{"version":"<hash>","chain-hash":"<40-hex>"}` (`chain-hash` optional) | `ok {"chain-hash":"<40-hex>"}` (`ManagedReply`) |
| `config-ack` | Client to hub | `{"version":"<hash>","ok":true,"chain-hash":"<40-hex>"}` or `{"version":"<hash>","ok":false,"error":"...","holding":true,"reject-kind":"verify\|commit\|resync","chain-hash":"<40-hex>"}` | `ok {"chain-hash":"<40-hex>"}` (`ManagedReply`) |
| `config-held` | Client to hub | `{"version":"<hash>","config":"<base64>","edited-at":"<RFC 3339 time>","chain-hash":"<40-hex>"}` | `ok {"chain-hash":"<40-hex>"}` (`ManagedReply`); an error with code `config-held-refused` for a copy the hub refused; any other error from a hub that does not take the verb |
| `inventory-report` | Client to hub | Compact JSON `InventoryReport` (max 64 KiB, per-section `available` flags, optional ECC counters, no raw SMART or drive serials) | `ok {}`; RPC error on invalid, oversized, stale-session, or rate-limited report |
| `health-report` | Client to hub | Compact JSON `HealthReport` (max 64 KiB, matching `/health` JSON status and component rows) | `ok {}`; RPC error on invalid, oversized, stale-session, or rate-limited report |
| `sample-report` | Client to hub | Compact JSON `SampleReport` (max 8 KiB, `schema-version: 1`, optional diagnostic `device-time`, up to 16 registered finite scalar readings) | `ok {}`; RPC error on invalid, oversized, disabled, stale-session, clock-regression, or rate-limited report |
| `fleet-audit-receipts` | Client to hub | Compact JSON `AuditReceiptBatch` (`epoch`, up to 32 `AuditReceiptEntry` rows of at most 1 KiB each, optional `lost`/`gap-from`/`gap-to` overflow range) | `ok {"epoch":"<epoch>","committed":<seq>}` (`AuditReceiptAck`) after durable manifest commit, or an RPC error on invalid, out-of-order, or stale-session batch |
| `ping` | Either direction | `{"chain-hash":"<40-hex>","relay":{...}}` (`PingRequest`, both optional; only a client sends `relay`) | `ok {"chain-hash":"<40-hex>"}` (`ManagedReply`) |
| `relay-command` | Hub to client | `{"id":<N>,"kind":"run\|monitor\|complete\|help","class":"read\|operate","actor":"<hub user>","command":"<line>","remaining-milliseconds":<N>}` (`RelayCommandRequest`) | The records of the command, completion candidates, help rows, or the text of a failure or refusal, as an answer of several lines. A client serves `run`, `monitor`, `complete`, and `help`; the hub sends it for `request fleet command` and `monitor fleet command` |
| `relay-cancel` | Hub to client | `{"id":<N>}` (`RelayCancelRequest`) | `ok`, also for a command that already ended; RPC error on a message the client cannot read. Sent by the hub when a finite command, completion, or monitor ends early or is cancelled |
| `relay-event` | Client to hub | `{"id":<N>,"ordinal":<N>,"text":"<output>"}`, or the last one `{"id":<N>,"ordinal":<N>,"end":"completed\|truncated\|failed\|canceled","detail":"<why>"}` (`RelayEvent`, `detail` optional) | `{}` after handing each chunk or terminal end event to the hub monitor reader |

The `config-fetch` answer that carries a configuration may also carry
`"held-version":"<hash>"` and `"discard-version":"<hash>"`, a `"no-config"`
answer may carry `"held-version"` alone of the two, and any successful
`config-fetch` answer (configuration delivery, `"current"` and `"no-config"`) may carry
`"sample-interval-seconds":<N>` when hub-side metric sampling is enabled. Every
field added after the first four verbs is optional (`omitempty`) and omitted
when unset, and the payload of `config-held` and every report verb names no
client: the hub takes the name from the authenticated session. An empty legacy
`ok` reply decodes via `DecodeManagedReply` as an empty `ManagedReply` with no
false drift, Go's JSON decoder ignores unknown fields on older peers, and a hub
built before `config-held` or `sample-report` answers it with an unknown-method
error. A client also answers a verb it does not serve with
`unknown method: <verb>`, and keeps the session. It does so while it waits for its
first configuration too.
<!-- source: internal/component/managed/client.go -- handleHubRequestWithDrift, refuseUnknownMethod -->
<!-- source: internal/component/managed/first_wait.go -- answerWhileWaiting -->
<!-- test: internal/component/managed/first_wait_test.go TestFirstWaitRefusesAnUnknownVerb -->

| Field | Message | Meaning |
|-------|---------|---------|
| `chain-hash` | `ManagedReply`, `PingRequest`, `ConfigFetchRequest`, `ConfigFetchResponse`, `ConfigChanged`, `ConfigAck`, `ConfigHeld` | Sender's current or expected 40-character lowercase hex SHA-1 configuration hash chain head |
| `resync` | `ConfigFetchRequest` | Explicit resync request: `"diff"` (`ResyncModeDiff`) on chain mismatch first, or `"full"` (`ResyncModeFull`) on bounded full-replay fallback |
| `mode` | `ConfigFetchResponse` | Delivery mode: `"diff"` (`FetchModeDiff`) for a deterministic line patch over `base-version`, or `"full"` (`FetchModeFull`, or omitted) for full base64 configuration bytes |
| `base-version` | `ConfigFetchResponse` (`mode: "diff"`) | 16-hex `VersionHash` of the base configuration bytes the hub diffed from |
| `diff` | `ConfigFetchResponse` (`mode: "diff"`) | Base64-encoded compact JSON `[]DiffOp` line patch reconstructing exact target bytes |
| `reanchor` | `ConfigFetchResponse` (`mode: "diff"` or `status: "current"`) | `true` when the base chain head re-anchors to `FoldFull(baseBytes)` (or `FoldFull(activeBytes)` on `"current"`) instead of folding over a prior stored chain head |
| `reject-kind` | `ConfigAck` (`ok: false`) | Structured refusal class: `"verify"` (`RejectKindVerify`, YANG validation refusal opening `config-rejected`), `"commit"` (`RejectKindCommit`), or `"resync"` (`RejectKindResync`); non-holding `"commit"` and `"resync"` failures feed `config-resync-failed` and `doctor-managed-chain-drift` |
| `held-version` | `config-fetch` answer | The version hash of the configuration the hub holds as this client's held copy. Absent when the hub holds none |
| `discard-version` | `config-fetch` answer | Present only when the hub's operator decided that a client running exactly this version drops it and applies the configuration of the answer (always delivered in full mode) |
| `sample-interval-seconds` | `config-fetch` answer (full, diff, `current` or `no-config`) | Hub-configured periodic metric sample interval in seconds (`1..3600`). Omitted when sampling is disabled (`interval 0`) or by older hubs |
| `status` | `config-fetch` answer | `"current"`: the client runs what the hub holds. `"no-config"` (`FetchStatusNoConfig`): the hub has no configuration for the client now. Absent when the answer carries a configuration |
| `reason` | `config-fetch` answer (`status: "no-config"`) | Why the hub has none: `"template-not-rendered"` (`NoConfigTemplateNotRendered`) or `"nothing-assigned"` (`NoConfigNothingAssigned`). A client accepts a code it does not know |
| `text` | `config-fetch` answer (`status: "no-config"`) | The one fixed text of that reason (`NoConfigAnswer`), so an operator can read a reason the client's build does not know |
| `label` | `config-fetch` answer (`status: "no-config"`) | The key of the label that is not set on the client, when that is the cause. Never its value |
| `holding` | `config-ack` | `true` when the client refused because it holds a configuration of its own, not because the hub's one is invalid |
| `edited-at` | `config-held` | When the version the client runs was written into its store (the stamp of its active version). Absent when the client's store records no such stamp |
| `relay` | `config-fetch`, `ping` from a client | What the client states of the command relay (`RelayAdvertisement`): `version`, `grant` (`"granted"` or `"none"`) and, only when granted, `profile`. See "What a device lets its hub run" |
<!-- source: pkg/fleet/envelope.go -- VerbConfigHeld, VerbSampleReport, VerbFleetAuditReceipts, ManagedReply, DecodeManagedReply, PingRequest, ConfigFetchRequest, ConfigFetchResponse, ConfigChanged, ConfigAck, ConfigHeld, AuditReceiptEntry, AuditReceiptBatch, AuditReceiptAck, FetchModeFull, FetchModeDiff, ResyncModeDiff, ResyncModeFull, RejectKindVerify, RejectKindCommit, RejectKindResync, FetchStatusNoConfig, NoConfigAnswer -->
<!-- test: pkg/fleet/envelope_test.go TestConfigFetchNoConfigRoundTrip -->
<!-- test: pkg/fleet/envelope_test.go TestConfigHeldEnvelopeRoundTrip, TestOldPeerIgnoresNewFields -->
<!-- source: pkg/fleet/relay.go -- VerbRelayCommand, VerbRelayCancel, VerbRelayEvent, RelayAdvertisement, RelayCommandRequest, RelayCancelRequest, RelayEvent -->

The hub caps concurrent unauthenticated handshakes at 32 (`managedMaxHandshakes`)
and releases each handshake slot as soon as authentication finishes, so
authenticated sessions are bounded by the declared client entries (up to 4,096)
and duplicate-name refusal rather than by a fixed connection cap. Reaching the
handshake cap is logged, at most once a minute, and reported under
`doctor-managed-handshake-saturated`. A new connection then takes the slot of the
address that holds the most, so a host that connects and stays silent does not keep
the fleet out. When no address holds more than the others, it waits until a slot
frees or the oldest handshake is 2 seconds old, and takes that one.
<!-- source: internal/core/sourceaccess/login_slots.go -- LoginSlots -->

Each authenticated managed connection on the hub reads through a bounded frame
reader (`rpc.NewConnWithMaxRead`, `managedReadMax` = base64(`fleet.HeldConfigMax`)
+ 64 KiB, ~1.4 MiB). Its `bufio.Scanner` starts at 64 KiB and grows at most to
`managedReadMax` when a client uploads its largest held copy, so worst-case
read-buffer memory is bounded by declared clients times `managedReadMax`. A line
past `managedReadMax` closes that client's connection, records `ManagedRejectOversize`
under `doctor-managed-client-rejected`, and leaves all other clients running. On
the client side, `SendConfigAck` bounds `ConfigAck.Error` to `fleet.AckErrorMax`
(1,024 UTF-8 bytes) with a truncation marker (`... (truncated)`). For its
tasks and its log, the hub cuts the text of each ack, and of each `config-changed` a
client refuses, to the same bound (`handleConfigAck`, `pushConfigChangedWithTime`),
because a client that is not Ze's may not. It refuses a `config-fetch` or a `config-ack` whose `version`, `chain-hash`
or `reject-kind` is longer than 64 bytes (`deviceIdentifiersFit`), and keeps the
session. The client's inbound reader stays at `rpc.MaxMessageSize` (16 MiB) so the hub can serve
configurations larger than `HeldConfigMax`.
<!-- source: internal/component/managed/hub/managed_serve.go -- managedMaxHandshakes, managedReadMax, handleConn -->
<!-- source: pkg/fleet/envelope.go -- AckErrorMax, BoundAckError -->
<!-- source: internal/component/managed/client.go -- SendConfigAck -->

### Inventory and health reporting

Managed clients push bounded hardware summaries (`inventory-report`) and
component health snapshots (`health-report`) over the authenticated `MuxConn`
session. Both payloads are compact JSON capped at 64 KiB (`fleet.ReportBodyMax`)
before sending and before decoding, carry no client identity (the hub scopes
each report to the authenticated connection), and use separate producer and
receiver registries so `plugin/server` imports neither `host` nor `managed`.
`host` registers the hardware summary producer (`FleetInventoryInterval`, 24
hours) excluding raw SMART readings and block-device serials while marking
per-section availability and optional ECC counters; `managed` registers the
health producer (`FleetHealthInterval`, 5 minutes) matching `/health`'s JSON
shape.
<!-- source: pkg/fleet/envelope.go -- VerbInventoryReport, VerbHealthReport -->
<!-- source: pkg/fleet/report.go -- ReportBodyMax, InventoryReport, HealthReport, ReportProducer, RegisterReportProducer, EncodeInventoryReport, DecodeInventoryReport, EncodeHealthReport, DecodeHealthReport -->
<!-- source: internal/component/host/register.go -- init -->
<!-- source: internal/component/host/fleet_inventory.go -- FleetInventoryInterval, ProjectFleetInventory, collectFleetInventory -->
<!-- source: internal/component/managed/register_report.go -- init -->

After the initial `config-fetch` succeeds on an authenticated connection
(including when the client holds local edits), `startSessionReporter` starts one
per-session worker that sends each registered report immediately and repeats it
on its own interval (24 hours for inventory, 5 minutes for health). Each report
RPC uses a 30-second reply timeout (`defaultReportCallTimeout`) so a stalled or
refused report never blocks `ping` or `config-changed`, and the worker is
cancelled and joined before the connection ends. When a pre-Fleet-4 hub answers
`unknown method: <verb>`, the client suppresses only that report kind for the
rest of that connection and retries it on the next connection. Any collection,
encoding, transport, or hub-refusal failure raises a warning under
`doctor-managed-report-failed` (`CodeDoctorManagedReportFailed`) on the report
bus and clears it on the next accepted report of that kind.
<!-- source: internal/component/managed/report.go -- FleetHealthInterval, defaultReportCallTimeout, ProjectFleetHealth, startSessionReporter -->
<!-- source: internal/component/managed/register_doctor_codes.go -- CodeDoctorManagedReportFailed -->
<!-- source: internal/component/managed/client.go -- runConnection -->

On the hub, `ManagedServer.handleRequest` dispatches registered
`ManagedReportReceiver` handlers after the configuration verbs and before its
unknown-method refusal. The hub accepts the first inventory and health report on
each new connection and then enforces per-connection minimum intervals of 24
hours for inventory (`managedInventoryMinInterval`) and 1 minute for health
(`managedHealthMinInterval`). A rejected, invalid, oversized, rate-limited, or
superseded-session report returns an RPC error, leaves the previous accepted
`ManagedInventorySnapshot` or `ManagedHealthSnapshot` intact, and never
postpones the next permitted report interval. Each accepted report records the
hub's UTC receipt time, marks the device record dirty for Fleet-1 persistence,
and survives disconnect and hub restart.
<!-- source: internal/component/managed/hub/managed_serve.go -- handleRequest -->
<!-- source: internal/component/managed/hub/fleet_report.go -- ManagedReportReceiver, RegisterManagedReportReceiver, handleReport, managedInventoryMinInterval, managedHealthMinInterval -->
<!-- source: internal/component/managed/hub/managed_registry.go -- ManagedInventorySnapshot, ManagedHealthSnapshot, recordInventoryReport, recordHealthReport -->

### Device metric sampling and hub-side history

Managed devices push a fixed vocabulary of 15 scalar operational figures over
the authenticated `MuxConn` session using `sample-report`, and the hub keeps up
to one week of bounded, dual-resolution history in its state store so every
command surface can query latest readings, time series, rankings, estate
reductions, and storage health. Arbitrary metrics and long-term retention stay
with Prometheus; the hub's history store is bounded to this fixed sample set.

#### Registered sample vocabulary

`pkg/fleet/sample.go` owns the fixed 15-figure vocabulary, units, valid numeric
domains, owning producer names, and cross-device aggregation rules:

| Figure | Unit | Maximum | Owner | Aggregation |
|--------|------|---------|-------|-------------|
| `cpu-used` | `percent` | 100 | `host` | mean |
| `memory-used` | `bytes` | 2^50 (1 PiB) | `host` | sum (paired capacity ratio with `memory-total`) |
| `memory-total` | `bytes` | 2^50 (1 PiB) | `host` | sum |
| `storage-used` | `bytes` | 2^60 (1 EiB) | `host` | sum (paired capacity ratio with `storage-total`) |
| `storage-total` | `bytes` | 2^60 (1 EiB) | `host` | sum |
| `load-1m` | `number` | 2^22 | `host` | mean |
| `uptime` | `seconds` | 3,162,240,000 (100 years) | `host` | mean |
| `interfaces-up` | `count` | 2^24 | `iface` | sum |
| `interfaces-configured` | `count` | 2^24 | `iface` | sum |
| `traffic-in` | `bps` | 10^16 (10 Pbit/s) | `iface` | sum |
| `traffic-out` | `bps` | 10^16 (10 Pbit/s) | `iface` | sum |
| `bgp-peers-established` | `count` | 2^24 | `bgp-peer` | sum |
| `bgp-peers-configured` | `count` | 2^24 | `bgp-peer` | sum |
| `routes-held` | `count` | 2^40 | `bgp-rib` | sum |
| `subscriber-sessions` | `count` | 2^24 | `l2tp` + `pppoe` (additive) | sum |

Every figure has a minimum of 0 and a maximum. No router reaches the maximum,
and a total of 4,096 devices over a week at the maximum stays finite, so one
device cannot make a total infinite, which `encoding/json` refuses. A report
with a value outside the range is refused whole, before the history or the
alarms see it, and the refusal names the figure and the limit. A device applies
the same range to its own sources. Loading a stored record applies it too: the
hub skips that record of that device, reports it as
`doctor-managed-history-corrupt`, and keeps every other record. Queries then
show the device as missing where the record held its samples.
<!-- test: pkg/fleet/sample_test.go TestSampleFigureMaximumRefused -->
<!-- test: internal/component/managed/hub/managed_history_bounds_test.go TestStoredValueAboveMaximumLeavesTheFleetReadable -->

<!-- source: pkg/fleet/sample.go -- AllSampleFigures, LookupSampleFigure, SampleReport, EncodeSampleReport, DecodeAndValidateSampleReport, SourceSnapshot, ValidateSourceSnapshot -->

#### Interval negotiation and device-side hidden source producers

On every successful `config-fetch` answer (both changed-config and `"current"`),
`ManagedConfigService.HandleConfigFetch` advertises `sample-interval-seconds`
from `bus hub history interval` (default `60`, range `0..3600`; omitted when
`0`). A standalone device creates no sampler, starts no sampling ticker, and
never invokes sample producers. On an authenticated managed session,
`sessionSampler` stays idle until a positive interval is negotiated, supports
live interval updates on `config-changed`, drops late collector results by
generation, skips empty snapshots, disables sampling for that session without
interrupting configuration sync when an older hub answers
`unknown method: sample-report`, and never buffers offline samples across
disconnect.

Each feature that supplies readings registers a hidden read-only command under
`show fleet source <owner>` (`host`, `iface`, `bgp-peer`, `bgp-rib`, `l2tp`,
`pppoe`) in its own YANG schema, hidden by the `ze:hidden` of its YANG node
alone, a forkable plugin's (`iface`, `bgp-rib`) included: its Stage 1
`CommandDecl` is no source of the flag. `FleetSampleCollector`
enumerates live owners from the device dispatcher's full registry (including
hidden entries), dispatches each owner once per tick with a bounded per-source
timeout across either the in-process handler or `PluginConn` execute-command
transport (zero Go pointers cross processes), validates each `SourceSnapshot`
against the vocabulary and owner rules, sums additive `l2tp` and `pppoe`
contributions into `subscriber-sessions`, omits absent or compiled-out owners
rather than synthesizing zeros, and preserves real measured zeros. The Linux
host sampler reads `/proc` and `statfs("/")` directly in `internal/component/host`
without importing `telemetry/collector`; CPU percentage and interface traffic
rates skip their first tick until they have a monotonic baseline and reset on
counter rollback or physical interface membership change.
<!-- source: internal/component/managed/sample.go -- sessionSampler, SampleCollectorFunc, FleetSampleMetrics -->
<!-- source: internal/component/managed/hub/fleet_sample_sources.go -- FleetSampleSourcePrefix, FleetSampleCollector, CollectFleetSampleReport -->
<!-- source: internal/component/host/fleet_samples_linux.go -- FleetSampler, SampleFleetMetrics -->
<!-- source: internal/component/iface/fleet_samples.go -- FleetSourceCommand, fleetSampleTracker -->
<!-- source: internal/component/bgp/plugins/cmd/peer/fleet_samples.go -- handleFleetSourceBGPPeer -->
<!-- source: internal/component/bgp/plugins/rib/fleet_samples.go -- fleetSourceCommand -->
<!-- source: internal/component/l2tp/cmd/fleet_samples.go -- handleFleetSourceL2TP -->
<!-- source: internal/component/l2tp/pppoe/cmd/fleet_samples.go -- handleFleetSourcePPPoE -->

#### Hub dual-resolution store, persistence, budgets, and deletion fencing

The hub registers `sample-report` on `ManagedReportReceiver` with an 8 KiB body
cap (`fleet.SampleReportBodyMax`) and custom UTC-slot rate limiting. Every
accepted report is stamped with the hub's own UTC receipt time (`device-time`
is diagnostic only), admitted at most once per device per configured UTC
interval slot across reconnects, and rejected whole without mutating history on
malformed payloads, replaced sessions, or backwards hub wall-clock steps.

`ManagedHistoryStore` allocates device and figure rings lazily on first report
(zero preallocation for offline declared devices):

- **Latest observation:** kept independently of series buckets so bucket
  eviction never erases a device's last-seen values or receipt timestamp, and
  disconnect retains the prior measurement and age without inserting synthetic
  points.
- **Fine ring (`1m` for `1d`):** up to 1,440 strictly ascending 1-minute UTC
  buckets per reported figure (`sum`, `max`, `count`).
- **Coarse ring (`15m` for `retention-days`, default `7d`):** up to 672
  15-minute UTC buckets (`sum`, `max`, `count`, 15-bit minute mask) paired with
  a flat packed circular buffer of per-minute contributions covering the full
  retention so set queries derive exact estate sums and peaks from minutes. For
  reduced set queries, a period is a whole number of UTC sampling slots folded
  from minutes in one pass per device (`| points` yields equal-length periods
  across the 1-day seam), choosing the slot length from the configured interval,
  any device's `last-interval-sec` in range, and any persisted longest
  `earlier-interval-sec` / `earlier-interval-until` in `meta/fleet/history/latest/{name}`
  that overlaps the range. It sums each contributor's slot-mean readings
  weighted by `k/K` when present in fewer than `K-1` of the period's `K` active
  slots, emits `max` only when every active minute held every contributor, and
  reports `whole-period` (present in at least `S-1` of the period's `S`
  sampling slots, including empty slots) alongside `part-period`. Each minute
  is counted once, and a period with no sample stays an explicit gap
  (`gap: true`). For a single device with `| points`, native slots are grouped
  by equal time windows across the seam and a window too short to hold the
  start of any native slot is omitted.
  The coarse ring holds whole 15-minute slots, the current one included, so its
  oldest slot begins up to 15 minutes after now minus the retention. A range
  that reaches further back starts at that slot. A set query starts at the first
  sampling slot held whole, which is later when the slot does not divide 15
  minutes.
- **Persistence and checkpointing:** flushed every 5 minutes by a long-lived
  worker and joined on graceful shutdown (`FlushFinal`) before releasing the
  borrowed hub store. Each device persists versioned JSON latest data under
  `meta/fleet/history/latest/{name}` and `ZEH1` zlib-compressed fine/coarse
  shards under `meta/fleet/history/shard/{name}/{shard}`, enforcing registered
  `ValueMax` limits before write and before decode. Failed writes keep dirty
  state for retry and surface `doctor-managed-history-checkpoint-failed` with
  checkpoint age; corrupt keys on startup are skipped while healthy shards stay
  readable and surface `doctor-managed-history-corrupt`.
- **Budgets:** defaults are 1 MiB per device (`device-budget-bytes`) and 2 GiB
  across the hub (`hub-budget-bytes`), charging latest bytes, key names, write
  headroom, and compressed shard bytes while reserving at least 4 KiB per
  declared device (`MinHistoryLatestReservePerDeviceBytes`). Reaching either cap
  evicts oldest buckets first without evicting latest observations, shortens
  effective retention, sets `capacity-pressure: true`, and raises
  `doctor-managed-history-capacity-pressure`.
- **Undeclaration vs. deletion fencing:** undeclaring a client preserves its
  remembered registry record and metric history across reload and restart.
  `ApplyManagedListeners` reads the set of devices with history before taking
  `ManagedServer.mu` so reloads never block behind history queries, while any
  device whose first sample is still in flight keeps its session history.
  Deleting `meta/fleet/device/<name>/record` invokes `FenceForgetDevice` under
  `ManagedServer.mu` so registry and history forget the device together,
  bumping the device's generation to cancel any in-flight flush, writing a
  durable `meta/fleet/history/delete-intent/{name}` key, erasing latest and
  shard keys, and removing the intent (replayed first on `LoadFromStore` if
  interrupted by a crash).
- **Lock ordering, sliced queries, and set-query fairness:** `ManagedServer.mu`
  always precedes `ManagedHistoryStore.mu`, and the store never acquires the
  server lock. `recordSampleReport` reads the device's generation before
  acquiring `ManagedServer.mu`, captures receipt time and validates the active
  declared session, releases `ManagedServer.mu`, calls
  `IngestWithGeneration` (rejecting any sample whose generation was fenced while
  waiting), and re-validates the session under `ManagedServer.mu` before
  evaluating alarms. `QueryLatest`, `QuerySeries`, and `QueryStorage` acquire
  and release `ManagedHistoryStore.mu` in 8-device slices (waiting samples
  proceed between slices, mid-query forgotten devices count as missing, and
  serialized size checks run outside the lock). `QuerySeries` sizes its rows from
  the count that the 4,096-row bound judged, and one set of native buckets
  serves every slice, so a one-week query of 4,096 devices with `| points 1`
  allocates at most 32 MiB in all. Across all command surfaces,
  `ManagedHistorySeries` bounds set queries (no device filter) to at most 2
  running and 10 waiting, with at most 1 running and 3 waiting per authenticated
  account (`FleetDeviceScope.Username`; anonymous requests share one account),
  waiting up to 5 seconds outside all registry and store locks before failing
  with `fleet.SampleHistoryBusyProblem` (`"the hub is busy with other history
  queries"`) and `"ask again in 10 seconds"`. Unfiltered multi-figure set
  queries yield their slot and registry reader lock between figures, requeuing
  without consuming waiting slots or the 5-second timeout until request
  cancellation or hub shutdown.
<!-- source: internal/component/managed/hub/managed_history.go -- ManagedHistoryStore, Ingest, IngestWithGeneration, DeviceGeneration, DeviceNames, QueryLatest, ReduceLatestRows, RankLatestRows, QuerySeries, QueryStorage, ManagedHistorySeries, CheckpointOnce, FlushFinal, LoadFromStore, FenceForgetDevice -->
<!-- source: internal/component/managed/hub/managed_serve.go -- recordSampleReport, HistorySeries, Stop -->
<!-- test: internal/component/managed/hub/managed_history_bounds_test.go TestSeriesOfManyDevicesAllocatesForItsRows, TestFullRangeStartsInTheOldestHeldSlot, TestFullRangeStartsAtAWholeHourlySlot -->
<!-- source: internal/component/managed/hub/managed_record_store.go -- observeDeviceRecord, forgetDeviceRecordLocked -->
<!-- source: internal/component/managed/hub/managed_apply.go -- PrepareManagedListenersWithHistory, ApplyManagedListeners -->
<!-- source: pkg/fleet/sample.go -- SampleHistoryBusyProblem, SampleHistoryBusyRetrySeconds -->
<!-- source: pkg/zefs/keys.go -- KeyFleetHistoryLatest, KeyFleetHistoryShard, KeyFleetHistoryDeleteIntent -->

#### Device-scope visibility projection and query commands

Three argument-free read commands expose metric history identically across CLI,
SSH, MCP, REST, gRPC, and the web command line: `show fleet sample latest`,
`show fleet sample series`, and `show fleet sample storage`. Selection, time
bounds, reduction, point budgeting, and ranking use command-specific pipe
operations (`declared`, `device`, `label`, `label-absent`, `version`, `figure`,
`from`, `until`, `reduce`, `points`, `rank`), bounded to 4,096 output rows and
16 MiB serialized JSON for `show fleet sample latest` (4 MiB for series
queries). On single-device `show fleet sample series` and `latest` queries,
`ManagedServer` snapshots only that device's metadata (`historyDeviceMetaFor`),
and metadata snapshots share immutable label map pointers (`dev.labels`).

The daemon authorizes the submitted history command once through its normal
authorizer (including TACACS+), then resolves a request-bound
`FleetDeviceScope` via `aaa.AuthorizeLocalScope` before computing totals,
rankings, or per-device rows. Each candidate device is checked strictly locally
against canonical `show fleet device | limit name <value>` read tokens using the
authenticated session's accepted local generation or bound remote profile
mapping — never issuing per-device remote TACACS+ calls. A retired or absent
AAA bundle, an authorization generation change, an unsupported provider, or a
missing or unknown remote profile mapping fails closed; only a live
policy-free installation with a nil authorizer permits reads without RBAC.
When the answer is empty, a device named with `| limit device` that the hub
does not hold, or that the caller may not read, is refused rather than
answered with no rows: both get the same refusal, which lists up to 16 of the
devices the hub holds that the caller may read (`unheldDeviceRefusal`), so a
denied device still cannot be told from an absent one. A value of `| limit
figure`, `| limit rank`, `| limit label`, `| limit from` or `| limit until` is
judged by the key's value kind before the command runs, and
`show fleet sample latest edge-01` runs as its `| limit device edge-01` form.
`show fleet sample storage` gives totals of the whole hub only to a caller with
hub scope (`AllowsHubScope`): one authorized for that exact command path that may
also read every device. For any other caller `used-bytes` and `oldest-sample`
cover the devices it may read, and the hub budget, the pressure, the checkpoint
state, the corrupt shards and the refused reports are withheld and read as zero,
false or absent. `whole-hub` says which of the two an answer is, so a reader never
takes a withheld 0 for a measured one. `device-count` is the number of devices
with history on the hub for every caller, and the per-device rows are always
filtered through the same local scope.
<!-- source: internal/component/managed/hub/managed_history.go -- HistoryStorageStatus, QueryStorage -->
<!-- test: internal/component/managed/hub/managed_history_test.go TestQueryStorageSaysWhetherItCoversTheWholeHub, TestQueryStorageScopesAndScrubsUnauthorizedHubFields -->
<!-- source: internal/component/managed/cmd_devices.go -- unheldDeviceRefusal, unknownDeviceRefusal -->
<!-- source: internal/component/managed/register_value_kinds.go -- sample-figure, fleet-label, sample-time -->
<!-- source: internal/component/aaa/command_args.go -- LocalScopeAuthorizer, AuthorizeLocalScope, FleetDeviceReadTokens -->
<!-- source: internal/component/managed/hub/fleet_visibility.go -- FleetDeviceScope, ResolveFleetDeviceScope, AuthorizeFleetDevice -->
<!-- source: internal/component/managed/cmd_history.go -- registerHistoryCommands, handleFleetSampleLatest, handleFleetSampleSeries, handleFleetSampleStorage -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveLocalAuthorizer, liveAAABundleAuthorizer -->
<!-- test: test/managed/fleet-history-reconnect.ci -->
<!-- test: test/managed/fleet-history-cap.ci -->

The four divergence commands act through the same scope in the daemon. The list
leaves out a client the caller may not read. The show refuses it as a client
the hub keeps no copy for, and names only the clients the caller may read.
Adopt and revert refuse it as a client no server block declares, before the
copy is read, so a refused decision writes nothing, tells no client and
records no audit entry. The list and the show are builtins for this reason: a
local-data handler is given no caller. `ze show` on the hub's host that reads
the store itself has no Ze account, so the permissions of the store's files
decide there.

The show of one client masks every secret in its changes, each secret inside
the text of a template too. An entry has `secret-changed` when a secret inside
a template changed and the two masked texts do not show it.
<!-- source: internal/component/managed/cmd_divergence.go -- DivergenceTarget.servesVisible -->
<!-- source: internal/component/managed/cmd_divergence_show.go -- handleDivergenceList, handleDivergenceShow, noHeldCopyRefusal, everyDevice, divergenceChanges -->
<!-- test: internal/component/managed/cmd_divergence_test.go TestDivergenceCommandsHideOtherDevices, TestShowDivergenceMarksTemplateSecret -->
<!-- test: test/managed/fleet-divergence-scope.ci -->

### Version Hash

Truncated SHA-256 of the config bytes (hex-encoded, first 16 characters). Computed from content, never stored separately. Same content = same hash.
<!-- source: pkg/fleet/version.go -- VersionHash -->

### Configuration hash chain and diff-based resync

Managed clients and their hub continuously verify that they agree on every
applied hub-driven configuration change by folding each change into a
persistent 40-character lowercase hexadecimal SHA-1 hash chain and carrying the
chain head (`chain-hash`) on every managed channel request and reply (`ping`,
`config-fetch`, `config-ack`, `config-changed`, `config-held`). SHA-1 is used
strictly as a non-adversarial sync checksum over the already-authenticated TLS
1.3 channel.

#### SHA-1 hash chain fold

Each persisted `ChainState` pairs a 16-hex `VersionHash` (`version`) with its
40-hex SHA-1 `chain` head. `ValidChainHash` accepts only 40 lowercase hex
characters (`ChainHashLen == 40`) and rejects malformed strings on both wire
and store decode:

- **`FoldFull(config []byte) string`**: computes
  `SHA-1(20 zero bytes || "full\n" || config)` to anchor a chain from zero on
  first boot, revert, adopt re-anchor, or full-replay fallback.
- **`FoldDiff(prevHex, baseVer, targetVer string, delta []byte) (string, error)`**:
  decodes `prevHex` into 20 bytes and computes
  `SHA-1(prev20 || "diff\n" || baseVer || "\n" || targetVer || "\n" || delta)`
  so hub and client fold identical bytes for every applied delta.
<!-- source: pkg/fleet/chain.go -- ChainHashLen, ChainState, ValidChainHash, FoldFull, FoldDiff -->

#### Deterministic line diff and patch

Instead of sending full configuration bytes on every edit, the hub computes a
deterministic, terminator-preserving line diff (`ComputeDiff`) between the
client's historical base configuration resolved from the hub's versioned store
(`NewStoreBaseVersionReader`) and the new target configuration. The diff is
encoded as compact JSON `[]DiffOp` with two operation kinds: `copy`
(`DiffOpCopy`: 0-based `start` and `count` lines from `base`) and `ins`
(`DiffOpInsert`: verbatim `lines` with exact `\n`/`\r\n` endings preserved).
Because reconstruction is byte-exact, raw-byte `VersionHash` equality,
comments, `$9$` secrets, and `unchecked-plugins` external sections survive
untouched.

`ComputeDiff` bounds edit operations to `MaxDiffOps` (65,536) and sets
`worthSending` false when the operation cap is exceeded, when the target is not
valid UTF-8, or when `len(delta) >= len(target)`. `ApplyDiff` decodes strictly
(`DisallowUnknownFields`, no trailing JSON), validates `len(ops) <= MaxDiffOps`
and all `copy` bounds, checks total reconstructed byte length against
`maxOutput` (`rpc.MaxMessageSize`, 16 MiB) before allocating, and never
modifies `base`.
<!-- source: pkg/fleet/diff.go -- MaxDiffOps, DiffOpCopy, DiffOpInsert, DiffOp, ComputeDiff, ApplyDiff -->
<!-- source: internal/component/managed/hub/managed_chain.go -- NewStoreBaseVersionReader -->

#### Resync flow, `Reanchor`, full-replay fallback, and hold precedence

Normal pushes (`config-changed` -> `config-fetch`) and heartbeat/reply
mismatches follow one hub-to-client synchronization path:

1. **Steady-state comparison:** Every 30 seconds `sendPing` sends
   `PingRequest{ChainHash, Relay}` with a 10-second per-call timeout (`pingTimeout`).
   The hub reads its expected chain head (`ExpectedChainHash`, performing zero
   store writes on ping) and returns `ManagedReply{ChainHash}`. Any mismatch on
   a reply (`checkReplyChain`) increments the mismatch counter and signals
   `notificationLoopWithDrift` over a non-blocking `driftCh` so resync runs
   serially with `config-changed`. A client whose hub last answered `no-config`
   counts no mismatch and starts no resync until the hub gives another answer.
2. **Hold precedence (`fleet-6`/`fleet-7`):** Before sending any resync fetch,
   the client checks `Diverged(active, baseline)` and never overwrites a local
   edit. Committing any reconstructed diff or full replay still goes through
   `ClientConfig.CommitOver` -> `StageMachineCandidateOver` over
   `activeCheck(decided)` -> `doReload`, so a racing local commit always wins
   and holds.
3. **Diff resync and `Reanchor`:** On mismatch, the client sends
   `ConfigFetchRequest{Version, ChainHash, Resync: "diff"}`.
   - If `req.Version` already matches the hub's active config, `handleCurrentFetch`
     returns `status: "current"` with the expected `chain-hash` (setting
     `reanchor: true` when only the chain head drifted or was uninitialized). A
     non-holding client verifies `FoldFull(activeBytes)` and persists its chain
     anchor locally without sending an extra `config-ack`.
   - Otherwise, `buildDiffOrFullResponse` resolves `req.Version` from hub
     version history and, when `ComputeDiff` reports `worthSending`, returns
     `mode: "diff"` with `base-version`, base64 `diff`, `chain-hash`, and
     `reanchor: true` if the base chain folded from `FoldFull(baseBytes)`
     instead of the prior stored head.
   - The client verifies `VersionHash(activeBytes) == base-version`,
     `FoldDiff(...) == resp.ChainHash`, `ApplyDiff(...)` bounded by
     `rpc.MaxMessageSize`, `VersionHash(reconstructed) == resp.Version`, and
     full YANG validation (`Handler.ValidateRawConfig`) before staging and
     reloading.
4. **Full config replay (preserved):** The hub delivers full configuration
   bytes (`mode: "full"`, `chain-hash = FoldFull(target)`) automatically on
   first boot (`req.Version == ""`), operator revert (`discard-version != ""`),
   missing historical base, oversized or non-UTF-8 diff, or an explicit client
   `resync: "full"` fallback. If a client's diff verification, reconstruction,
   or validation fails, it retries once with `resync: "full"`. If full replay
   also fails, the client sends `ConfigAck{OK: false, RejectKind}` (`"verify"`
   for YANG validation refusal, `"commit"` for staging/commit refusal, or
   `"resync"` for decode/hash mismatch), latches the failed target chain for
   the current connection so subsequent 30-second pings do not loop (cleared on
   reconnect or when the hub publishes a new target), and raises a transient
   warning under `doctor-managed-chain-drift`.
<!-- source: internal/component/managed/hub/managed.go -- HandleConfigFetch, handleCurrentFetch, buildDiffOrFullResponse, ExpectedChainHash, BuildConfigChanged -->
<!-- source: internal/component/managed/hub/managed_serve.go -- handleRequest, handleConfigAck, applyAckChainState, recordAckResyncFailure, clearChainResyncFailure, pushConfigChanged -->
<!-- source: internal/component/managed/chain.go -- ChainAccess, reconstructAndVerifyDiff, checkReplyChain, persistChainState, recordChainDriftFailure -->
<!-- source: internal/component/managed/client.go -- sendPing, handleDriftMismatchWithSampler, applyFullFetched, notificationLoopWithDrift -->

#### Store keys, doctor codes, alarms, and Prometheus metrics

- **Store keys:** The client persists `fleet.ChainState` under
  `meta/managed/chain-state` (`KeyManagedChainState`, Private, 4 KiB) via
  `ChainAccess`, and the hub persists per-client chain state under
  `meta/managed/client/{name}/chain` (`KeyManagedClientChain`, Private, 4 KiB)
  via `managedChainStore`. Both use the daemon's borrowed `storage.Storage`
  handle and decode strictly; unreadable or corrupt keys are never treated as
  absent and heal when the next confirmed full replay overwrites them.
- **Doctor checks and codes:** `CodeDoctorManagedChainDrift`
  (`doctor-managed-chain-drift`, warning) and
  `CodeDoctorManagedChainUnreadable` (`doctor-managed-chain-unreadable`,
  warning) are declared once in `internal/component/managed/hub/doctor_codes.go`
  and reported by `managed-chain` (client post-config),
  `managed-client-chain-drift` (client runtime + transient report-bus warning),
  `managed-chain-drift` (hub runtime), and `managed-chain-unreadable` (hub
  runtime).
- **Hub alarm:** When both diff resync and full replay fail on a non-holding
  device for a non-verify cause (`RejectKind: "resync"` or `"commit"`, or an
  applied chain mismatch), the hub opens `config-resync-failed`
  (**Configuration resync failed**, Warning, caused by `device-offline`; see
  [fleet-alarms.md](fleet-alarms.md)), distinct from `config-rejected`
  (`RejectKind: "verify"`) and `config-diverged` (local hold).
- **Prometheus metrics:** Hub counters `ze_managed_chain_mismatches_total` and
  `ze_managed_chain_resyncs_total{method,result}` (`method`:
  `diff`|`full`|`reanchor`, `result`: `ok`|`failed`), plus client counters
  `ze_managed_client_chain_mismatches_total` and
  `ze_managed_client_resyncs_total{method,result}` (`method`: `diff`|`full`,
  `result`: `applied`|`fallback`|`failed`).
<!-- source: pkg/zefs/keys.go -- KeyManagedChainState, KeyManagedClientChain, ManagedChainStateValueMax, ManagedClientChainValueMax -->
<!-- source: internal/component/managed/hub/managed_chain.go -- ManagedClientChainKey, managedChainStore, ManagedResyncFailure, ManagedChainDoctorEntry, ManagedChainUnreadableEntry -->
<!-- source: internal/component/managed/hub/doctor_codes.go -- CodeDoctorManagedChainDrift, CodeDoctorManagedChainUnreadable -->
<!-- source: internal/component/managed/chain.go -- newClientChainMetrics, NewChainAccess, RecordActiveChainAnchor -->
<!-- source: internal/component/managed/alarm_resync.go -- AlarmKindConfigResyncFailed, registerResyncFailedAlarm, evaluateResyncFailedAlarm -->

### Fleet tasks and change notices

The hub owns a bounded in-memory task store and async ZeFS writer
(`ManagedTaskStore`), a four-worker config-push notification queue
(`takePendingForWorkerWithTime`, `pushPending`), and a 256-transition live
change collector (`ManagedChangeCollector`).

- **Task kinds and state derivation:** Built-in kinds register at startup
  (`defaultTaskKinds`): `config-push`, `divergence-resolution`, `diagnostic-run`,
  `relayed-command`, `rollout-batch`, and `software-update`. Task aggregate
  state is derived from target counts via `DeriveTaskState` (`pending`,
  `running`, `waiting`, `succeeded`, `failed`, `partly-failed`, `canceled`).
  A task is canceled by an operator only when the cancel covered every device of it
  (`CanceledByOperator`). After a cancel of some of its devices, the results of the
  others decide its state.
  Operations on a single device that answer the caller immediately carry
  `AnswersCallerAtOnce` on `RPCRegistration` instead of creating tasks.
- **Bounds and durability:** At most 24 active operator tasks, 8 active push
  tasks (4 open to join within the 5-minute window and 4 closed), 32 waiting push
  tasks, 64 waiting operator tasks, 1..384 finished tasks (`bus hub tasks
  max-finished`, default 200), 512 total (`TasksMax`), 4,096 targets per task
  (200 per diagnostic run or diagnostic/relay retry), and 16 KiB per target answer
  (4 MiB per task, falling back to 1 KiB caps). Sequence numbers reserve
  256-ID blocks via a durable high-water mark (`KeyFleetTaskMark`); store failures
  fall back to `task-x<128-bit>` IDs and set `NotSaved`. The reason of a target is
  cut to 1,024 bytes of JSON text, because a device can choose it.
- **Which tasks a configuration closes:** A configuration write, a device's answer to
  one and the removal of a device close only the targets that wait for a
  configuration version: a push, the retry of a push and a divergence decision
  (`isVersionTrackedTask`). A diagnostic run or a relayed command goes on.
- **Retry:** `RetryTask` copies the failed targets, asks for the right on each device
  with the task store unlocked, because a remote authorizer can be slow, and reads the
  task again before it creates the new one. A device that another retry took meanwhile
  is not retried twice. `FleetTaskRetryRequest.Refuse` refuses the whole retry before
  a task exists. A retried push waits for the version the hub serves the device at that
  moment, and leaves out a device the hub has no configuration for. The stored header
  keeps the action and both versions of a divergence decision, so it can be retried
  after a restart of the hub.
- **Commit attribution and push queue:** `CommitDeviceConfig` places a scoped
  writer mark before calling a write so `observeClientConfigWrite` attributes
  pushes to their operator without blocking commit or delivery. Three of four
  notify workers prefer connected devices heard from within `managedHeardWindow`
  (`takePendingForWorkerWithTime`, `pushPending`), while the fourth serves the
  oldest queued device FIFO; answers carry a 120-second deadline from notice send.
- **Notifications and command surface:** `ManagedChangeCollector` records
  alarm openings/visible recoveries and task completions in a 256-entry ring
  with sealed constant-length cursors and per-device/account drop tracking
  (4,096 devices, 1,024 accounts). `show fleet task` enforces per-device read
  scoping, `can-cancel`/`can-retry` local eligibility, and `AnswerVisibility`.
  The list copies only the tasks the caller may see (`ListSelectedTasks`), and the
  answer about one task copies that task alone (`ListStatus`).
  `request fleet task id cancel/retry` and `request fleet tool id run` enforce
  local and request authorizer rights and record per-device audit entries.
- **Text of a relay task:** The command line of a `relayed-command` task is kept in
  `LabelLine` only, and never in the stored summary, which the task-ended notice
  copies. `show fleet task` adds the line to the summary for an account with the relay
  read right on a device of the task, and shows every other account a note in the place
  of both. Without that right on a device, its answer is withheld, and so is the reason
  of a target that succeeded or failed: the store does not keep whether the device or
  the hub wrote it. Only the hub writes the reason of a target in another state, such as
  a canceled one, so that stays visible.
- **Execution and cancel:** `relayTaskExecution` runs every relay task: a tool run, a
  retry and a label command. Each device has its own context. A cancel stops the
  devices that the account may see, and the work on the others goes on until the task
  ends. The cancel writes the store before it looks for the execution, and the execution
  reads the store after it registered, so a cancel between the two is not lost.
<!-- source: internal/component/managed/hub/managed_tasks.go -- ManagedTaskStore, DeriveTaskState, defaultTaskKinds, RetryTask, CancelTaskForDevices -->
<!-- source: internal/component/managed/hub/managed_tasks_store.go -- Start, Stop, Flush, reserveBlockSync -->
<!-- source: internal/component/managed/hub/managed_tasks_push.go -- CommitDeviceConfig -->
<!-- source: internal/component/managed/hub/managed_serve.go -- takePendingForWorkerWithTime, takePendingForWorker, pushPending, pushDone -->
<!-- source: internal/component/managed/hub/managed_changes.go -- ManagedChangeCollector, RecordAlarmChange, RecordTaskEnded -->
<!-- source: internal/component/managed/cmd_tasks.go -- handleFleetTask, taskKindMetadata, taskCanRetry -->
<!-- source: internal/component/managed/cmd_tasks_actions.go -- handleFleetTaskCancel, handleFleetTaskRetry -->
<!-- source: internal/component/managed/cmd_tasks.go -- buildTaskTargetRow, hubWroteRelayReason -->
<!-- source: internal/component/managed/cmd_tool.go -- handleFleetToolRun, DeviceWideTools, relayTaskExecution -->
<!-- test: internal/component/managed/cmd_relay_task_test.go TestCancelStopsOnlyTheDevicesTheAccountSees, TestCancelBeforeTheWorkStartsIsKept, TestRelayTextNeedsTheReadClass -->

### Fleet audit trail

The hub records centralized fleet operations in an append-only, bounded audit
log stored in its live ZeFS tree. Each entry carries a hub-assigned monotonic
sequence number (`seq`), UTC `event-time` and `receipt-time`, dot-separated
kebab-case `type`, `device`, authenticated `actor` and `surface`, and `outcome`.
Entries also carry optional version references (`version`, `previous-version`),
safe `diagnostic-code`, bounded `summary`, and bounded `metadata`. Entries
never store raw configuration text, secrets, or free-form peer error text.

#### Observation points and producer contract

`ManagedAuditStore` accepts any event whose `type` passes
`ValidFleetAuditEventType`, so future fleet producers (such as templates or
rollouts) emit structured entries beside the operation that owns them. The hub
and managed components emit these built-in event types:

- Session lifecycle: `device.connect` and `device.disconnect` at authenticated
  session admission and close.
- Configuration delivery: `config.fetch` when the hub serves a configuration,
  `config.push` when `config-changed` succeeds, `config.ack` on successful
  application, and `config.reject` on negative or holding acknowledgement (with
  safe rejection classification).
- Hold and divergence resolution: `config.held` when the hub stores a held
  copy, plus `divergence.adopt` and `divergence.revert` when the running hub
  commits an operator decision.
- Offline device mode transitions: `fleet.disable`, `fleet.enable`, and
  `fleet.receipt.gap` ingested from authenticated device receipt batches.
- Hub command relay: `command.relay` emitted for executed and refused relay
  attempts, including pre-dispatch command refusals observed by registered
  commands (`ObserveRelayRefusal`, `RecordRelayRefusal`).
<!-- source: internal/component/managed/hub/audit.go -- ManagedAuditStore, FleetAuditEntry, FleetAuditQuery, ManagedAuditHealth, ValidFleetAuditEventType, FleetAuditQueueSize, FleetAuditPageMaxEntries, NewManagedAuditStore -->
<!-- source: internal/component/managed/hub/managed_relay_refusals.go -- RelayRefusalHourLimit, RelayRefusalMaxTrackedAccounts, relayRefusalRecorder, ManagedObserveRelayRefusal, ManagedRecordRelayRefusal -->
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedAuditQuery, handleFleetAuditReceipts, recordConfigRejectAudit -->

#### Bounded async writer, immutable pages, and retention

`ManagedAuditStore` uses one long-lived writer goroutine that drains a bounded
queue of 1,024 entries (`FleetAuditQueueSize`). Admission is non-blocking so
audit queue saturation or storage errors never stall configuration delivery.
Dropped events increment `QueueDropped` and record their timestamp.

The writer groups rows into immutable ZeFS pages of at most 128 entries
(`FleetAuditPageMaxEntries`) under `meta/fleet/audit/page/{page}`. On each
commit, it writes new pages first and then atomically replaces
`meta/fleet/audit/manifest` with the active page list, sequence bounds, and
device receipt cursors. Queries pin one published generation in memory while
they copy rows. The writer deletes superseded pages only after active readers
unpin the retired generation, and `LoadFromStore` removes orphan pages on
startup. `Stop` closes admission, drains queued events, publishes the final
batch, and joins the writer before the hub closes its store.

Retention is set by `bus hub audit max-entries` (`100..100000`, default
`10000`). Startup reads this ceiling from `ExtractHubConfig`, and an accepted
reload updates it live through `PrepareManagedListenersWithHistoryAlarmsAndAudit`
and `ApplyManagedListeners`, trimming oldest entries on publication.
<!-- source: internal/component/plugin/types.go -- DefaultAuditMaxEntries, MinAuditMaxEntries, MaxAuditMaxEntries, HubAuditConfig, DefaultHubAuditConfig, ValidateHubAuditConfig -->
<!-- source: internal/component/config/loader_extract.go -- ExtractHubConfig, extractHubAuditConfig -->
<!-- source: internal/component/managed/hub/managed_apply.go -- PrepareManagedListenersWithHistoryAlarmsAndAudit, ApplyManagedListeners -->

#### Offline device receipt outbox and write intent

When an operator runs `request fleet disable` or `request fleet enable` on a
device (online or offline), `executeManagedModeChange` writes a recoverable
write intent to `meta/managed/audit-intent` before it updates
`meta/instance/managed`. After the flag write succeeds, it appends one
sequenced receipt to `meta/managed/audit-receipts` under a persistent device
epoch and removes the intent. If a crash interrupts the transition,
`recoverAuditReceiptIntent` compares the intent against `meta/instance/managed`
and either completes the receipt or discards the intent.

The device outbox holds at most 1,024 entries (`FleetAuditReceiptsOutboxMax`).
On overflow, it evicts the oldest entries and retains `lost`, `gap-from`, and
`gap-to`. On each authenticated session, `drainAuditReceipts` sends batches of
up to 32 entries (`FleetAuditReceiptsBatchMax`, each at most 1 KiB, batch
payload bounded by `FleetAuditReceiptBatchBytesMax` = 64 KiB and ack payload by
`FleetAuditReceiptAckBytesMax` = 4 KiB before JSON decoding) over
`fleet-audit-receipts`.

The hub binds `actor` to `device:<name>` and stores the device's local actor
and surface in `metadata`. It deduplicates sequences already committed for that
epoch even after retention pruning, commits entries and cursor in one manifest
write, and returns `AuditReceiptAck`. The device trims its outbox only after a
matching, in-range acknowledgement. Older hubs that answer `unknown method`
leave the outbox untouched and continue config sync.
<!-- source: internal/component/managed/audit_receipts.go -- executeManagedModeChange, recoverAuditReceiptIntent, drainAuditReceipts, auditReceiptOutboxHealth, decodeAuditReceiptAck -->
<!-- source: pkg/fleet/envelope.go -- VerbFleetAuditReceipts, FleetAuditReceiptsOutboxMax, FleetAuditReceiptsBatchMax, FleetAuditReceiptEntryBytesMax, FleetAuditReceiptBatchBytesMax, FleetAuditReceiptAckBytesMax, AuditReceiptEntry, AuditReceiptBatch, AuditReceiptAck -->

#### Doctor codes and authorized query contract

Four doctor codes report audit health and do not fail configuration delivery:

- `doctor-managed-audit-write-failed` (hub, error): failed audit page or
  manifest write. It clears on the next successful write while published rows
  stay readable.
- `doctor-managed-audit-dropped` (hub, warning): hub admission queue overflow
  or a device-reported receipt outbox overflow gap.
- `doctor-managed-audit-corrupt` (hub, warning): unreadable manifest or page
  keys skipped on startup while healthy pages remain readable.
- `doctor-managed-audit-receipt-gap` (device, warning): device receipt outbox
  overflow loss or unreadable outbox key.

`show fleet audit` exposes the published rows newest first across CLI, SSH,
REST, gRPC, MCP, and the web command line. Its `| limit` keys are `actor`,
`cursor`, `device`, `outcome`, `since`, `type` and `until`. `since` and `until`
are inclusive RFC 3339 bounds on `event-time`. Fleet UI-6 consumes this same
authorized query contract. Every query resolves a request-bound
`FleetDeviceScope` against `show fleet device | limit name <device>` before it applies
caller predicates. Restricted callers see only authorized devices and cannot
distinguish denied devices from absent ones: a `| limit device` naming either,
when no row matches, gets the same refusal, which lists up to 16 of the devices
the hub holds that the caller may read. `show fleet audit edge-01` runs as
`show fleet audit | limit device edge-01`, and `type`, `outcome`, `since` and
`until` values are judged by their value kinds before the command runs. The
outcomes are declared once, in the hub package, and every writer of an entry
takes its outcome from there, so the key accepts each outcome the log records
and refuses any other.

One answer holds at most 1,000 entries, or the count `| first <n>` names, which
must be 1 to 1,000. `has-more` says whether older entries match, and when it is
true `cursor` is the `seq` of the last entry. `| limit cursor <cursor>` answers
the entries below that `seq`, so a page neither repeats nor misses an entry when
new entries arrive or the hub restarts between two pages. The caller's scope and
the filters apply again on each page: an operator repeats the filters beside the
cursor. The scan never stops at an old `event-time`, because a device can deliver
an old event late. The hub refuses a cursor that is not a number, and one newer
than every entry the caller may see. It compares with the caller's own entries
and not with the whole log, because a refusal measured on the whole log would tell
a restricted caller how busy the hidden devices are. A caller who sees no entry
gets an empty page for every cursor. A cursor whose entry retention has dropped is
accepted and answers no entry: older entries went first.

When nothing matches and the line names an actor, the hub looks for that actor
among all the entries the caller may see, without the other filters or the
cursor. An actor found there answers an empty page. Any other is refused, and the
refusal lists up to 16 of the actors those entries name. An actor of hidden
entries alone gets the same text as an absent one.

`| count` answers how many entries match, not how many the page holds. It takes
the filters, the cursor and a typed `| first <n>` that come before it. A generic
operator such as `| where` or `| match` runs on the page, so a count typed after
one counts what is left of that page. The cursor belongs to the page as the hub
cut it, before such an operator ran. When `| match` or `| where` leaves rows out
and a `| first <n>` typed after it cuts the rest, the next page starts below rows
the operator never saw.
<!-- source: internal/component/managed/cmd_audit.go -- registerAuditCommands, handleFleetAudit, pageFleetAudit, countFleetAudit, unheldAuditActorRefusal, fleetAuditPageDoc, fleetAuditRow -->
<!-- source: internal/component/managed/hub/audit.go -- Query, Count, CheckCursor, Actors, FleetAuditOutcomes -->
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedAuditQuery, ManagedAuditCount, ManagedAuditActors -->
<!-- source: internal/component/managed/doctor.go -- managedAuditReceiptsDoctorCheck, checkManagedAuditReceipts -->
<!-- source: internal/component/managed/register_doctor_codes.go -- CodeDoctorManagedAuditReceiptGap -->
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedAuditWrite, checkManagedAuditDropped, checkManagedAuditCorrupt -->
<!-- test: test/managed/fleet-audit-log.ci -->
<!-- test: test/managed/fleet-audit-pages.ci -->
<!-- test: internal/component/managed/cmd_audit_test.go TestAuditCommandBounds, TestAuditCommandRestrictedCaller, TestAuditCommandRefusesBadPageAndFilterValues -->
<!-- test: internal/component/managed/hub/audit_test.go TestAuditQueryActorOutcomeCursor, TestAuditCursorScope -->

### Connection Lifecycle

1. Client reads cached config from the local tree (or bootstrap metadata from `ze init` on first boot)
2. Client extracts name, address, port, secret from hub-level `client <name> { }` block
3. Client connects via TLS to hub address
4. Client sends `#0 auth` with token and name
5. Hub validates token against `client` entry nested under the relevant `server` block
6. Client sends `config-fetch` with current version hash (or empty on first boot) and current `chain-hash`
7. Hub reads the client's stored config and computes its version and expected chain hash
8. If versions match: `{"status":"current","chain-hash":"..."}` (with `"reanchor":true` if chain head drifted); if different: deterministic line diff (`mode:"diff"`) when the base version is in hub history and smaller than target, otherwise full config (`mode:"full"`)
9. Client verifies and validates the config, persists it and its chain state, and starts or reloads BGP
10. Heartbeat: `ping {"chain-hash":"..."}` every 30 seconds (10s per-call timeout), timeout after 3 missed (90 seconds); any `chain-hash` mismatch triggers diff-based resync with bounded full-replay fallback
11. On a write through the hub's own store: hub sends `config-changed` to the connected client. See "Config Storage (Hub Side)" for which writes reach that store

Every `config-fetch` the client sends waits at most 30 seconds for its
answer (`configFetchTimeout`): at connect, after a `config-changed`, on the
fetch made again over a local commit, and at first boot. 30 seconds carry the
largest answer, 16 MiB (`rpc.MaxMessageSize`), on a link of about 4.5 Mbit/s.
A fetch at connect that reaches the bound ends the connection, and the client
reconnects with backoff. A fetch after a `config-changed` that reaches it is
logged under `doctor-hub-unreachable`, the connection is kept, and the next
`config-changed` is answered. An answer that arrives after the bound is
dropped, never applied. In both cases the client keeps the configuration it
runs.

This is the one bound of the client's notification loop that is not below the
hub's 10-second bound on a `config-changed` round-trip (`ManagedPushTimeout`),
by design: a bound that short would cut every large configuration on an
ordinary link. The cost is that a `config-changed` the hub sends while a
fetch runs longer than 10 seconds fails on the hub, which closes the
connection; the client fetches again when it reconnects, which delivers the
change that notice announced.
<!-- source: internal/component/managed/client.go -- configFetchTimeout, fetchConfigWithin, FetchConfig, handleConfigChangedRequest -->
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedPushTimeout -->
<!-- test: internal/component/managed/client_fetch_deadline_test.go TestFetchDeadlineAtConnect, TestFetchDeadlineOnNotificationLoop, TestFetchDeadlineDropsLateAnswer, TestFetchAtConnectAfterHubDropsPush -->
<!-- test: internal/component/managed/client_held_test.go TestFetchTimeoutDocumentsPushBoundTradeOff -->

A panic while the hub serves one client ends that client's connection only.
The connection closes, the client's name is released so it can authenticate
again, and the client reconnects under "Reconnect" below; every other client
keeps its connection. The panic is counted in
`ze_task_panics_total{component="plugin",task="managed-client"}`, logged at
ERROR and recorded for `ze show crashes` (`docs/guide/monitoring.md`,
"Contained Panics").
<!-- source: internal/component/managed/hub/managed_serve.go -- handleConn -->
<!-- source: internal/component/managed/hub/panic_guard.go -- managedPanics -->

### Config Change (Two-Phase)

| Phase | Action |
|-------|--------|
| 1. Notify | Hub sends `config-changed {"version":"<new-hash>"}` to connected client |
| 2. Fetch | Client sends `config-fetch {"version":"<new-hash>"}` when ready |
| 3. Validate | Client parses and validates the new config |
| 4. Apply | If valid: stage the config, reload BGP, promote the candidate, send `config-ack {"ok":true}` |
| 5. Reject | If invalid: send `config-ack {"ok":false,"error":"..."}`, keep running |

While the client daemon has a confirmed-commit window open, phase 4 stages
nothing: `wireManagedCommit` (`cmd/ze/hub/managed.go`) refuses the push through
`confirm.WriteOutside` with the window's refusal naming its owner, because the
window's revert would wipe the push, and the client answers
`config-ack {"ok":false}` carrying that refusal. The client keeps its old
version, so a later fetch, on the next `config-changed` or reconnection,
delivers the push again; nothing retries it when the window closes.

Phase 4's stage is guarded. Before its fetch the client read the hash of the
configuration it runs, and it decides to apply the hub's answer over that
version only. `wireManagedCommit` stages through
`storage.StageMachineCandidateOver`, which re-reads the active configuration
under the configuration's writer lock and hands it to the client's check
(`activeCheck`): a configuration that no longer hashes to the version read
before the fetch is refused, and nothing is staged. A local commit that
landed during the fetch therefore wins. The client sends no ack for that
answer and fetches once more, naming the newer edit
(`refetchOverLocalCommit`); that edit differs from its baseline, so the
client holds, sends the hub a copy and acks holding (see "The baseline and
the hold"). The fetch made again never leads to a third: if the store changed
during it too, the client applies nothing, logs that at Info and ends the
connection; the reconnect's fetch decides again over what it then runs. Any other refusal of the stage (a confirmed-commit
window, a candidate already staged, a failed reload) is acked
`config-ack {"ok":false}` with its cause and starts no second fetch.
<!-- source: internal/component/managed/client.go -- holdOrApplyWithDrift, applyFullFetched, activeCheck, refetchOverLocalCommitWithDrift -->
<!-- source: cmd/ze/hub/managed.go -- wireManagedCommit -->

A client whose running configuration differs from its baseline fetches and
then goes no further: it does not validate or apply what the hub returned. It
holds, and answers `config-ack {"ok":false}` with the hold text (see "The
baseline and the hold").
<!-- source: internal/component/managed/client.go -- fetchAgainstBaselineWithMode, holdFetched -->

A configuration that fails phase 3 is refused with a fixed text in the ack,
because the validation error can quote the configuration and its secrets. The
error stays in the client's own log, on a line under
`doctor-managed-config-refused`. The client also raises a warning under that
code, which names the refused version and not the error. The warning clears when
a configuration from the hub next passes validation, or when the hub answers
`current` or `no-config`.
<!-- source: internal/component/managed/handler.go -- ValidateRawConfig, ValidateConfig, clearConfigRefused -->
<!-- source: internal/component/managed/client.go -- applyFullFetched, handleCurrentFetchResponse -->

The client controls timing. A router in the middle of graceful restart or convergence is not forced to reload.

### A hub with no configuration for the client

A hub can admit a client and have no configuration for it. It then answers the
`config-fetch` with `status: "no-config"`, a reason and its text. This is an
answer and not an error, and a running client waits (`answeredNoConfig`):

- It keeps the configuration it runs. It applies, stores and acknowledges
  nothing.
- It keeps the session: the heartbeat, the reports and the samples run as after
  any other answer.
- When it runs a local edit, it sends the hub its copy (`config-held`), unless
  the answer's `held-version` names that copy already. The hub's operator can
  adopt it.
- It logs one line and raises one warning under
  `doctor-managed-config-waiting`, with the reason, the text and the label. A
  later answer with the same reason and label adds nothing.
- A chain hash that differs in a reply starts no resync and is no drift: the hub
  offers no configuration to converge to.
- It fetches again at the next `config-changed`. A notice that arrives while a
  fetch waits for its answer is read after that answer, so it fetches again.
- When the fetch after a `config-changed` gets no answer, it ends the session, and
  its reconnect fetches again. Its heartbeat starts no resync, so nothing else
  would fetch what the hub announced.
- An edit made on the device while it waits reaches the hub at its next fetch.

A first start gets the same answer and has nothing to run, so it waits in
another way (see "A first start that waits").

No hub sends this answer yet: a hub with no configuration for a client answers the
fetch with an error. A running client then ends the session and tries again, after a
delay that grows to a minute. A first start ends with that error.

Any other answer to a fetch ends the wait and clears the warning. So does the
end of the session: the next session's first fetch says again whether the client
waits.
<!-- source: internal/component/managed/client_wait.go -- answeredNoConfig, startConfigWait, endConfigWait -->
<!-- source: internal/component/managed/chain.go -- startWait, endWait, waits, checkReplyChain -->
<!-- test: internal/component/managed/client_wait_test.go TestClientWaitsInSession, TestClientWaitUploadsHeld, TestClientWaitWarningOnce, TestClientWaitAfterFailedDiff, TestClientWaitNoResync, TestClientWaitEndsOnAnUnansweredNotice -->

---

## Client Startup Sequence

### First Boot (After `ze init`)

`ze init --managed` has stored identity, managed flag, hub address and secret in the tree. No config exists yet.

| Step | Action |
|------|--------|
| 1 | `ze start` |
| 2 | Read store: `meta/instance/name`, `meta/instance/managed`=true, `meta/managed/hub/address`, `meta/managed/hub/token`, `meta/managed/hub/ca` or `meta/managed/hub/trust`. A flag or its env var replaces the stored value. A value neither gives stops the start with an error naming it |
| 3 | Connect to hub, authenticate it (see "First start trust"), then authenticate to it, all within `ze.managed.connect.timeout` (default 5 seconds) |
| 4 | Fetch config (includes `server local { }` + `client edge-01 { }` + `bgp { }`), within the fetch's own 30-second bound (see "Connection Lifecycle"), not the connect bound. A hub that does not answer in time ends the first start with the fetch's deadline error, and nothing is written. A hub that answers `no-config` makes the first start wait (see "A first start that waits") |
| 5 | Write config to the local tree |
| 6 | Start local hub server for plugins, start BGP |

The store now has the cached config. On subsequent boots, the config itself provides hub connection info.

### A first start that waits

When the hub answers the first fetch with `no-config`, `ze start` does not end. It
waits until the hub has a configuration for the device:

- It prints on standard error why the hub has none, with the reason, its text and
  the label that is not set, and the command to run on the hub. It prints the same
  reason once for each session.
- It keeps the session. It sends the heartbeat itself, answers the hub's `ping`,
  and refuses with an error a request it does not know, as a running client does.
- It fetches again at each `config-changed`, and names no version. When that fetch
  gets no answer, it ends the session.
- When the session ends, for any cause, it says so and connects again, with the
  delay of a running client (see "Reconnect"). A hub that refuses the login or
  presents a certificate the device cannot verify is tried again too.
- It writes no configuration, no baseline and no chain anchor. It starts no
  daemon, and sends no report and no `config-ack`. An SSH login or a web page is
  therefore not available on the device while it waits.

Two things end the wait, which has no time limit. The first is an answer other than
`no-config`: the device checks it as it checks any first fetch, and starts with the
configuration or refuses the start. The second is SIGINT or SIGTERM, and `ze start`
then exits with code 0. A stop wins over a configuration that arrives with it.

A stopped wait leaves no part of a configuration, so the next `ze start` is a first
start again. It does keep the certificate authority it accepted at first use (see
"First start trust").

The waiting process holds the lock of the store. Stop it before a command that
writes the store, such as `ze init --managed --force`.
<!-- source: internal/component/managed/first_wait.go -- FirstWait, Run, waitIn, answerWhileWaiting, reconnect -->
<!-- source: cmd/ze/ze_core_start_wait.go -- waitForFirstConfig, cancelOnSignal -->
<!-- source: cmd/ze/ze_core_start.go -- fetchInitialConfig, cmdStartManaged -->
<!-- test: internal/component/managed/first_wait_test.go TestFirstWaitStaysInSession, TestFirstWaitConnectsAgain, TestFirstWaitStops -->
<!-- test: cmd/ze/ze_core_start_bootstrap_test.go TestFirstStartWaits, TestFirstStartWaitRefusesABrokenConfig -->

### Subsequent Boots

| Step | Action |
|------|--------|
| 1 | `ze start` (no flags) |
| 2 | Read cached config from the local tree |
| 3 | Start local hub server (from `server local { }` block) |
| 4 | Extract name, address, port, secret from hub-level `client <name> { }` block |
| 5a | **Connection succeeds:** fetch latest config, persist it if newer, reload BGP if changed |
| 5b | **Connection fails:** start BGP from cached config, reconnect in background |

### Startup Matrix

| Hub | Cached config | Behavior |
|-----|--------------|----------|
| Reachable | Any | Fetch from hub, update the store, start BGP |
| Reachable, answers `no-config` | Exists | Start from cached config, stay connected and wait |
| Reachable, answers `no-config` | Missing | Stay connected and wait, with nothing started (see "A first start that waits") |
| Unreachable | Exists | Start from cached config, reconnect in background |
| Unreachable | Missing | First boot after init: exit with error (hub required) |

### Reconnect

| Parameter | Value |
|-----------|-------|
| Initial delay | 1 second |
| Backoff multiplier | 2x |
| Maximum delay | 60 seconds |
| Jitter | 10% random |

The delay starts again from its initial value when the hub answers the
session's first fetch, and not at the login. A hub that admits a client and
then fails is therefore dialed less and less often. A first start that waits uses
the same delays. Before it waits, a failure ends the start and nothing is tried
again.

| How the session's first fetch ends | The delay |
|------------------------------------|-----------|
| The hub answers it: a configuration, `current` or `no-config` | Starts again, whether the client then applies, holds, refuses or waits |
| Two local commits race it, or the applied configuration changes the hub address | Starts again. The new hub address is dialed at once |
| The hub answers it with an error | Keeps growing |
| It passes its 30-second bound, or the connection is lost before the answer | Keeps growing |
| The hub refuses the login, as for a name already connected | Keeps growing |
| None is sent, because the client cannot read what it runs or its baseline | Unchanged. The session stays open |
<!-- source: internal/component/managed/client.go -- RunManagedClient, runConnection, fetchAnswered -->
<!-- source: internal/component/managed/reconnect.go -- newBackoff, Next, Reset -->
<!-- test: internal/component/managed/reconnect_test.go TestBackoffResetsOnAnsweredFetch, TestBackoffKeepsGrowingWhenHubRefusesName, TestBackoffDoublesOverUnansweredSessions -->

---

## Configuration

### YANG Structure

| Path | Type | Description |
|------|------|-------------|
| `bus/hub` | container | Hub transport, managed listeners, client connections, metric history, and alarm settings |
| `bus/hub/server` | list, keyed by name | Hub server instances (TLS listeners) |
| `bus/hub/server/<name>/ip` | string | Listen address |
| `bus/hub/server/<name>/port` | uint16 | Listen port |
| `bus/hub/server/<name>/secret` | string (min 32 chars) | Shared secret for plugins connecting to this server |
| `bus/hub/server/<name>/certificate` | string (`pki-certificate`) | Optional PKI certificate served by the managed-client listener |
| `bus/hub/server/<name>/client` | list, keyed by name | Accepted remote managed clients |
| `bus/hub/server/<name>/client/<name>/secret` | string (min 32 chars) | Per-client auth token |
| `bus/hub/server/<name>/client/<name>/label` | list, keyed by key | Operator labels (`key` + `value`, max 32 per client) |
| `bus/hub/client` | list, keyed by name | Outbound hub connections |
| `bus/hub/client/<name>/address` | string | Remote hub address |
| `bus/hub/client/<name>/port` | uint16 | Remote hub port |
| `bus/hub/client/<name>/secret` | string (min 32 chars) | Auth token |
| `bus/hub/client/<name>/source-address` | `source-address-value` (`ip-address` or `auto`) | Required local source IP for outbound hub connections, or `auto` (`0.0.0.0` and `::` refused) |
| `bus/hub/client/<name>/ca` | string (`pki-ca`) | Optional PKI CA entry anchoring the hub certificate |
| `bus/hub/client/<name>/relay-profile` | string | Optional authorization profile for the commands the hub runs on this device: defined under `system authorization`, or the built-in `admin` or `read-only`. Absent grants none. An unknown name, one of more than 256 bytes and one with a character that does not print are refused at commit; a start keeps the leaf with the client block and reports `doctor-managed-relay-profile-invalid` (see "What a device lets its hub run" and "Hub-side command relay") |
| `bus/hub/history` | container | Managed device metric sampling and hub-side history store settings |
| `bus/hub/history/interval` | uint32 (`0..3600`, default `60`) | Advertised sample report interval in seconds (`0` disables sampling) |
| `bus/hub/history/retention-days` | uint8 (`1..7`, default `7`) | Maximum coarse history retention in days |
| `bus/hub/history/device-budget-bytes` | uint64 (`4096..max`, default `1048576`) | Hard persisted byte cap per managed device |
| `bus/hub/history/hub-budget-bytes` | uint64 (`4096..max`, default `2147483648`) | Hard total persisted byte cap across the hub |
| `bus/hub/alarms` | container | Hub-derived fleet alarm thresholds, delays, same-device cause hiding (`hidden-behind` and `\| hidden true\|false`), and episode history retention ([fleet-alarms.md](fleet-alarms.md)) |
| `bus/hub/alarms/offline-delay` | uint32 (`1..86400`, default `300`) | Grace delay in seconds after declaration or disconnect before opening `device-offline` |
| `bus/hub/alarms/resource-cpu-percent` | uint8 (`1..100`, default `90`) | CPU usage percent threshold at or above which sustained readings open `resource-high` |
| `bus/hub/alarms/resource-memory-percent` | uint8 (`1..100`, default `90`) | Memory usage percent threshold at or above which sustained readings open `resource-high` |
| `bus/hub/alarms/resource-storage-percent` | uint8 (`1..100`, default `90`) | Storage usage percent threshold at or above which sustained readings open `resource-high` |
| `bus/hub/alarms/resource-duration` | uint32 (`1..86400`, default `300`) | Sustained duration in seconds at or above threshold before opening `resource-high` |
| `bus/hub/alarms/software-behind-versions` | uint16 (`1..1000`, default `1`) | Minimum ordered versions behind the newest estate release before opening `software-behind` |
| `bus/hub/alarms/retention-days` | uint8 (`1..30`, default `7`) | Maximum closed alarm episode history retention in days |
| `bus/hub/alarms/max-episodes-per-device` | uint16 (`1..512`, default `512`) | Maximum closed alarm episodes retained per managed device |
| `bus/hub/alarms/max-episodes-hub` | uint32 (`1..65536`, default `65536`) | Maximum closed alarm episodes retained across the hub |
| `bus/hub/audit` | container | Hub-side centralized fleet audit log retention settings |
| `bus/hub/audit/max-entries` | uint32 (`100..100000`, default `10000`) | Maximum centralized fleet audit entries retained on the hub |
| `bus/hub/tree-view` | list, keyed by name (max 32) | Ways to group the devices in the tree of the fleet pages. Only a build with the fleet interface has it ([fleet-interface.md](fleet-interface.md#the-tree-views-of-a-hub)) |
| `bus/hub/tree-view/<name>/title` | string (`1..64`), required | Text of the view in the menu above the tree |
| `bus/hub/tree-view/<name>/level` | leaf-list (1 to 8 keys) | Label keys to group by, from the top of the tree down, or `version`, `state` or `group` |
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container bus -->
<!-- source: internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang -- tree-view -->

### Client Side

Two sources of hub connection info, used at different stages:

| Stage | Source | Contains |
|-------|--------|----------|
| First boot (after `ze init --managed`) | Store metadata | `meta/instance/name`, `meta/managed/hub/address`, `meta/managed/hub/token` |
| Subsequent boots | Cached config | `client <name> { address; port; secret }` block |

The cached config takes over once fetched. Metadata from `ze init` bootstraps the first fetch.

CLI flag overrides (optional, for troubleshooting). `--server`, `--name` and
`--token` replace the matching value of the hub-level `client` block, on a
first boot and on a client that holds a cached config alike, and they keep
replacing it in every config the hub pushes while the daemon runs. They replace
a value and never stand in for the block: a config with no hub-level `client`
block connects to no hub whatever the flags say.
<!-- source: cmd/ze/ze_core_start.go -- hubClientEndpoint -->
<!-- source: cmd/ze/ze_core_dispatch.go -- zeParseGlobalFlags -->

| Flag | Env var | Description |
|------|---------|-------------|
| `--server <host:port>` | `ze.managed.server` | Override hub address |
| `--name <name>` | `ze.managed.name` | Override client name |
| `--token <token>` | `ze.managed.token` | Override auth token |
| `--connect-timeout <dur>` | `ze.managed.connect.timeout` | Bound on the dial and TLS handshake of each connection to the hub, and at first start on the authentication too (default: 5s). Every configuration fetch, the first one included, has its own 30-second bound instead (see "Connection Lifecycle"). A value that is not a duration is refused |
| (none) | `ze.managed.tls.insecure` | Skip server certificate verification (development only) |

### First start trust

First boot has no config, so it can name no `pki ca` entry. What authenticates
the hub then is what `ze init --managed` was told, in this order:

| `ze init --managed` was given | The first connection | Every later connection |
|-------------------------------|----------------------|------------------------|
| `--hub-ca <file>` | Verified against that root. A hub it did not issue is refused before the secret is sent | Verified against the same root, unless the config names a `ca` |
| `--hub-trust-first-use` | Whoever answers on the hub address is believed once. The hub MUST present a certificate authority after its certificate, and its certificate MUST verify against that authority for the hub's name; otherwise the connection is refused before the secret is sent. The authority is stored in `meta/managed/hub/ca` and printed with its SHA-256 | Verified against the stored authority. First use never happens twice: a client holding a root ignores the trust key |
| neither | Verified against the system CA pool, which a hub serving a certificate from its own authority fails. `ze.managed.tls.insecure` turns verification off for development | The config's `ca`, or the system pool |

The stored root stays the client's anchor after the first fetch whenever its
config names no `ca`, so a fleet provisioned with `--hub-ca` or first use needs
no `pki ca` block in each client's config. A `ca` named in the config wins
over it. `ze init --managed --force` replaces the stored root.

Trust on first use is for a network the operator trusts at provisioning time.
It moves the question "is this my hub" from every connection to the first one,
and it does not answer it: compare the printed SHA-256 with the hub's root
(`ze show pki local-ca pem` on the hub) to answer it.

The authority of a first use is stored once the first fetch gave a configuration
that matches its version and chain hash. A first start that waits stores it before
the wait, so its next connection is verified against it and is no second first use.
A first fetch that fails or gets no answer stores nothing: the next start is then
the first use.
<!-- source: cmd/ze/ze_core_start.go -- fetchInitialConfig, managedBootstrap -->
<!-- test: cmd/ze/ze_core_start_bootstrap_test.go TestFirstStartWaits, TestFirstStartKeepsNoTrustWithoutAnAnswer -->

For first use to have an authority to keep, the hub presents its root after
the certificate it issues. A client that already holds the root ignores it. A
hub that serves a named certificate (`certificate <name>`) presents what the
operator stored under that name, and first use works against it only when that
chain ends in the issuing authority.
<!-- source: cmd/ze/ze_core_start.go -- readManagedBootstrap, fetchInitialConfig, keepHubRoot, storedHubRoot -->
<!-- source: internal/component/managed/tls.go -- clientTLSConfig, FirstUseTLSConfig, presentedAuthority -->
<!-- source: internal/component/managed/hub/managed_serve.go -- withAuthority -->

Priority: CLI flag > env var > config block > store metadata. Store metadata
is read for the hub address, name and secret only while no config is cached.

---

## Security

| Concern | Mitigation |
|---------|-----------|
| Token per client | Each client has its own secret; token bound to name at auth |
| Token in config | Tree frame files are 0600 and directories 0700; token not logged |
| TLS MITM | TLS 1.3 minimum. The client authenticates the hub before it sends its token, against the certificate authority its `ca` leaf names, the root its store holds, or the system CA pool. It also refuses a chain that breaks one of the [path rules](pki/pki-store.md#certification-path-rules) of RFC 5280 Go leaves out, on first use too. See "Hub certificate and client trust" below and "First start trust" above. Trust on first use believes the first answerer once, by the operator's explicit choice at `ze init`. `ze.managed.tls.insecure` turns verification off and is for development only. |
| Client impersonation | Per-client secret + name binding; one connection per name |
| Config isolation | Client can only fetch its own config (name implicit from auth session) |
| Multiple servers | Different secrets for different trust levels (local vs. remote) |

### What a device lets its hub run

The device decides what its hub may run on it. A device that started managed
answers `relay-command` and judges each command as this section describes.

**The grant.** `ResolveRelayGrant` reads `relay-profile` from the first `client`
block, the hub the device connects to. The name must be a profile the
configuration may use, and not one Ze reserves. In every other case the grant is
empty, and the device refuses the command before it binds a profile. The device
binds the granted profile on its committed local authorizer (`committedLocalIdentity`),
so a RADIUS or TACACS+ server is never asked and staged candidate reloads during
listener migration cannot change active relay rights. The device reads the grant
and the profile again for each command, from the configuration it runs at that
moment. A grant that a reload removed therefore admits no new command. When an
accepted reload changes or removes `relay-profile`, any command still running under
the withdrawn grant is canceled immediately (`CancelWithdrawn`), and the heartbeat
ping loop wakes at once (`WakePing`) so the hub learns the updated grant without
waiting for the next timer interval. An unsuccessful reload leaves the prior grant
and any running commands intact.
<!-- source: cmd/ze/hub/managed_relay.go -- wireManagedRelay, liveRelayGrant, relayLocalAuthorizer -->
<!-- source: cmd/ze/hub/managed_owner.go -- managedClientOwner.onReload -->
<!-- source: internal/component/managed/relay_pool.go -- RelayPool.CancelWithdrawn -->
<!-- test: cmd/ze/hub/managed_relay_test.go TestLiveRelayGrantFollowsTheConfiguration, TestWireManagedRelay, TestRelayLocalAuthorizerIgnoresStagedCandidate, TestOwnerOnReloadCancelsWithdrawnAndWakesPing -->

**The advertisement.** The `relay` field of `config-fetch` and `ping` states the
grant to the hub. The field informs the hub and authorizes nothing. It carries the
name of the profile, so a name has at most 256 bytes and only characters that
print. The configuration check refuses any other name. The hub client of a running
daemon states the grant at each fetch and at each ping (`ClientConfig.RelayGrant`),
so a change reaches the hub with the next ping. A declared device with no usable
`relay-profile` states `none`, and the hub opens the alarm `relay-not-granted` for
it. The first fetch of a device that has no configuration never states a grant.

**Execution.** The reader of the connection checks each `relay-command` and gives
it one of four slots. It never waits, so a slow command delays neither a
`config-changed` nor a ping. A worker then judges the command, runs it on the
dispatcher every surface of the device uses, and writes the answer:

- The four slots belong to the daemon and not to a connection (`RelayPool`). A hub
  that connects again gets no more. A daemon that starts no hub client has no
  worker.
- A command with no free slot is refused at once. So is a command whose `id` a
  command that still runs has, and a message the device cannot read. The session
  goes on.
- A command gives its slot back when its answer was written, and its handler and
  each plugin command it forwarded returned.
- Sixteen refusals and answers to a cancel can wait to be written. A hub that sends
  more while it reads no answer loses its connection.
- The device answers `run`, `monitor`, `complete`, and `help`, each after it
  judged the grant.

**The end of a command.** `relay-cancel` ends the command with that `id` on the same
connection, and no other. The device answers `ok` also when no command has the `id`
any more. The command and its slot then end apart from each other:

- The hub gets one last line. The worker writes it when the command returned. When
  the command has not returned one second after the cancel (the stop grace), the
  control worker of the session writes it instead, and later lines of the worker are
  dropped. A command that finished before it noticed the cancel keeps its answer.
- Go cannot stop a function that does not return. Such a command keeps its slot, also
  when the hub connects again or the device leaves and rejoins the fleet. The refusal
  of the next command says how many slots are held this way. That refusal, and the last
  line of a command that did not stop, name
  `show system goroutines | limit mode blocked`, and say that a restart of `ze` ends a
  command that never returns. The device raises `doctor-command-handler-hung` for each,
  and `show fleet | status` counts them in `relay-held`.
- The end of the session cancels its commands and waits for them at most the stop
  grace. A daemon that stops waits once more, at most as long. A command that still
  runs after that ends with the process. It cannot reach the store: a store that was
  closed refuses each access with `fs.ErrClosed`. A command that hangs while it holds
  a lock of the store is the exception. The close of the store waits for that lock with
  no bound, and so does a hub client that is writing a configuration.
- A panic in the work of a command ends that command only: in the judgment, in the
  handler, in the rows of its answer, and in what it does after its answer. The hub
  gets an error that names the crash record and never the text of the panic.

**A hub that reads nothing.** The hub has 10 seconds to take each line of an answer,
the bound of a ping. The answers of several commands take turns, one line at a time,
and the time a line waits for the lines of other commands does not count: a hub that
reads slowly but steadily keeps its connection (`relaySession.send`). After the 10
seconds the device closes the connection, because a part of the line may be written.
When the client itself is ending, a line that still waits behind another write is
dropped and the connection stays open: the client may be writing the acknowledgement
of a configuration, and it closes the connection after that. A write that the hub does
not take in time closes the connection then too, because nothing can follow a part of a
line, and TLS takes no write after one that timed out.
<!-- source: internal/component/managed/relay.go -- RelayDaemon, startRelaySession, relaySession, send -->
<!-- source: internal/component/managed/relay_operation.go -- relayOperation, relayStop -->
<!-- source: internal/component/managed/relay_pool.go -- RelayPool, relaySlots, relayStopGrace -->
<!-- source: internal/component/managed/relay_panic.go -- relayPanics -->
<!-- source: cmd/ze/hub/managed_owner.go -- managedClientOwner -->
<!-- test: internal/component/managed/relay_test.go TestRelayGrantAndHubScope, TestRelayAdmissionAndCancel -->
<!-- test: internal/component/managed/relay_pool_test.go TestRelayHungHandler, TestRelaySlowHub, TestRelayHubReadsNothing -->
<!-- test: cmd/ze/hub/managed_relay_test.go TestOwnerSharesRelaySlots -->
<!-- source: pkg/fleet/relay.go -- RelayAdvertisement, ValidRelayProfileName, RelayProfileNameMax -->
<!-- source: internal/component/managed/client.go -- ClientConfig, FetchConfig -->
<!-- source: internal/component/managed/relay_profile.go -- judgeRelayProfile -->
<!-- test: internal/component/managed/relay_profile_test.go TestRelayProfileValidation -->

**The bounds.** A relay message and an operation have these bounds:

| What | Bound |
|------|-------|
| Encoded output of one operation | 4 MiB |
| One line of the relay on the session | 1 MiB |
| Command line | 64 KiB |
| Text of one `relay-event` | 16 KiB |
| Detail of the last `relay-event` | 1,024 bytes |
| Name of the hub user | 128 bytes |
| Duration of one operation | 5 minutes |

The device enforces both output byte bounds (`RelayOutputBytesMax` = 4 MiB per
operation, `RelayFrameBytesMax` = 1 MiB per wire frame), the hub-supplied
operation deadline (`RemainingMilliseconds`, capped at `RelayDurationMax` =
5 minutes), and the local dispatcher's builtin handler limit or plugin-declared
command limit (`InvocationWatch`). When the 4 MiB cumulative cap fires mid-stream
or an execution limit expires while rows are streamed, records already sent are
preserved and the stream ends with a truncated error terminator naming the
limit.

**Device audit and ordered grant publication.** Every `relay-command` attempt
that passes wire framing — admitted or refused at admission or before dispatch —
writes one `command.relay` audit entry (`audit.ActionCommandRelay`) via the
daemon's audit recorder (`RelayDaemon.Audit`), carrying the operation ID, hub
actor, hub address, class, granted profile, registered command name (without
arguments), outcome, and a bounded sanitized reason. On reload acceptance,
`acceptPublished` calls `managedClientOwner.publishGrant(tree, configOrder)`
under `mu` alone (never `op`), rejecting out-of-order stale reads so a concurrent
hub push or SIGHUP reload cannot overwrite a newer grant.
<!-- source: pkg/fleet/relay.go -- RelayOutputBytesMax, RelayFrameBytesMax, RelayCommandBytesMax, RelayEventTextMax, RelayEventDetailMax, RelayActorMax, RelayDurationMax -->
<!-- source: internal/core/audit/action_command_relay.go -- ActionCommandRelay -->
<!-- source: internal/component/managed/relay_operation.go -- relayOperation.Write, startDeadline, relayLimitRefusal, recordDeviceRelayAudit -->
<!-- source: cmd/ze/hub/managed_owner.go -- managedClientOwner.publishGrant -->
<!-- test: pkg/fleet/relay_test.go TestRelayPayloadsOnTheWire, TestRelayAdvertisementValidate, TestRelayRequestValidate, TestRelayEventValidate, TestRelayBoundsFitOneFrame -->
<!-- test: internal/component/managed/relay_test.go TestRelayAnswerBounds, TestRelayDispatcherLimit, TestRelayAuditAndCapabilities -->
<!-- test: internal/component/managed/hub/managed_relay_test.go TestRelayAuditAndCapabilities -->
<!-- test: cmd/ze/hub/managed_owner_relay_test.go TestRelayGrantPublication -->

**The class.** The operator of the hub types `run` or `operate` before the
command. The class can only take away from what the profile allows:

| Class | What it lets through to the profile |
|-------|-------------------------------------|
| `run` | A command the device's own dispatcher resolved as one that only reads |
| `operate` | Every command |
| None, or one the device does not know | Nothing |

Help runs nothing, so the class does not limit it: `help` describes every command
the profile allows, one that changes the device included.

A command that only a plugin declares needs `operate`, because a plugin does not
say which of its commands only read. The class limit is an authorizer in front of
the profile (`relayAuthorizer`), so it also judges a command that another one
starts, such as the line after `system dispatch command`. It has no
`BindProfiles`, so no later step can take the limit off.

**The name.** Every command of the hub runs under one reserved name, which no
login can hold and no policy grants anything. The surface of the command is
`fleet-relay`. The name of the operator on the hub never decides anything on the
device.

**Before dispatch.** The device also refuses, in both classes:

- a command that keeps a session open, one that a plugin declared included
- a command of the private configuration workspace of one user (`request config
  artifact`, `show config artifact` and `delete config artifact`): all commands of
  a hub have the same name here, so its operators would share one workspace
- a command that would send a command to another device
- `| save`, which would write a file on the device
- a line it cannot read

A refusal of the class names the command to type on the hub, with `operate`. A
refusal of the profile is the one a local user with that profile gets. When a
refusal hides a secret value of the command, its fix says to type that value again.

**What the handlers refuse.** Some changes could end the management of the device,
and the hub could not undo them. The handlers of these changes refuse the hub,
whatever the grant and the class are. A user of the device can still make them:

- `request fleet disable`
- a write or a removal, with `update data key` or `delete data key`, of a key that
  holds how the device follows its hub: `meta/instance/managed`, the name of the
  device (`meta/instance/name`), whether the local administrator is turned off
  (`meta/instance/admin-disabled`), and every key under `meta/managed/`
- a removal, with `delete data key`, of a part of the local administrator's login
  (`username`, `password` and `authorized-keys` under `meta/auth/local/`). A device
  that lost its hub would have no way in
- a restore of the whole store (`request data restore path <file> full`). It also
  replaces the managed flag, the address of the hub and the secret for it

**What the grant includes.** A profile that allows `request shutdown` or `request
halt` also lets the hub stop Ze. Somebody must then start it on the device.

**What outlasts the grant.** A profile that allows `update data key` also allows a
write of the local administrator's login: the name, the password and the SSH keys
(`username`, `password` and `authorized-keys` under `meta/auth/local/`). What the hub
wrote still works after the grant is removed. A value the device cannot read, such as
a password that is no hash, leaves the device with no local administrator.
<!-- source: internal/component/managed/relay_grant.go -- RelayGrant, ResolveRelayGrant -->
<!-- source: internal/component/managed/relay_authorizer.go -- relayAuthorizer, RelayClass, bindRelayProfile, relayCommandKind -->
<!-- source: internal/component/managed/relay_command.go -- AdmitRelayCommand, RelayCommand, isRelayedCall -->
<!-- source: internal/component/managed/hub/relay_surface.go -- RelaySurface -->
<!-- source: internal/component/managed/cmd_fleet.go -- handleFleetDisable -->
<!-- source: internal/component/config/storage/cli/data_rpc_relayed.go -- hubLinkKeys, hubLinkFromHubError, localLoginFromHubError, fullRestoreFromHubError -->
<!-- source: pkg/zefs/keys.go -- KeyInstanceManaged, KeyLocalAdminPassword -->
<!-- test: internal/component/managed/relay_authorizer_test.go TestRelayAuthorizerInterfaces, TestRelayNestedCommandIsLimited, TestRelayNestedRelayIsRefused, TestResolveRelayGrant, TestAdmitRelayCommandRefusals, TestRelayRefusalSaysAValueIsHidden -->
<!-- test: internal/component/config/storage/cli/data_rpc_relayed_test.go TestManagedFlagRefusedToAHub, TestLocalLoginRemovalRefusedToAHub, TestFullRestoreRefusedToAHub -->
<!-- test: internal/component/managed/cmd_relay_test.go TestRelayedFleetDisableRefused -->
<!-- test: cmd/ze/hub/relay_authority_test.go TestRelayGrantOnTheLiveLocalAuthorizer -->

### Hub-side command relay

An operator on the hub runs single-device finite commands via
`request fleet command device <name> run "<line>"`,
`request fleet command device <name> operate "<line>"`, and
`request fleet command device <name> help ["<line>"]`, group reads via
`request fleet command label <k=v> run "<line>"` (`ExecuteRelayGroupRead`),
live monitors via `monitor fleet command device <name> run "<line>"`, or consumes
the exported per-device dispatcher (`NewDeviceDispatcher` /
`NewServerDeviceDispatcher`), which presents the same `plugin.CommandDispatcher`
contract used by web and CLI consumers.

- **Admission and visibility:** `ManagedServer.RelayExecute` (and
  `ManagedRelayExecute`, plus `ManagedRelayHelp` / `ManagedRelayComplete`) checks
  caller identity, rejects nested relays (`RelaySurface`), enforces device
  visibility (`AuthorizeFleetDevice`) and class authorization
  (`AuthorizeFleetRelayClass`, projected locally via `aaa.FleetRelayClassTokens`),
  resolves the connected session without holding `s.mu` across I/O, and fails
  fast if the device's `ManagedRelayState` is `ManagedRelayUnsupported` or
  `ManagedRelayUnknown`. Streaming-only commands are refused on finite and group
  paths before dispatch, directing the caller to `monitor fleet command`. Single-device
  `run`, `operate`, and `help` declare `AnswersCallerAtOnce: true` (answering
  the caller directly with `command.relay` audit records instead of opening a
  task), while `label run` (`AnswersCallerAtOnce: false`) fans out read-only
  operations (max 8 in-flight) and answers in sorted device-name order. It opens its
  `relayed-command` task before it asks the first device, so the task can be read and
  canceled while it runs, and it is refused, asking no device, when the task cannot
  start (24 active operator tasks) or the hub cannot record it in its store. The rows kept for the caller never exceed 4 MiB
  while the devices answer (`relayGroupAnswers`): rows past the limit are omitted from
  the end of the name order, and a device whose row is already omitted is not asked. A
  device whose answer was partial, cut or broken off is not `done`, in its row and in
  the task. All handlers set `HandlerTimeout` (`5m10s`) above the relay deadline plus
  grace.
- **On-request completion and help:** Hub path values (`CompleteRelayDevices`,
  `CompleteRelayLabels`) answer directly from hub state with zero device RPCs and
  exclude reserved verbs (`run`, `operate`, `help`). Inner-line Tab or `?` completion
  is requested on demand (`CompleteOnRequest: true`, `ArgumentCommandLine: true`),
  bounded to `HubRelayCompletionTimeout` (2 seconds) with fire-and-forget
  `relay-cancel` on timeout or wedged writes and zero hub audit entries on pre-send
  refusals. `SanitizeRelayCompletions` rejects lists above 1,024 entries, drops
  empty/over-long (>256B)/non-UTF-8/non-printable values, and clears invalid
  summaries before label completion prefixes `<device>: `.
- **Bounds and early detach:** The hub enforces at most 4 in-flight operations
  per device (`HubRelayMaxPerDevice`) and 64 across the hub (`HubRelayMaxTotal`),
  refusing excess requests immediately without blocking config pushes. While
  draining streamed or document answers via `MuxConn.CallAnswer`, the hub
  counts the bytes of the records itself and detaches immediately past
  `fleet.RelayOutputBytesMax` (4 MiB), sends `relay-cancel`, frees its slot,
  and preserves complete pre-cap records alongside a truncation fault. It also
  detaches when the records take more than 16 MiB of its memory
  (`hubRelayHeldBytesMax`), where each record counts 96 bytes beside its own, so
  a device cannot fill the hub with tiny rows. Run, help, completion and the
  opening of a monitor share this drain (`drainRelayRecords`). Caller
  cancellation and session disconnect end waiting operations cleanly within the
  wait grace.
- **Monitor output:** `RelayMonitor` never returns while a write to its consumer
  runs (`monitorWriter`), because the API and the interactive session close their
  stream when it returns. A monitor whose consumer takes nothing for
  `HubRelayMonitorStallTimeout` (10 seconds) is canceled on the device and gives
  its slot back at once. The call then waits for its consumer to take the text,
  cancel or disconnect, as every other streaming handler does.
- **Text for a terminal:** The hub removes the control characters of monitor text and
  of the errors and warnings of `run`, `operate` and `help`, all but newline and tab,
  so a device cannot send raw escape sequences to the operator's terminal
  (`monitorTerminalText`, `relayDeviceText`). Rows and documents stay as the device
  sent them, because they are JSON, which escapes those characters. `| text` and
  `| table` remove them when they print a value (`terminalText`).
- **Audit and device-name guard:** Every hub attempt writes one
  `command.relay` (`FleetAuditCommandRelay`) entry carrying `op-id` (matching
  the device's `ActionCommandRelay` entry when sent), device, actor, surface,
  outcome (`success`, `denied`, `error`), relay command path, and class, with
  no inner command arguments. Only a complete answer is a `success`: one that
  failed, was cut or was broken off is an `error` with its reason
  (`recordRelayVerdict`). Both hub admission refusals and pre-dispatch
  command refusals (`ObserveRefusal` on `run`/`operate`) flow through
  `relayRefusalRecorder`, listing at most 24 entries per account per hour (with
  `refusal-limit-until` on the 24th) and emitting one summary entry on expiry or
  `ManagedServer.Stop` before `ManagedAuditStore.Stop` (and sharing one overflow
  bucket past 256 tracked accounts). Hub-wide entries without a device name are
  visible only when `AllowsHubScope` passes for every known device (`KnownDevices`).
  The YANG `relay-device-name` typedef refuses
  `run`, `operate`, and `help` (case-insensitive) with `invert-match` so an
  action keyword cannot collide with a device name.
<!-- source: internal/component/aaa/command_args.go -- FleetRelayCommandBase, FleetRelayClassTokens -->
<!-- source: internal/component/managed/hub/fleet_visibility.go -- FleetDeviceScope.AllowsRelayClass, AuthorizeFleetRelayClass, FleetDeviceScope.AllowsHubScope -->
<!-- source: internal/component/managed/hub/audit.go -- FleetAuditCommandRelay, FleetAuditOutcomeDenied, FleetAuditOutcomes -->
<!-- source: internal/component/managed/hub/managed_relay.go -- ManagedRelayExecute, ManagedServer.RelayExecute, HubRelayMaxPerDevice, HubRelayMaxTotal -->
<!-- source: internal/component/managed/hub/managed_relay_refusals.go -- RelayRefusalHourLimit, relayRefusalRecorder, ManagedObserveRelayRefusal, ManagedRecordRelayRefusal -->
<!-- source: internal/component/managed/cmd_relay.go -- registerRelayCommands, observeRelayCommandRefusal, NewDeviceDispatcher, NewServerDeviceDispatcher -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- relay-device-name, relay-command-line -->
<!-- source: cmd/ze/hub/relay_completion.go -- relayCommandCompleter, relayCommandHelper -->
<!-- test: internal/component/aaa/local_scope_test.go TestFleetRelayClassTokens -->
<!-- test: internal/component/managed/hub/fleet_visibility_test.go TestFleetRelayClassCheck, TestFleetHubScope -->
<!-- source: internal/component/managed/hub/managed_relay_monitor.go -- ManagedServer.RelayMonitor, monitorWriter, monitorTerminalText -->
<!-- test: internal/component/managed/hub/managed_relay_test.go TestRelayAdmissionAndCancel, TestRelayAnswerBounds, TestRelayAuditAndCapabilities -->
<!-- test: internal/component/managed/hub/managed_relay_bounds_test.go TestRelayMonitorJoinsItsWrite, TestRelayMonitorTextIsSafeForATerminal, TestRelayRecordsAreBoundedInMemory, TestRelayIncompleteAnswerIsAudited -->
<!-- test: internal/component/managed/hub/managed_relay_refusals_test.go TestRelayRefusalRecorder -->
<!-- test: internal/component/managed/cmd_relay_test.go TestRelayCommandGrantAndHubScope, TestRelayCommandObserverAndRefusalAudit, TestRelayGroupResult -->
<!-- test: cmd/ze/hub/relay_refusal_audit_test.go TestRelayRefusedLineAudit -->
<!-- test: test/web/completion-path-value.wb -->
<!-- test: test/managed/fleet-command-relay.ci -->

### Hub certificate and client trust

The hub serves the pki store certificate its server block names:

```
bus {
    hub {
        server central {
            ip 0.0.0.0;
            port 1791;
            certificate fleet-hub;
            client edge-01 { secret "..."; }
        }
    }
}
```

The name wins whenever it is set. An unresolved name leaves the affected
listener down. With no `certificate`, the listener serves a leaf issued by the
daemon's [local CA](pki/pki-store.md). Boot retains the same CA for plugin TLS
and for every unnamed managed listener, including one added on reload. The
managed registry prepares a leaf when it has a serving address. The listener
reissues the leaf as it ages, and a restart mints another leaf. Clients that
trust the same CA keep working. All server blocks that accept managed clients
must agree on the named certificate when they specify one.

At startup an unresolved certificate leaves the managed server built with
nothing bound and each affected address reported unbound in doctor. Use
`edit pki certificate <name>` to supply the leaf, matching private key and chain
for the configured name, or remove the `certificate` leaf, and commit: the
reload binds the addresses and serves the configured certificate without a
restart. While the name remains unresolved, any reload that still names it is
refused at the certificate gate.

If the selected CA is unavailable, unnamed managed addresses stay unbound
and doctor reports the cause and repair. The managed registry remains running
so a reload can select a valid named certificate. A CA that fails to issue a
verifiable leaf reports its signing error on each affected address. Repair
the selected pair and restart to use it. `ze show pki local-ca pem` exports
the public issuer retained by the daemon for comparison with the root clients
trust.

Config reloads update the managed client set, serving addresses and managed
certificate without restarting the hub. At the certificate gate before any
consumer applies, `runReloadContext` calls `prepareManagedReload`
(`PrepareManagedListeners`), which resolves the candidate's named chain or
prepares an issued leaf covering loopback and every explicit serving host. An
unresolved name, an unusable pair or a failed leaf replacement for a serving
named chain refuses the candidate whole and restores the previous PKI store
(`restorePKIAfter`). After candidate promotion, `ApplyManagedListeners` installs
the prepared certificate source before binding added addresses, admits newly
declared clients, closes sessions of removed clients or clients whose secret
changed, and closes removed addresses. Existing sessions on unchanged listeners
keep their sockets and the certificate they negotiated; the next handshake
presents the new certificate. If leaf issuance fails for an added host while
already serving the issued leaf, the existing leaf stays and the added address
is left unbound and reported in doctor.
Changing the `pki local-ca` selection requires an explicit start.

<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer, prepareManagedReload -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/managed/hub/managed_apply.go -- PrepareManagedListeners, ApplyManagedListeners -->

A client authenticates the hub in one of two ways:

| The hub certificate | The client configuration |
|---------------------|--------------------------|
| Comes from a CA in the client's trust store | Nothing. Verification against the system CA pool is the default |
| Comes from a private CA, or from the hub's own authority | `ca`, naming a `pki ca` entry that holds the issuing root |

```
pki {
    ca fleet-hub-root {
        certificate "MIIB...";
    }
}

bus {
    hub {
        client edge-01 {
            address 10.0.0.1;
            port 1791;
            secret "...";
            ca fleet-hub-root;
        }
    }
}
```

`ze show pki local-ca pem` on the hub prints its authority root, which is where
the operator copies it from. The root is public material: the command prints the
certificate, its subject and its expiry, and the private key has no accessor.
The `certificate` leaf of a `pki ca` block takes that PEM document as it stands,
in quotes, headers and line breaks included. Base64 DER is read too, so a config
written before is unchanged. Then name that block from `ca`.

The anchor is the ISSUER, so a hub that presents a new certificate after a
restart stays reachable with no client change. A hex fingerprint could not do
that: it named one certificate and died with it. Ze no longer accepts the
`certificate-fingerprint` leaf, and a config still carrying it is refused with
an error naming `ca <pki-ca-name>` as the replacement.

The client sends its token only after the handshake, so a certificate the client
cannot authenticate ends the connection before the token is written. When a
running client fails before authentication succeeds, it classifies the failure
by step and x509/TLS error type, attaches the doctor code and fix to its
reconnect warning, and reports the failure to its daemon owner so `ze doctor`
(the runtime `hub-session` check) surfaces `doctor-hub-certificate-unverified`
(unknown issuer, hostname mismatch, validity dates, a chain that breaks a
certification path rule, or undefined `pki ca`),
`doctor-hub-handshake-failed`, or `doctor-hub-auth-rejected`. A
[path rule](pki/pki-store.md#certification-path-rules) refusal keeps the fix the
rule names, such as reissuing a CA certificate, in both the doctor row and the
warning, because `ze init` cannot repair the hub's chain. On the hub, a
connection that terminates with a certificate-rejection TLS alert is recorded
under `doctor-managed-certificate-refused` per remote address alongside any
devices last seen from that address; any other pre-identification handshake
failure is recorded under `doctor-managed-client-rejected`. Both sides clear
their failure state as soon as a session authenticates.
<!-- source: internal/component/managed/hub/managed_serve.go -- managedCertificate, managedLeafHosts -->
<!-- source: internal/component/managed/tls.go -- clientTLSConfig, ClientTLSConfig -->
<!-- source: internal/component/managed/session_failure.go -- classifySessionFailure, HubSessionFailure -->
<!-- source: internal/component/managed/client.go -- logReconnectWarning -->
<!-- test: internal/component/managed/session_failure_path_rules_test.go TestPathRuleRefusalGivesItsOwnFix -->
<!-- source: internal/component/managed/hub/managed_doctor.go -- isCertRejectionAlert, recordCertRefused, recordUnidentified -->
<!-- source: internal/component/pki/show.go -- handleShowPKILocalCAPEM -->
<!-- source: internal/component/config/retired.go -- retiredKeywords, RetiredKeywordHint -->

---

## What's New vs. Reused

| Component | Status |
|-----------|--------|
| Hub TLS listener | Reuse as-is (now per `server` block) |
| Hub auth (`#0 auth`) | Extend: per-client secret lookup under `server` block |
| Hub MuxConn | Reuse as-is |
| Hub live tree | Shared Storage handle (client configs are entries) |
| `ze data rm` | Reuse as-is, with the hub stopped: a running hub refuses the removal of a client config, which is a configuration key |
| Named `server`/`client` hub blocks | **New:** replaces flat `listen`/`secret` fields |
| `config-fetch` / `config-changed` RPCs | **New:** hub-side handlers |
| Config change watcher | Hub notifies on stored config writes |
| Managed client component | Connection, fetch, cache, reconnect |
| `ze start` managed mode | Detect managed mode from store metadata or cached config |

---

## Non-Goals

| Not included | Why |
|-------------|-----|
| New server component | Hub already exists; extend it |
| Special metadata keys for the running hub connection | Config declares the hub connection; the `meta/managed/hub/` address and secret bootstrap the first start only. The stored root is the exception: it anchors the hub whenever the config names no `ca` |
| Multi-hub replication | One hub sufficient; HA via client cached config |

---

## Implementation

Reference spec: `plan/spec-fleet-config.md`

| Package | Purpose |
|---------|---------|
| `pkg/fleet/` | Shared types: version hash, SHA-1 hash chain, deterministic line diff/patch, config envelope, RPC verbs |
| `internal/component/managed/hub/` | Hub extensions: named server/client blocks, per-client auth, config-fetch diff/full handler, per-client chain store |
| `internal/component/managed/` | Client: connection manager, reconnect, heartbeat, hash-chain resync, status and doctor checks |
| `cmd/ze/main.go` | cmdStart() extended for managed mode detection + CLI flag overrides |
<!-- source: internal/component/managed/hub/ -- hub server infrastructure -->
<!-- source: internal/component/config/storage/ -- shared live-store interface -->
