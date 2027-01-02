# Fleet Configuration

One Ze, the hub, holds the full configuration of every other Ze, the managed
clients. Each client connects to the hub over TLS, fetches its own
configuration and applies it. When you change a client's configuration on the
hub, the hub tells that client, and the client fetches and applies the change.
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer -->
<!-- source: internal/component/managed/client.go -- RunManagedClient -->

> **Status:** Implemented (Experimental / post-release). Fleet Management
> ships as an Experimental capability.
> The hub serves each client its configuration, and a client fetches, applies,
> caches, and reconnects.

```
        Hub                                Managed clients
    ┌──────────────┐                    ┌─────────────┐
    │ ze           │ ◄──── TLS ──────── │ ze  edge-01 │
    │              │                    └─────────────┘
    │ client-edge-01.conf               ┌─────────────┐
    │ client-edge-02.conf ◄─── TLS ──── │ ze  edge-02 │
    └──────────────┘                    └─────────────┘
```

What you get, and what you do not:

| Fleet configuration does | Fleet configuration does not |
|--------------------------|------------------------------|
| Keep one full configuration for each client, on the hub | Build a configuration from a template: each client has its own file |
| Push a change to the one client it belongs to | Roll a change out to a group of clients in stages |
| Track each device's state, labels, version, inventory, health, 7-day metric history, alarms, and fleet audit log (`show fleet devices`, `device`, `health`, `sample`, `alarm`, `audit`) | Automatically enroll undeclared devices, acknowledge or silence alarms, or replace Prometheus for arbitrary metrics and long-term retention |
| Keep a client running when the hub is down | Run a device without its hub-served or cached configuration |

This guide follows the order of a first deployment:

1. [Set up the hub](#1-set-up-the-hub)
2. [Write each client's configuration](#2-write-each-clients-configuration)
3. [Provision a client](#3-provision-a-client)
4. [Start the client](#4-start-the-client)

Then the daily work: [change a client's configuration](#change-a-clients-configuration),
[what happens when the hub is down](#when-the-hub-is-down),
[how a client leaves and rejoins the fleet](#leave-and-rejoin-the-fleet),
[what to do when a client holds](#when-a-client-holds) and
[troubleshooting](#troubleshooting). The [reference](#reference) is at the end.

## 1. Set Up the Hub

The hub is an ordinary Ze. It becomes a hub when one `server` block of its
configuration lists the clients it accepts. The `site` label in this example
identifies the site of `edge-01`.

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
            client edge-01 {
                secret "edge-01-secret-of-at-least-32-chars";
                label site { value lon; }
            }
            client edge-02 { secret "edge-02-secret-of-at-least-32-chars"; }
        }
    }
}
```
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- bus hub server client label -->

Three rules apply to this block:

- **One entry and one secret for each client.** The name is the client's
  identity. The secret belongs to that name only: the hub refuses it under
  another client's name. A secret has 32 characters or more.
- **The clients need their own port.** The first `server` block is the one the
  hub's local plugins use. The block that lists clients is a different block
  with a different port, `1791` here.
- **A client connects to the block that lists it.** With two blocks that list
  clients, the hub refuses a client on the address of the other block. List a
  client under both blocks if it must reach both.
  Give the client the same labels under both blocks. The hub counts that
  client once toward its limit of 4,096 distinct devices.
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedListener, handleConn -->
<!-- source: internal/component/plugin/doctor/check_managed_listener.go -- diagnoseManagedListener -->
<!-- source: internal/component/config/loader_extract.go -- readManagedClientLabels, managedClientLabelAgreement -->

Changes to a hub's managed listener addresses, certificate, or client
declarations (including adding or removing clients, rotating secrets, and
updating labels) apply on live reload (`commit` or SIGHUP) without restarting
the hub:

- Adding a client lists it at once (never connected) and admits it on its first
  connection.
- Removing a client closes its active session during the reload and keeps its
  recorded history marked `removed` with `removed-at`; its config file and any
  held divergence record stay intact.
- Changing a client's secret closes its active session so it reconnects with the
  new secret.
- Changing `bus hub server <block> certificate` (or renewing its material in
  `pki`) presents the new certificate from the next handshake without closing
  sessions already open; an undefined certificate name refuses the reload and
  keeps the running configuration.
- Changing `bus hub allow-from` or `deny-from` (or a referenced
  `policy address-group`) swaps the source-access policy atomically on the
  running hub listeners without rebinding or closing open sessions
  (`ze_plugin_hub_source_refused_total`); Ze's own forked plugins on loopback
  remain always admitted. See [Service source access lists](../source-access-lists/index.md).

<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer, prepareManagedReload -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/managed/hub/managed_apply.go -- PrepareManagedListeners, ApplyManagedListeners -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/plugin/ipc/source_access.go -- forkedPluginSources, SetListenerSourceAccess -->

Start the hub with `ze start`. A managed listener with no configured
`certificate` uses this daemon's local CA. Export that CA's public certificate
for provisioning in step 3.

```bash
ze show pki local-ca pem > hub-root.pem
```

Ze keeps the default authority in its store. To retain the same CA when
moving a hub to another host, select a protected directory with the existing
matching certificate and key. Use the public certificate for clients. If the
listener names a `certificate`, provide the CA that issued that named
certificate instead. See [Local certificate authority](../configuration-model/index.md#local-certificate-authority).

<!-- source: internal/component/pki/show.go -- handleShowPKILocalCAPEM -->
<!-- source: internal/component/managed/hub/managed_serve.go -- managedCertificate -->

## 2. Write Each Client's Configuration

The hub stores one full configuration for each client, under the name
`client-<name>.conf`. Write it as you write any Ze configuration, and add the
`client` block that tells the client where its hub is:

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

The `client` block must be there. The name and the secret are the ones in the
hub's `client edge-01` entry. The required `source-address` is the address the
client connects from, and `auto` lets the operating system choose it. A client that applies a configuration with no
`client` block stops following its hub.
<!-- source: internal/component/managed/client.go -- adoptEndpoint -->

Give the file to a running hub, on the hub's own host:

```bash
ze data import client-edge-01.conf
```

The hub keeps it as a new version of that client's configuration. It refuses a
name that has no `client` entry in step 1, because no client would fetch it.
<!-- source: internal/component/config/storage/cli/main.go -- importConfigsThroughDaemon -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- handleDataConfigUpdate, unservedClientRefusal -->

## 3. Provision a Client

On the new client, `ze init --managed` asks for what the first start needs.
It asks for the usual SSH login, then for three things about the hub:

| Prompt | What to enter |
|--------|---------------|
| `name` | The client's name on the hub, `edge-01` |
| `hub address` | The hub's address and port, `10.0.0.1:1791` |
| `hub token` | The secret of this client's entry on the hub |

You also choose how the client makes sure that it talks to your hub and not
to something else. The client checks the hub before it sends its secret.
Choose one of these:

| Choice | Command | When to use it |
|--------|---------|----------------|
| Give the hub's root | `ze init --managed --hub-ca hub-root.pem` | The safe choice. Copy `hub-root.pem` from step 1 to the client first |
| Trust on first use | `ze init --managed --hub-trust-first-use` | When you cannot copy a file to each device, and you trust the network during provisioning |
| Neither | `ze init --managed` | Only when a public certificate authority issued the hub's certificate |

**Give the hub's root.** The client checks every connection, the first one
included, against that root. It refuses a hub that the root did not issue.

**Trust on first use.** The first start accepts the hub that answers, one
time. It keeps the certificate authority that this hub presents and prints
its SHA-256. It checks every later connection against the authority it kept.
To be sure of what it kept, compare the printed SHA-256 with the hub's root.
First use never happens a second time. To trust a different hub, run
`ze init --managed --force` again.

With either choice, the client keeps the root in its store. Its configuration
then needs no certificate settings at all.

When the hub address is written as a hostname (for example
`hub.example.net:1791`), supply a first-start DNS server with
`--system-name-server` (or `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER`):

```bash
ze init --managed --hub-ca hub-root.pem \
    --system-name-server "192.0.2.53 source-address auto"
```

Ze never reads `/etc/resolv.conf` at runtime. Without a DNS server (and when
the hub is a hostname), `ze init --managed` refuses and shows both ways out:
write the hub's IP address, or pass `--system-name-server`. Ze stores the
first-start server in `meta/managed/hub/dns-server` and uses it only during the
first configuration fetch; after that fetch, the device uses the DNS servers of
its own configuration (or learned servers, overridable via
`--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER`).
<!-- source: internal/plugins/init/main.go -- managedInitFromFlags, runInitPublishedProfile -->
<!-- source: internal/component/managed/tls.go -- clientTLSConfig, FirstUseTLSConfig -->
<!-- source: pkg/zefs/keys.go -- KeyManagedFirstStartDNS -->

To provision with no prompt, give the seven answers on standard input:

```bash
echo -e "admin\nsecret\n127.0.0.1\n2222\nedge-01\n10.0.0.1:1791\nedge-01-secret-of-at-least-32-chars" \
    | ze init --managed --hub-ca hub-root.pem
```

The seven lines are: SSH user, SSH password, SSH address, SSH port, client
name, hub address, hub token.

## 4. Start the Client

```bash
ze start
```

On this first start the client connects to the hub, checks it, fetches its
configuration, checks the configuration, keeps a copy and starts. Every later
start is the same command.

You can leave the hub address and the token empty at `ze init`. Then give them
at the first start. The flags go before `start`:

```bash
ze --server 10.0.0.1:1791 --token "edge-01-secret-of-at-least-32-chars" start
```

If `--server` or a previously provisioned store names the hub by hostname
without a stored DNS server, pass `--system-name-server` before `start` (the
refusal prints the exact command without requiring a new `ze init`):

```bash
ze --system-name-server "192.0.2.53 source-address auto" start
```

When the first start lacks a value, it stops and names the value and the flag
that gives it.

A hub can answer that it has no configuration for this client. `ze start` then
prints the reason, stays connected and waits. Correct the cause on the hub: the
client starts by itself when the hub has a configuration for it. Press Ctrl+C to
stop the wait. No configuration was written, and `ze start` asks the hub again.
With `--hub-trust-first-use`, the client keeps the authority it accepted. If that
was the wrong hub, run `ze init --managed --force` again before `ze start`.

A hub of this version does not send that answer yet. When it has no
configuration for the client, it answers with an error, and the first start
stops with it. Give the hub the client's configuration, then run `ze start`
again.
<!-- source: cmd/ze/ze_core_start.go -- cmdStartManaged, readManagedBootstrap, fetchInitialConfig -->
<!-- source: cmd/ze/ze_core_start_wait.go -- waitForFirstConfig -->

## Change a Client's Configuration

Edit the client's file and give it to the running hub again:

```bash
ze data import client-edge-01.conf
```

The hub tells `edge-01` at once. The client then does four things:

1. It fetches the new configuration.
2. It checks it with the same checks as `ze config validate`.
3. It applies it.
4. It tells the hub the result.

A client that refuses the configuration keeps the one it runs. The hub shows
the refusal and its reason in `show doctor`.

A change made on the client while it fetches yours is kept. The client
applies your configuration only over the one it ran when it fetched. When its
configuration changed in between, it applies nothing, fetches once more, and
holds (see "When a Client Holds").
<!-- source: internal/component/managed/client.go -- holdOrApplyWithDrift, activeCheck, refetchOverLocalCommitWithDrift -->

A change reaches the client it belongs to and no other. To change ten
clients, import ten files. A client that is not connected gets the change the
next time it connects.

When the client's previous version exists in the hub's versioned history and a
line diff is smaller than the full file, the hub sends a deterministic line
diff (`mode: "diff"`) instead of re-sending the entire configuration. Both ends
fold each applied change into a persistent 40-hex SHA-1 configuration hash
chain and compare their chain heads on every managed reply, including the
30-second heartbeat (`ping`). If a non-holding client disagrees with its hub,
it requests a diff-based resync and falls back once to full configuration
replay if the diff cannot be verified or validated; first boot, operator
revert, missing base history, and oversized diffs always deliver the full
configuration. A client that holds a local edit never auto-resyncs over its
change.
<!-- source: internal/component/managed/hub/managed_serve.go -- NotifyConfigChanged, pushConfigChanged, handleRequest -->
<!-- source: internal/component/managed/hub/managed.go -- HandleConfigFetch, buildDiffOrFullResponse -->
<!-- source: internal/component/managed/client.go -- fetchAndProcess, sendPing, handleDriftMismatchWithSampler, applyFullFetched -->
<!-- source: pkg/fleet/chain.go -- FoldFull, FoldDiff -->
<!-- source: pkg/fleet/diff.go -- ComputeDiff, ApplyDiff -->

**To move a client to another hub, or to change its secret,** change the
`client` block in its configuration. The client applies the configuration and
reconnects with the new values. It needs no restart. Change the secret in the
hub's `client` entry at the same time, or the client cannot come back.
<!-- source: internal/component/managed/client.go -- adoptEndpoint -->

**To restore a client's configuration from a backup,** on a running hub:

```
request data restore path /var/backups/edge-01.zefs config client edge-01
```

The hub pushes the restored configuration as it pushes any change. If the
hub does not serve that client, the refusal names the missing entry under
`bus hub server`. The hub also refuses before staging if the configuration
requires saved IRR records or firewall DNS answers. To include those records,
run `ze request fleet disable` on the client, stop Ze there, then restore the
backup on the client with `ze data restore <file> config`.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- restoreSelectedConfigFromSource -->

**To edit with the configuration editor,** on the hub's own host, in the
folder that holds the hub's store (its `ze.config.dir`):

```bash
ze config edit client-edge-01.conf
```

The command opens the store of the folder its path names, so a bare name
typed in another folder finds no store there.
<!-- source: internal/core/resolve/resolve.go -- StoreDir -->

The editor runs inside the running hub. When you commit, the hub records a new
version of that client's configuration and pushes it to the client, as it
pushes an import. The file must exist first: give the hub the first version
with `ze data import`.

The hub refuses to open the editor on the configuration of a client that its
own configuration does not declare, as it refuses to import one. Add the
`client` entry to the hub first. The client does not have to be connected: a
client that is away gets the change the next time it connects.
<!-- source: cmd/ze/hub/session_factory.go -- undeclaredClientSessionRefusal -->

The history of a client's configuration uses the same name:

```bash
ze config history client-edge-01.conf
```

`ze config archive <name>` is not per client: it asks the running hub to
archive its own configuration to the named destination, and it refuses a
configuration name after the destination.
<!-- source: internal/component/config/cli/cmd_edit.go -- runStoredEditor -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: internal/component/cli/editor_commit.go -- publishCommitted -->
<!-- source: internal/component/config/cli/cmd_history.go -- config history command -->
<!-- source: internal/component/config/cli/cmd_archive.go -- config archive command -->

## When the Hub Is Down

A client does not need its hub to run.

| Situation | What the client does |
|-----------|----------------------|
| The hub goes down while the client runs | It keeps its configuration and tries the hub again |
| The client starts and the hub is down | It starts from the copy it kept, and tries the hub in the background |
| The hub comes back | The client reconnects and fetches the configuration if it changed |
| The first start, with no copy yet, and the hub is down | It stops with an error: it has no configuration to run |
| The hub goes down while a first start waits for a configuration | It keeps waiting and tries the hub again |

The client waits 1 second before the first new attempt, then twice as long
each time, up to 60 seconds. The wait starts again from 1 second once the hub
has answered the client's request for its configuration. A hub that accepts the
connection and answers nothing, or answers with an error, does not shorten it.
<!-- source: internal/component/managed/client.go -- fetchAnswered -->
<!-- source: internal/component/managed/reconnect.go -- newBackoff -->
<!-- source: internal/component/managed/client.go -- RunManagedClient -->

### Correcting a Missing DNS Server on a Managed Client

If a managed client's fetched configuration names its hub (or another server) by
hostname with no usable DNS server, the hub connection fails with
`doctor-dns-no-server` and retries until a server is configured or learned.
Because the device follows a hub, its store freezes local commits until it
leaves the fleet. While the hub connection still works, add
`system name-server` in the device's configuration on the hub so there is no
divergence to adopt. When the hub itself cannot be resolved, run the five lines
printed by `ze show doctor` at the operational prompt:

```text
request fleet disable
configure
set system name-server 192.0.2.53 source-address auto
commit now
run request fleet enable
```

If your SSH session opens directly in configuration mode
(`environment ssh login-mode`), prefix the first line with `run `
(`run request fleet disable`) and omit `configure`.

After `run request fleet enable`, the client resolves the hub and reconnects
without a restart. Because its local configuration now differs from the hub's
copy, it holds (`doctor-managed-diverged`). On the hub, find the device's
version with `show fleet divergence | limit name edge-01` and adopt it so the
hub does not overwrite the fix:

```text
update fleet divergence name edge-01 adopt version <device-version>
```
<!-- source: internal/component/config/system/dns_no_server.go -- RefuseNoServerLookup, DNSNoServerDiagnostic -->
<!-- source: internal/core/network/source/refusal.go -- NoServerError, ClassifyDaemonNoServer -->

## Leave and Rejoin the Fleet

A client can leave its fleet and rejoin it. Neither command changes the
client's configuration, and neither needs a restart of a client that was
started as a managed client.

### Leave the Fleet

On the client:

```bash
ze request fleet disable
```

The command does two things, in this order:

1. It stores `meta/instance/managed` as `false`.
2. It closes the connection to the hub, and answers when the connection is
   closed. If the client was applying a configuration from the hub at that
   moment, it applies that configuration first.

The client keeps running the configuration it has. What the hub writes for
that client after this does not reach it.

The command needs no hub. It works when the hub cannot be reached, when the
client has no connection, and when the client's configuration names no hub.
It also works when the client is stopped: it stores the flag, and the next
`ze start` starts the client outside the fleet.
<!-- source: internal/component/managed/cmd_fleet.go -- disableOnDaemon, disableStopped, changeFleetLocal -->
<!-- source: cmd/ze/hub/managed_owner.go -- managedClientOwner, stopWith, join -->

### Rejoin the Fleet

On the client:

```bash
ze request fleet enable
```

The command stores `meta/instance/managed` as `true`. What happens next
depends on the client:

| The client | What the command does |
|------------|-----------------------|
| Runs, and was started as a managed client | It starts the hub connection at once, from the configuration the client runs at that moment. The client does not restart |
| Runs, and was started outside the fleet | It stores the flag only. The answer says that the hub connection starts at the next `ze start` |
| Is stopped | It stores the flag. The next `ze start` starts the client as a managed client |

The command is refused, and the flag stays as it was, while the client's
configuration has no `client` block. Such a client has no hub to follow. Add
the block to the client's configuration on the hub, then run
`ze init --managed --force` on the client.

What a client does after it rejoins depends on what happened while it was
away:

- Nobody changed the client. It follows its hub: it fetches the hub's
  configuration, and applies it if it is a different one.
- The client was changed. It holds, and `ze doctor` on the client reports
  `doctor-managed-diverged` with the two ways to end the hold. See
  [When a Client Holds](#when-a-client-holds).
<!-- source: internal/component/managed/cmd_fleet.go -- enableOnDaemon, enableStopped, requireDeclaredHub, noDeclaredHub -->
<!-- source: cmd/ze/hub/managed_owner.go -- managedClientOwner, startWith -->
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline -->

### See Where a Client Stands

```bash
ze cli -c "show fleet | status"
```

The answer says whether the client is managed, which hub its configuration
names, and the two hashes that decide a hold. Three fields describe the hub
connection of a running client:

| Field | Value | Meaning |
|-------|-------|---------|
| `client` | `running` | The client is connected to its hub, or tries to connect |
| `client` | `stopping` | `request fleet disable` is closing the hub connection. The status does not wait for the close |
| `client` | `stopped` | The client was started as a managed client and makes no attempt to connect: it left the fleet, its configuration names no hub, or its hub block could not be read at start |
| `client` | `not-started` | The client was started outside the fleet. A hub connection starts only at its next `ze start` |
| `connection` | `connected`, `not-connected` | Whether the hub accepted the client and that connection is still open |
| `holding` | `holding`, `not-holding` | Whether the client took nothing from its hub at its last fetch |
| `chain-hash` | `<40-hex>`, `none` | The client's persisted or runtime SHA-1 configuration hash chain head (`meta/managed/chain-state`), or `none` before an anchor is recorded |
| `chain-state` | `in-sync`, `mismatched`, `uninitialized`, `no-daemon` | Whether the client's hash chain agrees with its hub (`mismatched` when resync failed to converge) |
| `last-resync` | `none`, `diff`, `full-replay` | How the client applied its most recent hub-driven configuration change in this daemon run |
| `relay-grant` | `granted`, `not-granted` | Whether the configuration the client runs lets its hub run commands on it |
| `relay-profile` | `<profile>`, `none` | The authorization profile that limits those commands |
| `relay-held` | `0` to `4` | How many commands of the hub were ended and have not stopped. Each keeps one of the four places for commands of the hub until it stops. `ze show system goroutines \| limit mode blocked` on the client shows what they wait for, and a restart of `ze` ends them |

A client that was started outside the fleet says `not-granted`, `none` and `0`.

When no daemon runs on the client, `client`, `connection`, `holding`,
`chain-state`, `relay-grant`, `relay-profile` and `relay-held` say `no-daemon`, `last-resync`
says `none`, and `chain-hash` still reports the persisted chain head from the
store (or `none`).

Use the two commands to leave and to rejoin. Another write of
`meta/instance/managed`, with `update data key` or `ze data write`, decides
the next start and does not close a connection that is open.
<!-- source: internal/component/managed/cmd_fleet.go -- daemonClientReport, reportOf, noDaemonReport, readFleetStatus -->
<!-- source: internal/component/managed/chain.go -- ChainStatus, ChainStateInSync, ChainStateMismatched, ChainStateUninitialized, ChainStateNoDaemon, LastResyncNone, LastResyncDiff, LastResyncFullReplay -->
<!-- source: internal/component/managed/client.go -- RunManagedClient -->

## When a Client Refuses Your Change

A managed client takes its configuration from its hub. While it is managed,
it refuses a change that you make on the client itself, with the daemon
running or stopped. The refusal reads:

```
the configuration was not changed: this device is managed by a hub
local changes are frozen while it follows a hub, so that a hub push cannot overwrite one
fix: request fleet disable
```
<!-- source: internal/component/config/storage/freeze.go -- ErrConfigFrozen, refuseFrozenConfigLocked -->

A commit in the editor, an SSH configuration upload, an import, a restore and
a rollback all give this problem, reason and fix, and the fix is always the
last line. Some of them
put the command or the step that failed in front of the first line, for
example `write candidate:`.

With the daemon stopped, `ze config rollback <N> <file>` is the exception: it
rolls back the file it names on disk and does not touch the stored
configuration, so it is not refused. A configuration read from a file is
never frozen.
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- daemonConfigImportRefusal -->
<!-- source: cmd/ze/hub/config_upload.go -- Upload -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- rollbackStoredConfig, storedRollbackRefusal, cmdRollbackThrough -->

Nothing was written. The client runs the configuration it ran before.

To change the configuration of a client that stays in the fleet, change it
on the hub (see "Change a Client's Configuration").

To change it on the client, take the client out of the fleet first:

```bash
ze request fleet disable
```

The client then accepts your change. `show fleet | status` reports `frozen` as
`false`. When the client rejoins with `request fleet enable`, it holds until
its hub has the same configuration (see "When a Client Holds").
<!-- source: internal/component/managed/cmd_fleet.go -- readFleetStatus -->

The refusal covers the commands that record a new version of the
configuration. These change the client's configuration without a refusal:

- a raw write of a store key, with `ze data write` or `update data key`,
  such as a write of the active version pointer back to an earlier version
- the restore of a whole store
- a rename of a stored configuration
- the first import of a configuration name the store does not hold yet

A change made that way is not lost either: the client holds when it next
compares its configuration with its hub's.
<!-- source: internal/component/config/storage/import_config.go -- ImportConfig -->

A daemon that was started from a configuration file or from standard input,
and not from its store, follows no hub. It refuses nothing: its input is its
configuration. `show fleet | status` reports `frozen` as `false` there, even
when `managed` is `true`.
<!-- source: internal/component/config/storage/freeze.go -- refuseFrozenConfigLocked -->

## When a Client Holds

A client remembers which configuration its hub last gave it. When the
configuration it runs is a different one, the client takes nothing from the
hub. It holds.

The hold protects a change made on the client itself, for example during an
emergency. Without it, the next configuration from the hub would replace that
change, and nothing would say so. This is true even when the change is made
while the client fetches a configuration from the hub: the client does not
apply that configuration over the change, and holds.

A client that holds:

- keeps running its own configuration
- stays connected to the hub
- refuses each configuration the hub offers, and tells the hub why

A restart is not a change. A client that nobody changed follows its hub after
a restart, as before.
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline, holdFetched -->
<!-- source: internal/component/managed/baseline.go -- Diverged -->

### See That a Client Holds

On the client:

```bash
ze doctor
ze cli -c "show fleet | status"
```

`ze doctor` reports `doctor-managed-diverged`, and its fix names the hub
commands that end the hold, with the client's name and the hash of the
configuration it runs: `show fleet divergence | limit name <client>`, then adopt or
revert. For a configuration larger than 1 MiB, which the client does not send
its hub, it names the two manual routes of "End the Hold" instead.
`show fleet | status` shows the hash of the configuration the client runs, the
hash of the last one its hub gave it, and `diverged`. Both commands answer
with the client running or stopped. A running client that refused its hub's
configuration at its last fetch also shows `holding` in the `holding` field,
`held-by-hub` with the hash of the copy the hub keeps (`none` when it keeps
none), and `revert-offered`, which says whether the hub offered to discard
the client's change (`offered`) or offered it for a version the client no
longer runs (`stale`).

On the hub, `ze doctor` and `show doctor` list each client whose copy the hub
keeps under `doctor-managed-client-diverged`, with both hashes and the three
commands, with the hub running or stopped. A copy for a client no server
block declares any more is reported as orphaned. A client whose copy the hub
does not keep is listed under `doctor-managed-client-rejected` instead: the
reason starts with `holding:` and gives the same two hashes.

To see what the client changed, on the hub:

```bash
ze show fleet divergence list
ze cli -c "show fleet divergence | limit name edge-01"
```

The list gives each client whose copy the hub keeps, its two hashes, when the
client's configuration was written and when the hub received the copy, and
`declared` false for an orphaned copy. The show of one client adds the
changes from the hub's configuration to the client's, every secret masked,
those inside a template too, and their count. A change marked `secret-changed`
is a template in which a secret changed and the masked texts do not show it. The
answer never shows either configuration's text. When the client's configuration
holds a section of an external plugin the hub did not start, the hub cannot
compare the two: the show says so and names the plugins, and adopt and revert
still work.

#### Which Devices an Account Sees

In a running hub, the list, the show, adopt and revert act only on the devices
your account may read: the ones for which its profile allows
`show fleet device | limit name <device>`. This profile lets its users see and
resolve the devices whose name starts with `edge-`, and no other:

```ze
system {
    authorization {
        profile edge-operator {
            run {
                default-action deny;
                entry 10 { action allow; match "show fleet divergence"; }
                entry 20 { action allow; regex true; match "^show fleet device [|] limit name edge-"; }
            }
            edit {
                default-action deny;
                entry 10 { action allow; regex true; match "^(update|request) fleet divergence name edge-"; }
            }
        }
    }
}
```

The list leaves out every other device. The show, adopt and revert of another
device are refused as if the device did not exist, and nothing changes. An
account whose profile allows every command sees every device, and so does every
account when no authorization is configured. When `ze show` reads the store
itself on the hub's host, the permissions of the store's files decide instead.
<!-- source: internal/component/managed/cmd_divergence.go -- DivergenceTarget.servesVisible -->
<!-- source: internal/component/managed/hub/fleet_visibility.go -- ResolveFleetDeviceScope, FleetDeviceScope.AllowsDevice -->
<!-- test: test/managed/fleet-divergence-scope.ci -->
<!-- source: internal/component/managed/doctor.go -- checkManagedDiverged, managedDivergedFix, checkHubClientsDiverged -->
<!-- source: internal/component/managed/cmd_divergence_show.go -- readDivergenceList, readDivergenceDetail, divergenceParseRefusal -->
<!-- source: internal/component/managed/cmd_fleet.go -- readFleetStatus, reportOf, hubAnswerOf -->
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- managedRejectedRow -->

### End the Hold

The hold ends when the hub and the client hold the same configuration. You
keep the client's change on the hub with adopt, or discard it with revert.

**Keep the client's configuration.** Adopt the copy the hub keeps. Read
its hash in the show, then give that hash to adopt, on the hub:

```bash
ze cli -c "show fleet divergence | limit name edge-01"
ze update fleet divergence name edge-01 adopt version <device-version>
```

`<device-version>` is the `device-version` the show answered. The hub makes
its copy the configuration it serves the client, and tells the client. The
client finds that the hub now holds the configuration it runs, and it stops
holding. It applies nothing: it already runs that configuration.
`show fleet | status` on the client no longer shows `diverged`, and the hub no
longer lists the client in `show fleet divergence list`.

Adopt is refused, and writes nothing, when:

- the hash is not the one the hub keeps: the client sent a newer copy after
  you looked. The refusal names the hash the hub keeps. Read the show again
- the hub keeps no copy for the client. The refusal names
  `show fleet divergence list`
- no server block declares the client. Add the client entry with
  `ze config edit`
- your account may not read the device. The refusal is the one of a client no
  server block declares ("Which Devices an Account Sees")
- a change to `client-edge-01.conf` is staged. Commit or discard it with
  `ze config edit client-edge-01.conf`

Beside a running hub, `ze update` sends the line to it. With the hub stopped
it is refused, fix `ze start`: only the running hub records the audit action
`fleet-divergence-adopt`, so an adopt is taken only there. Adopt needs the
edit permission, as every `update` command does, and the hub records it in
its audit log (`show audit | limit action fleet-divergence-adopt`).
<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceAdopt, adoptLocal, adoptHeld, adoptHeldLocked -->
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline, settleBaseline -->

**Keep it by hand.** The hub keeps no copy, and there is nothing to adopt,
when the configuration is larger than 1 MiB, when the hub or the client runs
a version of Ze that does not send or keep the copy, or when the hub refused
the copy. Give the configuration to the hub yourself. On the client, print
the configuration it runs into a file named for the hub:

```bash
ze data cat file/active/edge-01.conf > client-edge-01.conf
```

Copy that file to the hub's host and import it there:

```bash
ze data import client-edge-01.conf
```

The hub tells the client, and the hold ends as it does for adopt. The file
must be the client's configuration byte for byte. If `show fleet | status` on the client still shows `diverged` after the
import, the two copies differ.

The client also tells the hub that it no longer holds, and the hub removes
the `doctor-managed-client-rejected` row of that client from `show doctor`.
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline, settleBaseline -->
<!-- source: internal/component/config/storage/cli/main.go -- cmdCat, importConfigs -->
<!-- source: internal/component/managed/hub/managed_serve.go -- handleRequest -->

**Discard the client's configuration.** Revert the client from the hub.
Read the two hashes in the show, the copy's `device-version` and the
`hub-version` of the configuration the hub serves the client, then give both
to revert, on the hub:

```bash
ze cli -c "show fleet divergence | limit name edge-01"
ze request fleet divergence name edge-01 revert version <device-version> hub-version <hub-version>
```

The hub stores your decision with its copy and tells the client. At its next
fetch the client applies the configuration the hub serves it, in the same way
as any change from its hub, and it stops holding: `show fleet | status` on the
client no longer shows `diverged`, and the hub no longer lists the client. A
client that is not connected takes the revert when it next connects, and the
show answers `revert` `pending` until then.

The decision is bound to the two hashes you gave. When the hub's
configuration for the client was written between your show and your revert,
the revert is refused and stores nothing: read the show again. The client
applies nothing, and holds, when either hash changed after you decided and
before it fetched:

- the client's operator edited again. The client sends the hub its newer
  copy, which replaces the one you reverted, and the show answers `revert`
  `none`. Read the show again, and decide on the newer copy
- the hub's configuration for the client was written again. You did not see
  that configuration when you decided, so the client does not take it. The
  show answers `revert` `void` and, in `revert-void`, the revert to run again
  after you read the diff

Revert is refused, and stores nothing, in the cases where adopt is refused,
and when the hub holds no configuration for the client. It needs the hub to
run: run it again after `ze start`. Revert needs the edit permission, and the
hub records it in its audit log (`show audit | limit action fleet-divergence-revert`).
A client with a confirmed commit open refuses the revert as it refuses any
change from its hub, and takes it at the fetch after the window closes.
<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceRevert, revertLocal, revertHeld, revertHeldLocked -->
<!-- source: internal/component/managed/cmd_divergence_show.go -- divergenceRowOf, revertVoidReason -->
<!-- source: internal/component/managed/client.go -- fetchAgainstBaseline, applyReverted -->

**Discard it by hand.** A client whose copy the hub does not keep, or that
runs a version of Ze that ignores a revert, is put back on the version its hub
sent from the client itself. Take the client out of the fleet, put it back
on the version its hub sent, and let it rejoin. On the client,
`ze config history` lists the versions of its configuration. Restore the one
the hub sent:

```bash
ze request fleet disable
ze config history edge-01.conf
ze config rollback <N> edge-01.conf
ze cli -c "show fleet | status"
ze request fleet enable
```

`show fleet | status` must no longer show `diverged` before the last command.
If it does, the restored version is not the one the hub sent, and the client
holds again when it rejoins.

The client then runs the configuration its hub last gave it, so it does not
hold when it rejoins. It connects to the hub at once and takes the hub's
configuration if the hub's copy changed meanwhile.
<!-- source: internal/component/managed/doctor.go -- managedDivergedManualFix -->
<!-- source: internal/component/managed/cmd_fleet.go -- disableOnDaemon, enableOnDaemon, readFleetStatus -->
<!-- source: internal/component/config/cli/cmd_history.go -- config history command -->

A client provisioned before Ze recorded this, or provisioned again with
`ze init --managed --force`, has no record of what its hub gave it. It does
not hold. It takes the hub's configuration once, and holds from then on when
it is changed.
<!-- source: internal/component/managed/baseline.go -- Diverged -->

## Inspect the Fleet

On the hub, `show fleet devices` lists every declared device plus any removed
device whose history record still exists. Each row shows connection state,
configuration state (`in-sync`, `pending`, `rejected`, `diverged`,
`never-fetched`), labels, versions, fetch timestamps, and remote address.
`running-version` is the version the device last said it runs, on a fetch or
when it acknowledged a configuration as applied. `unreadable` is true when the
hub cannot read its saved record of the device, so an empty time in that row
does not mean that the device never connected. `relay-grant` and `relay-profile`
say what the device last stated that this hub may run on it: `granted` with the
name of the profile, `not-granted` with `none`, or `not-known` twice for a device
that stated nothing. Managed devices also push bounded hardware inventory
summaries (on connect and every 24 hours, excluding raw SMART data and
block-device serials), per-component health reports (on connect and every 5
minutes, matching `/health`), and a fixed set of 15 operational metric figures
(`sample-report`, at the hub's `bus hub history interval`, default 60 seconds;
retained for 1 day at 1-minute resolution and up to 7 days at 15-minute
resolution with per-minute aligned peaks under default 1 MiB/device and 2 GiB/hub
byte caps). The hub continuously derives open fleet alarms and bounded closed
episode history from those facts (`device-offline`, `component-down`,
`component-degraded`, `config-diverged`, `config-rejected`,
`config-resync-failed`, `resource-high`,
`software-behind`, `history-full`, and `relay-not-granted`), tuned under `bus { hub { alarms { ... } } }`,
and records fleet lifecycle events in a centralized fleet audit log (`show fleet
audit`), tuned under `bus { hub { audit { ... } } }`.
All eleven hub commands work on every command surface (CLI, SSH,
MCP, REST, gRPC, and the web command line), scoped locally to the devices the
authenticated operator is authorized to read:

```
show fleet devices
show fleet devices | limit label site=lon
show fleet device | limit name edge-01
show fleet device inventory
show fleet device inventory | limit name edge-01
show fleet device health
show fleet device health | limit name edge-01
show fleet health
show fleet sample latest
show fleet sample latest | limit rank cpu-used | first 10
show fleet sample latest | limit label site=lon | reduce
show fleet sample series | limit declared true | limit figure cpu-used | limit label site=lon | limit from 2026-11-24T00:00:00Z | limit until 2026-11-25T00:00:00Z | reduce | points 300
show fleet sample series | limit declared true | limit label-absent site | limit figure traffic-in | reduce
show fleet sample series | limit declared true | limit version 1.3.9 | limit label site=lon | limit figure traffic-in | reduce
show fleet sample storage
show fleet alarm
show fleet alarm | limit hidden false
show fleet alarm | limit hidden true
show fleet alarm | limit severity critical | first 100
show fleet alarm | limit kind device-offline | limit device edge-01
show fleet alarm history | limit name edge-01
show fleet alarm history | limit name edge-01 | first 50
show fleet audit
show fleet audit | limit device edge-01 | limit type config.fetch
show fleet audit | limit since 2026-11-28T00:00:00Z | limit until 2026-11-29T00:00:00Z
show fleet audit | limit actor device:edge-01 | first 100
show fleet audit | limit outcome rejected | count
```

`show fleet device inventory` and `show fleet device health` each list every
device you may read, one row for each, in the order of `show fleet devices`. A
device that sent no report reads `not-reported`, and a device the hub only
remembers is marked `removed`. With `| limit name <name>` the answer is the same
list with the row of that device, so a script reads the row under `data` in the
JSON answer. `show fleet device` needs a name.
<!-- source: internal/component/managed/cmd_reports.go -- handleFleetDeviceInventory, handleFleetDeviceHealth -->

`show fleet sample storage` starts with `whole-hub`. When it is `true`, the
totals are of the whole hub. When it is `false`, your account may not read every
device: `used-bytes` and `oldest-sample` are then of the devices you may read,
and the hub's budget, pressure, checkpoint state and refused reports are left at
zero or `false` because your account may not see them, not because they were
measured.
<!-- source: internal/component/managed/hub/managed_history.go -- HistoryStorageStatus, QueryStorage -->

`show doctor` and `show errors` report on the whole hub, so they can name
devices that an account limited to some devices may not read. Allow them only to
an account that may know the name of every device.
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- managedRejectedRow, managedCertRefusedRows -->
<!-- source: internal/component/managed/hub/managed_doctor.go -- deviceConfigUnreadable -->

The pipe form above is the canonical spelling. Each of these commands also
takes one word typed after it as the value of its default `| limit` key, and
runs it as the pipe form: `show fleet device edge-01` runs as
`show fleet device | limit name edge-01`, as do `show fleet device inventory`,
`show fleet device health`, `show fleet alarm history` and
`show fleet divergence` with a device name; `show fleet devices site=lon` runs
as `show fleet devices | limit label site=lon`; and `show fleet alarm`,
`show fleet audit`, `show fleet sample latest` and `show fleet sample series`
take the word as `| limit device <name>`. A second word is refused, and the
refusal gives the pipe form.

Every `| limit` value is checked before the command runs. An alarm kind or
severity the hub does not know, a figure that is not one of the sample
figures, a label that is not `<key>=<value>`, an audit type that is not a
dot-separated event type, or a time that is not RFC 3339 is refused with the
form or the values the key accepts. A device name the hub does not hold is
refused, never answered with an empty list, and the refusal lists up to 16 of
the devices the hub holds that you may read. A device you may not read gets
the same refusal, so it cannot be told from one the hub does not hold.

<!-- source: internal/component/managed/register.go -- RegisterDefaultSelector of show fleet devices, device, divergence -->
<!-- source: internal/component/managed/register_value_kinds.go -- the value kinds of the fleet | limit keys -->
<!-- source: internal/component/managed/cmd_devices.go -- unknownDeviceRefusal, unheldDeviceRefusal -->

### Metric History Settings

Configure device sampling and hub-side storage budgets under
`bus { hub { history { ... } } }`:

```ze
bus {
    hub {
        history {
            interval 60;
            retention-days 7;
            device-budget-bytes 1048576;
            hub-budget-bytes 2147483648;
        }
    }
}
```

| Leaf | Range | Default | Description |
|------|-------|---------|-------------|
| `interval` | `0..3600` seconds | `60` | Seconds between periodic metric sample reports advertised to connected clients. Set `0` to disable sampling. Configuration sync stays active. |
| `retention-days` | `1..7` days | `7` | Maximum days the hub retains coarse metric history per device before old buckets expire. The hub drops whole 15-minute slots, so a full-range query starts up to 15 minutes later than this many days ago, and a set query up to one sampling interval later than that when the interval does not divide 15 minutes. |
| `device-budget-bytes` | `4096..max` bytes | `1048576` (1 MiB) | Hard persisted byte cap per managed device, including indices, the retained latest observation, and write headroom. Oldest buckets evict first. |
| `hub-budget-bytes` | `4096..max` bytes | `2147483648` (2 GiB) | Hard persisted byte cap across all managed devices on the hub. Reserves at least 4,096 bytes per declared device. |

<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container history -->
<!-- source: pkg/fleet/sample.go -- DefaultSampleIntervalSeconds, DefaultHistoryRetentionDays, DefaultHistoryPerDeviceBytes, DefaultHistoryHubBytes -->

Each figure also has a maximum that no router reaches, such as 1 PiB of memory
or 10 Pbit/s of traffic. The hub refuses a whole sample report that holds a
larger value, and the refusal names the figure and the limit. `rejected-reports`
in `show fleet sample storage` counts refused reports.
<!-- source: pkg/fleet/sample.go -- AllSampleFigures, SampleReport.Validate -->

#### What a set total covers and known limits

When `show fleet sample series` runs with `| reduce`, periods are a whole
number of UTC sampling slots folded from per-minute readings using the longest
sampling interval in range (`bus hub history interval`, each device's
`last-interval-sec`, and any retained `earlier-interval-sec`). Each contributor's
slot-mean readings count in full when present in at least `K - 1` of the `K`
active slots in the period, or weighted by `k / K` when present in fewer.
Reduced set rows carry `whole-period` (contributors present in at least `S - 1`
of all `S` sampling slots of the period, including empty slots where no device
reported), `part-period`, `contributors`, and `missing`, and omit `max`
whenever any active minute lacks a contributor.

What stays inexact:

- A total can be lower than real traffic when any device is missing or
  reported for only a part of the period, because the hub cannot tell a stopped
  device from one that still forwards without a session.
- Forgiving one missing sampling slot can make a total slightly higher than real
  traffic when that device truly carried less during the missed slot.
- A device whose samples arrive near the edge of a sampling slot can land two
  samples in one slot (the second is rate-limited) and none in the next; missing
  two or more slots marks the device as `part-period` and weights its share.

Known limits of set totals (L-1 to L-6) and single-device charts (R-3):

- **L-1:** `Ingest` records the hub's configured interval at receipt rather than
  the client's timer. After lowering the interval, a device whose config fetch
  fails keeps sending at its older slower rate and reads low with `part-period`
  or `missing` marks until it fetches the new interval.
- **L-2:** When sampling is turned off (`interval 0`) after hourly samples,
  queries ending on a whole minute inside an hourly slot can read low in the
  first or last boundary period while middle whole-slot periods stay exact.
- **L-3:** Single-slot periods (`S = 1`, such as bare `| reduce` at a 1-minute
  interval) cannot forgive a missed slot, so a late or lost sample drops that
  device from that row (`missing`).
- **L-4:** Long-offline declared devices, devices that do not emit the figure,
  and newly declared devices count as `missing` across earlier periods, keeping
  partial coverage marks visible without indicating a new fault.
- **L-5:** If an interval was lowered from 1 hour to 1 minute, any range still
  reaching back to an hourly sample uses 1-hour slots across the range and can
  mask an outage under three hours because one missed slot is forgiven.
- **L-6:** Samples recorded before upgrading to retained `earlier-interval-sec`
  metadata lack saved earlier intervals, so lowering the interval across those
  pre-upgrade samples can read low with partial marks until they expire (up to
  7 days).
- **R-3:** Single-device charts request points derived from the hub's current
  interval (`interval 0` uses 1 minute); older periods after lowering the
  interval or disabling sampling can display gaps where no sample was missed,
  whereas set queries widen periods automatically.
<!-- source: internal/component/managed/hub/managed_history.go -- QuerySeries, buildReducedBucketsOnePassSliced -->
<!-- source: internal/component/managed/cmd_history.go -- handleFleetSampleSeries, applySeriesLimit -->

#### Set-query concurrency and measured dashboard capacity

Across all command and web surfaces, the hub admits at most two set queries (no
`| limit device`) at once, queues up to ten initial waiters for up to 5 seconds,
and limits any single authenticated account (plus all anonymous callers as one
shared account) to one running and three waiting queries. When all slots are
occupied or an account hits its queue limit, the hub fails with `"the hub is
busy with other history queries"` and tells callers to ask again in 10 seconds.
Unfiltered queries across multiple figures yield their slot and requeue between
figures without counting against the waiting caps or busy timeout once
admitted.

Measured on a 16-core Mac (`./le test integration stress-fleet`,
`TestFleetHistorySetQueryCost`, 4,096 devices with 4 labels each and 1 full week
of 1-minute history), five runs on a quiet machine on 2027-01-01: one reduced
week-long estate query holds `ManagedHistoryStore.mu` for `308` to `316 ms` in
total, in slices of at most `0.75 ms`, and allocates about `1.8 MiB`. With two
estate-query streams running against the sample reports of all 4,096 devices,
arriving samples waited at most `14.8 ms` for the store lock, and the hub
answered `185` to `193` set queries per minute. At three set queries per estate
or group dashboard refreshing no faster than every 60 seconds, that throughput
sustains about `60` concurrently open estate/group dashboards (above the
50 queries/minute / 16-dashboard design floor). A busy hub machine answers fewer.
<!-- source: internal/component/managed/hub/managed_history.go -- ManagedHistorySeries, historySetQueryMaxRunning, historySetQueryWaitTimeout -->
<!-- source: internal/component/managed/hub/managed_history_perf_test.go -- TestFleetHistorySetQueryCost -->

### Centralized Fleet Audit Log

The hub records fleet lifecycle events in an append-only, bounded audit log
persisted in ZeFS pages under `meta/fleet/audit`. Tune retention under
`bus { hub { audit { ... } } }`:

```ze
bus {
    hub {
        audit {
            max-entries 10000;
        }
    }
}
```

| Leaf | Range | Default | Description |
|------|-------|---------|-------------|
| `max-entries` | `100..100000` | `10000` | Maximum fleet audit entries retained in the hub store before oldest entries are pruned on publication. |

Query the log on any command surface with `show fleet audit`. These pipe filters
narrow results, and every query is scoped to devices the caller is authorized to
read:

- `| limit device <name>` selects entries for one managed device;
  `show fleet audit edge-01` is the short form of
  `show fleet audit | limit device edge-01`.
- `| limit type <event-type>` selects entries by dot-separated event type.
- `| limit since <rfc3339>` selects entries with `event-time` at or after the timestamp.
- `| limit until <rfc3339>` selects entries with `event-time` at or before the timestamp.
- `| limit actor <name>` selects entries by who acted: `service:managed-hub` for
  what the hub records itself, `device:<name>` for a receipt a device delivered,
  or the user name of an operator.
- `| limit outcome <outcome>` selects entries by outcome: `success`, `error`,
  `denied`, `holding` or `rejected`.
- `| limit task <task-id>` selects the entries of one [fleet task](#fleet-tasks),
  such as `task-12`.

One answer holds at most 1,000 entries, or fewer with `| first <n>`. When older
entries match, the answer has `has-more` true and a `cursor`. Repeat the command
with the same filters and `| limit cursor <cursor>` to read the next page:

```
show fleet audit | limit device edge-01
show fleet audit | limit device edge-01 | limit cursor 48213
```

`| count` counts every matching entry, not only one page of them. Entries that
`max-entries` pruned are no longer in the log, so neither a page nor a count
includes them.
<!-- source: internal/component/managed/cmd_audit.go -- handleFleetAudit, pageFleetAudit, countFleetAudit -->
<!-- source: internal/component/managed/hub/audit.go -- FleetAuditOutcomes -->

The hub records fifteen built-in fleet audit event types:

| Event type | Meaning |
|------------|---------|
| `device.connect` | Managed client authenticated and opened a hub session |
| `device.disconnect` | Managed client hub session ended |
| `config.fetch` | Hub served a configuration fetch answer to a client |
| `config.push` | Hub pushed a `config-changed` notice to a connected client |
| `config.ack` | Client reported a successful configuration apply |
| `config.reject` | Client refused to apply a hub-served configuration |
| `config.held` | Client reported a local-edit hold or uploaded its held copy |
| `divergence.adopt` | Operator adopted a client's held configuration on the hub |
| `divergence.revert` | Operator requested reverting a client back to the hub's configuration |
| `fleet.disable` | Device left the fleet (`request fleet disable`), delivered via receipt outbox |
| `fleet.enable` | Device rejoined the fleet (`request fleet enable`), delivered via receipt outbox |
| `fleet.receipt.gap` | Device reported an overflow gap in its offline receipt outbox |
| `command.relay` | Hub command relay attempt (allowed, failed, or denied), plus counted summary entries past the 24/hour pre-dispatch refusal limit |
| `task.cancel` | Operator canceled a fleet task, one entry for each device it stopped |
| `task.retry` | Operator retried a fleet task, one entry for each device of the new task |

Offline `request fleet disable` and `request fleet enable` transitions are
recorded locally in the device's bounded receipt outbox
(`meta/managed/audit-receipts`, up to 1,024 unacknowledged entries). When the
device next authenticates to its hub, it drains retained receipts in batches of
up to 32 entries until the hub acknowledges them. If more than 1,024
unacknowledged mode changes occur while offline, the oldest receipts evict and
the device reports the sequence gap (`fleet.receipt.gap`) on reconnect.

<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container audit -->
<!-- source: internal/component/managed/cmd_audit.go -- handleFleetAudit, parseAuditPipeQuery -->
<!-- source: internal/component/managed/hub/audit.go -- ManagedAuditStore, FleetAuditEntry, FleetAuditDeviceConnect, FleetAuditReceiptGap, FleetAuditCommandRelay, FleetAuditTaskCancel, FleetAuditTaskRetry -->
<!-- source: internal/component/managed/audit_receipts.go -- executeManagedModeChange, drainAuditReceipts, auditReceiptOutboxHealth -->
<!-- source: pkg/fleet/envelope.go -- FleetAuditReceiptsOutboxMax, FleetAuditReceiptsBatchMax, VerbFleetAuditReceipts -->

### Fleet Tasks

The hub keeps a task for each piece of work it does on its devices, with one
result for each device. Four kinds of work open a task:

| Kind | Opened by |
|------|-----------|
| `config-push` | A new version of a device's configuration on the hub. Changes to several devices within five minutes can share one task |
| `divergence-resolution` | `update fleet divergence name <client> adopt` and `request fleet divergence name <client> revert` |
| `diagnostic-run` | `request fleet tool id <tool> run <devices>` and the Fleet UI **Run diagnostic** action (at most 200 devices) |
| `relayed-command` | `request fleet command label <key=value> run`, recorded with per-device answers. Ze refuses the command, and asks no device, when the hub cannot record its task |

List the tasks, newest first, or open one to read its result for each device:

```
show fleet task
show fleet task | limit state waiting
show fleet task | limit id task-12
```

`show fleet task task-12` is the short form of the last line. The `| limit` keys are
`actor`, `cursor`, `device`, `id`, `kind` and `state`. One answer holds the results of
at most 128 devices. When `has-more` is true, repeat the command with `| limit id` and
`| limit cursor <cursor>`. You see a task only when you may read one of its devices,
and its counts cover only the devices you may read. The answers and the failure reasons
of a `diagnostic-run` or `relayed-command` task also need the right to run read commands
on the device, and the command line of a `relayed-command` task needs that right on one
of its devices. Without it, Ze shows a note that says so.

A task is `pending`, `running`, `waiting`, `succeeded`, `failed`, `partly-failed` or
`canceled`. A configuration push to a device that is not connected is `waiting`: the
device takes the version when it connects. A connected device that gives no answer
within 120 seconds makes its result `failed`.
<!-- source: internal/component/managed/cmd_tasks.go -- handleFleetTask, handleFleetTaskDetail, parseTaskPipeQuery -->
<!-- source: internal/component/managed/hub/managed_tasks.go -- DeriveTaskState, defaultTaskKinds -->
<!-- source: internal/component/managed/hub/managed_tasks_push.go -- FleetPushTaskOpenWindow, FleetPushAnswerTimeout -->
<!-- source: internal/component/managed/hub/managed_tasks_divergence.go -- StartDivergenceDecisionTask -->
<!-- source: internal/component/managed/cmd_tasks_actions.go -- startRelayedLabelTask -->
<!-- test: test/managed/fleet-task-show.ci -->

To repeat the work on the devices that failed, or whose result is not known, retry the
task. Ze opens a new task that names the first one in `retry-of`:

```
request fleet task id task-12 retry
```

You need the right to do the same work on each device again. The answer lists the
devices it left out and why. A device that a newer retry already covers is not tried
twice. A configuration push is retried with the configuration the hub holds for the
device now, not the one that failed. A divergence is retried only while the device and
the hub still hold the versions that the decision named.

`request fleet task id <id> retry` re-runs a `diagnostic-run` task using the
tool's current registered command (refused if the tool no longer exists), and
re-runs a `relayed-command` task when its kept command line was neither masked
nor truncated at 1,024 JSON bytes (at most 200 devices; otherwise type
`request fleet command label` again). `request fleet task id <id> cancel` stops
an active `diagnostic-run` or `relayed-command` task on the devices that you may read,
and the work on its other devices goes on. The results of those then decide how the task
ends. The task is `canceled` when an account that may read all its devices cancels it,
or when every one of its devices was canceled. A cancel does not stop a configuration
push or a divergence decision.
<!-- source: internal/component/managed/cmd_tasks_actions.go -- handleFleetTaskRetry, handleFleetTaskCancel, checkRetryDeviceRightAndPrecondition, executeRetrySideEffect -->
<!-- source: internal/component/managed/hub/managed_tasks.go -- RetryTask, CancelTaskForDevices, IsRetryable -->

The hub saves its tasks in its store. Set how many finished tasks it keeps under
`bus { hub { tasks { ... } } }`. A reload applies the value, and removes the oldest
finished tasks above it:

```ze
bus {
    hub {
        tasks {
            max-finished 200;
        }
    }
}
```

| Leaf | Range | Default | Description |
|------|-------|---------|-------------|
| `max-finished` | `1..384` | `200` | Finished fleet tasks the hub keeps |

<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container tasks -->
<!-- source: internal/component/plugin/types.go -- HubTasksConfig, ValidateHubTasksConfig -->

### Fleet Alarm Settings

Alarm delays, thresholds, and closed-episode retention caps live under
`bus { hub { alarms { ... } } }` and apply live on reload without restarting the
hub:

```ze
bus {
    hub {
        alarms {
            offline-delay 300;
            resource-cpu-percent 90;
            resource-memory-percent 90;
            resource-storage-percent 90;
            resource-duration 300;
            software-behind-versions 1;
            retention-days 7;
            max-episodes-per-device 512;
            max-episodes-hub 65536;
        }
    }
}
```

Each open alarm carries a stable occurrence identifier and opening timestamp
preserved across repeat reports, reads, disconnects, and hub restarts. For a
declared device that has never connected, `offline-delay` runs from its
declaration time across reloads and restarts; once a device connects, later
disconnects start a fresh grace interval from disconnect time. While a device is
offline, its stale `component-down`, `component-degraded`,
`config-resync-failed`, and `resource-high`
alarms stay open and carry `hidden-behind` naming the open `device-offline`
alarm identifier, whereas `config-diverged`, `config-rejected`,
`software-behind`, `history-full`, and `relay-not-granted` remain visible.
`relay-not-granted` (**Device lets its hub run no command**, Informational) is for
a declared device that can run commands for its hub and names no usable
`relay-profile`. It clears when the device grants a profile, or states no relay at
its next fetch. `config-resync-failed`
(**Configuration resync failed**, Warning) opens when a non-holding device fails
both diff-based resync and full configuration replay for a non-verify delivery,
decode, hash, or commit cause (a YANG validation refusal opens
`config-rejected`, and a local edit opens `config-diverged`), and clears
automatically once the client and hub hash chains agree again. Use
`show fleet alarm | limit hidden false` to view only visible alarms and
`show fleet alarm | limit hidden true` to view only alarms hidden behind an open
cause. When the device reconnects and `device-offline` clears, `component-down`
and `component-degraded` lose `hidden-behind` and keep their original `since` if
the component is still unhealthy; open `resource-high` occurrences close on
reconnect and require fresh post-reconnect samples spanning `resource-duration`
to open a new occurrence. Both alarm commands return bounded pages (up to 1,024
open rows or 512 history events) with snapshot-bound `cursor` tokens, full
authorized totals and counts (`visible` and `hidden`), and `retained-since` /
`truncated` history bounds with derived `hidden`, `hidden-behind`, and
`hidden-unknown` overlap markers; see
[fleet-alarms.md](https://github.com/ze-software/ze/blob/main/docs/architecture/fleet-alarms.md) for the complete alarm model.

Devices that have not yet sent a report appear explicitly with `reported: false`
and `status: not-reported` (and are counted separately under `unreported` in
`show fleet health`), or `status: no-reports` in `show fleet sample latest`.
Optional compiled-out or unconfigured metric owners are omitted rather than
reported as zero. Disconnecting does not erase a device's last accepted
inventory, health, or latest metric snapshot, nor does it mark components down
or insert synthetic series points: the hub retains the last snapshot and its UTC
`received-at` timestamp across disconnects and hub restarts alongside
`connected: false`, while offline periods stay explicit gaps in `show fleet
sample series`. Undeclaring a device preserves its remembered registry record
and metric history; deleting `meta/fleet/device/<name>/record` fences checkpoint
writers and erases its metric history durably across hub restart.

A hub declares up to 4,096 distinct clients across its serving blocks, bounds
concurrent unauthenticated handshakes at 32 (releasing each slot as soon as
authentication completes), and supports 2,000+ simultaneous authenticated
sessions.
<!-- source: internal/component/managed/cmd_devices.go -- handleFleetDevices, handleFleetDevice -->
<!-- source: internal/component/managed/cmd_reports.go -- handleFleetDeviceInventory, handleFleetDeviceHealth, handleFleetHealth -->
<!-- source: internal/component/managed/cmd_history.go -- handleFleetSampleLatest, handleFleetSampleSeries, handleFleetSampleStorage -->
<!-- source: internal/component/managed/cmd_alarms.go -- handleFleetAlarm, handleFleetAlarmHistory -->
<!-- source: internal/component/managed/hub/fleet_report.go -- handleReport -->
<!-- source: internal/component/managed/hub/managed_history.go -- ManagedHistoryStore, Ingest, QueryLatest, QuerySeries, QueryStorage -->
<!-- source: internal/component/managed/hub/managed_alarms.go -- ManagedAlarmStore, QueryOpen, QueryHistory -->
<!-- source: internal/component/managed/hub/managed_serve.go -- managedMaxHandshakes, managedReadMax -->
<!-- source: internal/component/plugin/types.go -- ManagedClientsMax, HubHistoryConfig, HubAlarmsConfig -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container alarms -->

## Changing the Hub's Certificate Without Cutting Devices Off

A reload that changes `bus hub server <block> certificate` (or renews the
certificate material in `pki`) takes effect from the next TLS handshake without
closing sessions already open.

- **Renewing under the same CA** needs no action on the devices: existing
  sessions stay connected, and reconnecting devices verify the renewed leaf
  against the CA root they already hold.
- **Switching to a certificate issued by a different CA** requires ordering,
  because each device holds one trust anchor at a time:
  1. Add the new CA and certificate to `pki` on the hub, set
     `bus hub server <block> certificate <name>`, and commit. Connected devices
     keep their open hub sessions while the listener presents the new
     certificate to new handshakes.
  2. Update each connected device's configuration on the hub to add the new
     `pki ca <new-ca>` block and set `bus hub client <name> ca <new-ca>`. When
     the device applies that configuration over its open session, its hub client
     detects the changed `ca` (`adoptEndpoint`), closes the old session, and
     immediately reconnects using the new anchor with no restart.
  3. Any device that was offline during the commit fails verification on its
     next attempt: `ze doctor` on that device reports
     `doctor-hub-certificate-unverified` with the repair command
     (`ze init --managed --force --hub-ca <file>`), and `show doctor` on the hub
     reports `doctor-managed-certificate-refused` naming that device's address
     and last-seen device names.
<!-- source: internal/component/managed/client.go -- adoptEndpoint, errEndpointChanged -->
<!-- source: internal/component/managed/hub/managed_apply.go -- PrepareManagedListeners, ApplyManagedListeners -->

Changing `pki local-ca` requires an explicit restart. To move an existing CA to a
new source, verify the same public certificate and matching key before restarting
the hub. To change the CA itself, arrange trust updates for all affected devices
before they reconnect.

## Troubleshooting

Start with `show doctor` on the hub, and `ze doctor` on the client.

| What you see | Cause | Fix |
|--------------|-------|-----|
| The first start stops and names a missing value | `ze init` did not get the hub address, the name or the token | Give it with `--server`, `--name` or `--token` |
| The first start fails on the hub's certificate (`doctor-hub-certificate-unverified` once running) | The client has no root for this hub | Run `ze init --managed --force` with `--hub-ca` or `--hub-trust-first-use` |
| The first start fails and names a CA certificate of the hub's chain | That certificate breaks a rule of RFC 5280, such as a CA that may not sign certificates | Follow the `fix:` line, which repairs the certificate. `ze init` does not help |
| `doctor-hub-certificate-unverified` on the client (unknown issuer, wrong host name, expired/not-yet-valid, a certificate on the hub's chain that breaks a rule of RFC 5280, or undefined `pki ca`) | The running client refused the hub's certificate or its configured `pki ca` is not defined | Follow the fix in the doctor row, which depends on the cause and the trust anchor (reissue the certificate the row names, update `pki ca <name>`, run `ze init --managed --force --hub-ca <file>`, renew `pki certificate <name>`, or configure `bus hub server <block> certificate` on the hub) |
| `doctor-hub-handshake-failed` on the client | The client reached the hub's TCP port, and the TLS handshake failed without a certificate verification error | Run `ze show doctor` on the hub (check for a saturated handshake cap or unbound listener), or correct `host` and `port` |
| `doctor-hub-auth-rejected` on the client | TLS succeeded and the hub refused the device's name or secret | Run `ze show doctor` on the hub (`doctor-managed-client-rejected`), then correct the `client` entry on the hub or the device's secret |
| `doctor-managed-certificate-refused` on the hub | A remote device rejected the hub's managed TLS certificate during handshake | Run `ze doctor` on the named device to see the verification cause, or have the hub present a certificate its devices verify (`bus hub server <block> certificate`); `show fleet devices` lists every disconnected device |
| The client fails on the hub's certificate after a hub was replaced (`doctor-hub-certificate-unverified`) | The client holds the root of the old hub | Run `ze init --managed --force` with the new hub's root |
| `doctor-managed-client-rejected` on the hub, wrong secret or unknown name | The client's name or secret does not match a `client` entry on the block it connects to | Correct the `client` entry on the hub, or the `client` block in the client's configuration |
| `doctor-managed-client-rejected`, name already connected | A second Ze uses the same client name | Give each client its own name and entry |
| `doctor-managed-client-rejected`, the client refused its configuration | The configuration does not pass the client's checks | Read the reason in the row, correct the file, and import it again |
| `doctor-managed-listener-unbound` on the hub | The hub cannot listen on the address of the clients' block | Correct the address or free the port |
| `doctor-hub-managed-collision` on the hub | The clients' block uses the address of the first `server` block | Give the clients' block its own port |
| `doctor-managed-client-notify-dropped` on the hub | A connected client did not accept the notice of a change | Nothing in most cases: the hub disconnects that client, and it fetches when it reconnects |
| `doctor-managed-device-config-unreadable` on the hub, and `show fleet devices` answers `unable to read the device registry` | The hub cannot read the configuration it stores for the device the finding names | Run `ze show data check` to inspect the store. The commands answer again once that configuration can be read |
| `doctor-hub-unreachable` on the client | The client cannot reach the hub's address | Check the address and the route. The client keeps running and retrying |
| The client logs `doctor-hub-unreachable` after a change, with `context deadline exceeded` | The hub did not send the configuration within 30 seconds: a large configuration on a slow link, or a hub that stalls. The client keeps the configuration it runs | Check the link to the hub and the hub's load. The client fetches again at the next change, or when it reconnects |
| The client reconnects again and again, with `fetch: ... context deadline exceeded` in its log | The same, when the client connects: each connection ends when the fetch reaches its 30 seconds | The same. The client keeps running its configuration meanwhile |
| The first start fails with `context deadline exceeded` after 30 seconds | The hub did not send the first configuration in time. The client writes no configuration | Check the link to the hub, then run `ze start` again |
| `ze start` prints `managed: the hub has no configuration for this device now` and does not return | The hub has no configuration for this client, which has none of its own to run. The text gives the reason, and the label that is not set when that is the cause | Correct the cause on the hub. The client starts by itself then. Before you run `ze init --managed --force` on the client, stop the wait with Ctrl+C |
| `ze start` prints `managed: still waiting, and connecting to the hub again in ...` | The connection to the hub ended while the client waited for its first configuration. The lines after it give the cause | Follow the `fix:` line. The client tries again by itself, except when it cannot verify the certificate of the hub: stop the wait first, then run `ze init` as the line says, then `ze start` |
| `doctor-hub-client-missing` on the client | The client applied a configuration with no `client` block, so it follows no hub | Add the `client` block to its configuration on the hub. Then run `ze init --managed --force` on the client, and start it |
| `doctor-managed-diverged` on the client | The client runs a configuration that is not the last one its hub gave it, so it holds | See [When a Client Holds](#when-a-client-holds) |
| `doctor-managed-config-refused` on the client | The configuration the hub sent does not pass the client's checks. The client keeps the configuration it runs | Run `ze show log recent \| limit level warn \| limit component daemon.managed` on the client to read the cause. Then correct the client's configuration on the hub and commit it there. The warning clears when the client accepts the next configuration, when the hub holds the configuration the client runs, or when the hub has no configuration for the client any more |
| `doctor-managed-config-waiting` on the client | The hub has no configuration for this client now. The warning says why, and names the label that is not set when that is the cause. The client keeps the configuration it runs and stays connected | Correct the cause on the hub: `ze show fleet assignment` there shows what each device is assigned. Nothing is wrong on the client. It fetches again by itself when the hub has a configuration for it, and the warning clears then |
| `doctor-managed-relay-profile-invalid` on the client | The `relay-profile` of the client's `client` block names no authorization profile, or its name has more than 256 bytes or a character that does not print. The hub may run no command on the client | On the hub, open the client's configuration with `ze config edit client-<name>.conf`. Name a defined profile, `read-only` or `admin`: `set bus hub client <name> relay-profile read-only`, then commit. A commit on the client is refused, because the hub owns its configuration |
| `doctor-managed-report-failed` on the client | A periodic `inventory-report` or `health-report` failed to collect, exceeded 64 KiB, timed out after 30 seconds, or was refused by the hub (configuration sync and heartbeats continue) | Run `ze show doctor` and verify hub connectivity and hub version; the warning clears automatically on the next accepted report of that kind |
| `doctor-managed-history-checkpoint-failed` on the hub | A hub metric history checkpoint or deletion-intent flush failed against the store (dirty samples stay in memory for retry) | Run `ze show data check` and `ze show fleet sample storage` to verify store health and checkpoint age |
| `doctor-managed-history-capacity-pressure` on the hub | Hub metric history reached `device-budget-bytes` or `hub-budget-bytes` and evicted oldest buckets first (recent samples and latest readings stay kept) | Run `ze show fleet sample storage`, then raise `bus hub history device-budget-bytes` / `hub-budget-bytes` or shorten `retention-days` if needed |
| `doctor-managed-history-corrupt` on the hub | A persisted metric history latest record or shard failed validation at startup (healthy shards stay readable) | Run `ze show data check`; the next valid sample report replaces the corrupt key, or remove it with `ze data rm` |
| `doctor-managed-alarm-write-failed` on the hub | Persisting a hub fleet alarm shard failed (live alarms stay derived in memory and dirty shards remain queued for retry while durability is degraded) | Run `ze show data check` and `ze show fleet alarm`, then repair the daemon state store before the next alarm flush |
| `doctor-managed-alarm-corrupt` on the hub | A persisted fleet alarm shard failed byte-bound, version, or schema validation at startup (healthy shards stay readable and live alarms continue to be derived) | Inspect `ze show fleet alarm` and `ze show warnings`; the next alarm state transition replaces the damaged shard |
| `doctor-managed-chain-drift` on the client or hub | A managed client and its hub disagreed on their SHA-1 configuration hash chain and both diff resync and full configuration replay failed to converge (the client keeps running its last committed configuration, and the hub opens `config-resync-failed` for non-verify failures) | Run `ze show fleet \| status` on the client and `ze show fleet alarm` / `ze show doctor` on the hub to see the chain hashes and failure cause, fix the reported issue, and let the client resync or reconnect |
| `doctor-managed-chain-unreadable` on the client or hub | The persisted hash-chain key (`meta/managed/chain-state` on a client or `meta/managed/client/<name>/chain` on a hub) failed storage read, write, or strict JSON decode (never treated as absent) | Run `ze show data check` to inspect the state store; the next confirmed full configuration replay overwrites and heals the key |
| `doctor-managed-audit-write-failed` on the hub | Persisting a batch of fleet audit pages or the audit manifest failed (configuration delivery continues and previously published audit rows remain readable) | Run `ze show data check` and repair the daemon state store before the next fleet audit batch writes |
| `doctor-managed-audit-dropped` on the hub | The hub fleet audit admission queue dropped events under overload, or a managed device reported an overflow gap in its offline mode-change receipt outbox | Inspect hub storage latency with `ze show data check`, review `ze show warnings`, and check affected devices with `ze show fleet devices` |
| `doctor-managed-audit-corrupt` on the hub | One or more persisted fleet audit manifest or page keys under `meta/fleet/audit/` failed validation on startup load and were skipped while healthy pages remained readable | Run `ze show data check` to inspect damaged keys under `meta/fleet/audit/` |
| `doctor-managed-audit-receipt-gap` on the client | The device's offline fleet mode-change receipt outbox (`meta/managed/audit-receipts`) exceeded 1,024 unacknowledged entries and evicted oldest receipts, or failed read or decode | Run `ze show data check` and `ze show fleet \| status` on the device. Reconnect to the hub so the device drains pending receipts and reports any gap |
| `doctor-managed-client-rejected` on the hub, the reason starts with `holding:` | The same: that client holds | See [When a Client Holds](#when-a-client-holds) |
| A client holds after `request fleet enable` | The client was changed while it was out of the fleet | See [When a Client Holds](#when-a-client-holds) |
| `request fleet enable` is refused: the configuration names no hub | The client's configuration has no `client` block, so the client has no hub to rejoin | Add the `client` block to its configuration on the hub. Then run `ze init --managed --force` on the client, and start it |
| `show fleet \| status` shows `managed` false | The client left the fleet with `request fleet disable`, and takes nothing from its hub | Run `ze request fleet enable` on the client |
| `show fleet \| status` shows `managed` true and `client` `not-started` | The client was started outside the fleet, and `request fleet enable` ran after that | Restart Ze on the client: the hub connection starts at `ze start` |
| `show fleet \| status` shows `managed` true and `client` `stopped` | The client's configuration names no hub | See the `doctor-hub-client-missing` row |
| `show fleet \| status` shows `managed` true and `client` `stopped`, and the configuration names a hub | The client left the fleet with `request fleet disable`, and `meta/instance/managed` was then written back to `true` with `ze data write` or `update data key`. A raw write starts no client | Run `ze request fleet enable` on the client |
| `show fleet \| status` shows `managed` true and `client` `stopped`, and the client logged `config-hub-invalid` at start | The client could not read the `client` block of its configuration, so it started no hub client | Correct the `client` block in its configuration on the hub, and check it there with `ze config validate`. Then run `ze init --managed --force` on the client, and start it |
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedClientRejected, checkManagedListenerUnbound, checkManagedAlarmWrite, checkManagedAlarmCorrupt, checkManagedChainDrift, checkManagedChainUnreadable, checkManagedAuditWrite, checkManagedAuditDropped, checkManagedAuditCorrupt -->
<!-- source: internal/component/managed/hub/doctor_codes.go -- CodeDoctorManagedAuditWriteFailed, CodeDoctorManagedAuditDropped, CodeDoctorManagedAuditCorrupt -->
<!-- source: cmd/ze/hub/managed_owner.go -- startAtBoot, state -->
<!-- source: internal/component/managed/hub/managed_doctor.go -- authRefused, notifyDropped, appendChainHealth -->
<!-- source: internal/component/managed/doctor.go -- checkHubReachable, checkHubClientDeclared, checkManagedDiverged, checkManagedChain, checkManagedChainDrift, checkManagedAuditReceipts -->
<!-- source: internal/component/managed/register_doctor_codes.go -- CodeDoctorManagedReportFailed, CodeDoctorManagedAuditReceiptGap -->
<!-- source: internal/component/managed/report.go -- startSessionReporter, ProjectFleetHealth -->
<!-- source: internal/component/managed/client.go -- configFetchTimeout, handleConfigChangedRequest -->
<!-- source: internal/component/managed/cmd_fleet.go -- noDeclaredHub, daemonClientReport, reportOf -->

## Reference

### `ze init` Options for a Managed Client

| Option | Meaning |
|--------|---------|
| `--managed` | Make this Ze a managed client |
| `--hub-ca <file>` | The hub's root, one PEM certificate of a certificate authority. Needs `--managed` |
| `--hub-trust-first-use` | Keep the certificate authority the hub presents on the first connection. Needs `--managed`, and cannot be given with `--hub-ca` |
| `--system-name-server <servers>` | First-start DNS server(s) stored in `meta/managed/hub/dns-server` for initial config fetch when the hub is a hostname (for example `"192.0.2.53 source-address auto"`). Needs `--managed`; refuses hostnames |
| `--force` | Replace an existing store, to provision again |
<!-- source: internal/plugins/init/main.go -- Run, managedInitFromFlags -->

### `ze start` Flags

The flags go before the command: `ze --server 10.0.0.1:1791 start`.

| Flag | Environment | Meaning |
|------|-------------|---------|
| `--server <host:port>` | `ze.managed.server` | Hub address |
| `--name <name>` | `ze.managed.name` | Client name |
| `--token <secret>` | `ze.managed.token` | Client secret |
| `--connect-timeout <duration>` | `ze.managed.connect.timeout` | Time allowed to reach the hub, for each attempt: to connect, to check the hub's certificate and, at the first start, to authenticate. Fetching the configuration has its own bound of 30 seconds. Default `5s` |
| `--system-name-server <servers>` | `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` | Override DNS server(s) (`CLI > env > config`, for example `"192.0.2.53 source-address auto"`). Used on first start before config fetch and as a runtime override thereafter |
| (none) | `ze.managed.tls.insecure` | Do not check the hub's certificate. For development only: the client then sends its secret to a hub it did not check |

`--server`, `--name` and `--token` replace what `ze init` stored, and what the
`client` block of the configuration says, for as long as that Ze runs. Use them
for a first start and for troubleshooting.
<!-- source: cmd/ze/ze_core_dispatch.go -- zeParseGlobalFlags -->
<!-- source: cmd/ze/ze_core_start.go -- hubClientEndpoint, readManagedBootstrap -->

### The `client` Block of a Client's Configuration

| Leaf | Meaning |
|------|---------|
| `address`, `port` | The hub's IP address or DNS name and TCP port. Write an IPv6 address without brackets: `2001:db8::1` |
| `secret` | The client's secret on the hub |
| `ca <name>` | Optional. A `pki ca` entry that holds the hub's root. It replaces the root the client's store keeps |
| `source-address <ip \| auto>` | Required. The local address the client connects from, or `auto` to let the operating system choose (`0.0.0.0` and `::` are refused). At `ze start`, a client block without a usable source stays in the configuration and is not contacted while the device runs its local configuration; the first start before any configuration exists uses the operating system's choice |
| `relay-profile <profile>` | Optional. The authorization profile that limits the commands the hub may run on this client: a profile under `system authorization`, or the built-in `read-only` or `admin`. Without it the hub may run none. The client runs at most four of them at once. Operators run commands from the hub via `request fleet command device <name> run|operate|help`, `request fleet command label <k=v> run`, and `monitor fleet command device <name> run`. The leaf changes nothing for the users who log in to the client |

Ze refuses a commit whose `relay-profile` names no profile. It also refuses a name
of more than 256 bytes, or one with a character that does not print, because the
client states the name to its hub. To use such a profile, rename it under
`system authorization`. If the client starts with a name Ze refuses, it keeps its hub connection, takes its configuration as
before, and reports `doctor-managed-relay-profile-invalid`. Correct the name on
the hub, in the client's configuration. If the client already holds a change
made on the client itself, the correction applies only when
[the hold ends](#end-the-hold).
<!-- source: internal/component/managed/relay_profile.go -- judgeRelayProfile, relayProfileHubFix, ReportRelayProfile -->

A profile that allows `update data key` or `delete data key` still cannot change
the client's local administrator login (`meta/auth/local/`), its hub-link
settings (`meta/instance/`), or its managed state (`meta/managed/`): the device
refuses those commands when the hub sends them.
<!-- source: pkg/zefs/keys.go -- KeyLocalAdminPassword -->
<!-- source: internal/component/config/storage/cli/data_rpc_relayed.go -- hubLinkFromHubError, localLoginFromHubError -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataKeyUpdate, handleDataKeyDelete -->

On the hub, check `relay-grant` and `relay-profile` in `show fleet devices` or
`show fleet device | limit name <name>`, then run commands with `request fleet
command device <name> run "<cmd>"`, `operate "<cmd>"`, `help ["<prefix>"]`,
`request fleet command label <k=v> run "<cmd>"`, or `monitor fleet command
device <name> run "<cmd>"` (each execution bounded to 4 concurrent device slots,
64 hub-wide, 4 MiB total output, and 5 minutes; on-request inner-line Tab
completion times out at 2 seconds). If a cancelled command ignores cancellation
or waits in a plugin, Ze answers the operator within the stop grace while the
unfinished work holds its device slot (`relay-held` in `show fleet | status`;
inspect with `ze show system goroutines | limit mode blocked` on the device, or
restart `ze` to end it).
<!-- source: internal/component/managed/cmd_relay.go -- registerRelayCommands, ExecuteRelayGroupRead -->
<!-- source: internal/component/managed/hub/managed_relay.go -- HubRelayMaxPerDevice, HubRelayMaxTotal, HubRelayCompletionTimeout -->
<!-- source: internal/component/managed/relay_pool.go -- RelayPool, RelayPool.Held, relaySlots -->
<!-- source: pkg/fleet/relay.go -- RelayOutputBytesMax, RelayDurationMax -->

<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- bus hub client uses zt:endpoint -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping endpoint, address and port -->

A client that was provisioned with `--hub-ca` or `--hub-trust-first-use` needs
no `ca`. Use `ca` to put the hub's root in the configuration instead: paste
what `ze show pki local-ca pem` prints into a `pki ca` block, and name that
block.

```ze-guide-fleet-ca
pki {
    ca fleet-hub-root {
        certificate "-----BEGIN CERTIFICATE-----
MIIB...
-----END CERTIFICATE-----";
    }
}
```
<!-- source: internal/component/config/loader_extract.go -- extractHubClientConfig -->
<!-- source: internal/component/managed/tls.go -- clientTLSConfig -->

### What the Client Keeps in Its Store

| Key | Holds | Written by |
|-----|-------|------------|
| `meta/instance/managed` | `true` for a managed client, `false` for one that left the fleet | `ze init --managed`, `request fleet disable`, `request fleet enable` |
| `meta/instance/name` | The client's name | `ze init` |
| `meta/managed/hub/address` | The hub's address, for the first start | `ze init --managed` |
| `meta/managed/hub/token` | The client's secret, for the first start | `ze init --managed` |
| `meta/managed/hub/ca` | The hub's root | `ze init --hub-ca`, or the first start with first use |
| `meta/managed/hub/trust` | `first-use` when first use was chosen | `ze init --hub-trust-first-use` |
| `meta/managed/hub/dns-server` | First-start DNS server(s) used only before the first configuration is fetched | `ze init --managed --system-name-server`, `ze-host appliance init --managed --system-name-server` |
| `meta/managed/base-version` | The hash of the last configuration the hub gave this client. See [When a Client Holds](#when-a-client-holds) | The client: at its first start, each time it applies a configuration from the hub, and when the hub confirms that it holds the configuration the client runs |
| `meta/managed/chain-state` | Persisted SHA-1 configuration hash chain state (`version` + 40-hex `chain`) | The client: at its first start, after applying a diff or full replay, and when re-anchoring on a `current` reply |
| `meta/managed/audit-receipts` | Bounded offline outbox (up to 1,024 entries) of local `fleet.disable` and `fleet.enable` mode-change receipts awaiting hub acknowledgement | `request fleet disable`, `request fleet enable`, and the client receipt drain on reconnect |

`request fleet disable` and `request fleet enable` change
`meta/instance/managed` with no change to the client's configuration. See
[Leave and Rejoin the Fleet](#leave-and-rejoin-the-fleet).
<!-- source: internal/component/managed/cmd_fleet.go -- storeManagedFlag -->
<!-- source: pkg/zefs/keys.go -- KeyManagedHubAddress, KeyManagedHubToken, KeyManagedHubCA, KeyManagedHubTrust, KeyManagedFirstStartDNS, KeyManagedBaseVersion, KeyManagedChainState, KeyManagedAuditReceipts -->
<!-- source: internal/component/managed/baseline.go -- StoreBaseline -->
<!-- source: cmd/ze/ze_core_start.go -- isManaged -->

The design, the protocol and the reasons are in
[the architecture page](https://github.com/ze-software/ze/blob/main/docs/architecture/fleet-config.md).


## Related tasks

- [Choose a TLS certificate](https://ze-software.net/release/master/guides/configuration-model/#tls-certificates-from-the-pki-store) — Refer to a certificate in the PKI store.
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Watch a fleet in the browser](https://ze-software.net/release/master/guides/fleet-interface/) — See when a hub serves web pages for its devices.


## Feature overview

- [Fleet Management](https://ze-software.net/release/master/features/#feature-fleet-management) — Distribute each router’s configuration from a central hub.


## Implementation evidence

- [Fleet Management](https://ze-software.net/release/master/reference/feature-status/#feature-fleet-management) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
