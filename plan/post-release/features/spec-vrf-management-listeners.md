# Spec: vrf-management-listeners -- Management listeners in `network { instance }`

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | mgmt-security |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); putting management listeners in a `network-instance` needs them first |
| RFC gaps | - |
| Depends | `spec-vrf-3-linux-instances`, `plan/post-release/features/spec-vrf-4-protocols-and-services.md` (contracts K-10, K-12, K-13 and K-20). Phase 7 alone: `spec-env-cli-layering-and-system-log` |
| Phase | 7 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

An operator wants to manage the router through a VRF of its own, for example `mgmt`, so that the customers and the internet side of the router cannot reach SSH or the web interface. Today every management service of Ze answers in the main router only. An interface that goes into a VRF loses all management.

This is child 4b of `spec-vrf-4-protocols-and-services.md`. The parent holds the shared contracts, and its AC-10, AC-15, AC-16, AC-29, AC-31 (for SSH) and AC-33 belong here. This child owns the inbound listeners. The outbound clients (TACACS+, RADIUS, DNS, RPKI, NTP, syslog) belong to child 4c.

**Owner choice, 2026-12-21.** The services already have named `server` entries that use the shared YANG grouping `zt:listener`. That grouping gets the leaf `network-instance`, with `default` as its default. One service can then have several entries, in different instances, also with the same address and port.

**What must hold**

- A listener in an instance answers there, and nowhere else. It never falls back to the main router (K-12).
- A change of the instance alone moves the listener. Today the reload compares addresses only, so it would do nothing.
- A VRF device that is lost and comes back gets its listeners back with no commit (K-10).
- A commit cannot take away the listener that its own session needs, except as a confirmed commit.
- What cannot work is refused by name, with the fix.

**On VPP** the scope is frozen. This spec refuses an instance on a listener. `plan/post-release/features/spec-vrf.md` and `spec-bgp-netns` own what makes it work.

VyOS had two defects here, T9559, corrected on 2026-11-05. Both are pitfalls for Ze:

| VyOS commit | Defect | Ze criterion |
|-------------|--------|--------------|
| `1b5bdef24` | `vrf default` was taken as a device named `default`; binding the test socket failed and was reported as "port already used" | AC-3 |
| `0949562e1` | A missing or misspelt VRF made the port check report the port as free, so the error went unnoticed | AC-4 |

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-4-protocols-and-services.md` - the contracts and the criteria of this child
  → Constraint: K-10, a commit under `network` or `interface` makes a lost device again before SSH moves; every other commit is refused while the device is absent
  → Constraint: K-12, a socket with an instance never falls back to the default instance
  → Constraint: K-13, interfaces first, then SSH, then the protocols
- [ ] `docs/architecture/iface/management.md` - VRF devices and what a socket in one receives
  → Constraint: a socket holds the index of its device, so a device that is made again needs a new socket
- [ ] `docs/architecture/bfd.md` - "A loop follows the VRF device of its instance", the model for a socket that waits
  → Decision: any service with a socket bound to a device uses the same follower
- [ ] `docs/architecture/core-design.md` - the rulings of 2026-11-26 and 2026-12-24 on a start
  → Constraint: a listener that cannot be served stays down alone, and a refused text runs the last configuration that ran
- [ ] `docs/architecture/config/apply-ordering.md` - "Management and routing" and "A lost VRF device"
- [ ] `docs/architecture/config/yang-config-design.md` - lockout ruling of 2026-12-12, source lists, one definition for each YANG type
- [ ] `docs/architecture/web-interface.md` - "TLS", the names in the self-signed certificate
- [ ] `docs/architecture/pki/tls-listeners.md` - certificates on listeners

**Key insights:**
- The VRF device of an instance has the name of the instance. `networkinstance.Ref.Device` answers an empty name for `default`, so `default` is never looked up as a device.
- For TCP, Linux accepts the same address and port once in a VRF and once outside it. For UDP it does not. This is why the services that take the leaf are TCP services.
- REST serves loopback addresses only, because it has no TLS. Ze gives an instance no loopback address (A-4, tried in Phase 1), so REST cannot run in one.
- An empty `server` list does not mean "no listener". Each service then listens at an address of its own, and most checks of today do not know it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` - `grouping listener` has `ip` and `port`. Fifteen lists use it.
- [ ] `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` - defines the typedefs `network-instance-label` and `network-instance-name`, and imports `ze-types`. A use of the typedef in `ze-types` would be an import cycle.
- [ ] `internal/component/config/listener.go` - `DiscoverListenerServices` finds each `ze:listener` list in the schema. `CollectListeners` makes a `ListenerEndpoint` for each entry, and `FindListenerConflict` compares protocol, address and port. No field holds an instance.
- [ ] `internal/component/config/cli/cmd_validate.go` - reports a conflict as `config-listener-conflict`.
- [ ] `internal/plugins/networkinstance/validate.go` - `validateNetworkInstanceTree` refuses a listen address that only an interface of a named instance holds, for every listener service (`listenAddressUse`).
- [ ] `cmd/ze/hub/listener_migrate.go` - `listenerMigrator` moves web, looking glass, MCP, REST, gRPC and SSH on a reload. `Reconfigurable`, `serviceChange`, `listenerDiff` and `detectConflicts` use address strings only. gNMI and the Prometheus exporter are not in it. A service that the new configuration switches off, or whose block is gone, keeps its listeners open, because `buildChanges` makes no change for it. `Reconfigure` of web, looking glass, MCP, REST and gRPC refuses an empty list, and the one of SSH reads it as 127.0.0.1:2222.
- [ ] `cmd/ze/hub/mgmt_auth_reload.go` - refuses a changed login of a running service. It also refuses a change of `enabled` for MCP (`mcpAuthReloader`) and gNMI (`checkGNMIAuthReload`), when the configuration decided at the start that the service runs. A deleted block is accepted, and the service goes on.
- [ ] `cmd/ze/hub/main_reload.go` - SSH moves inside the transaction, at the management boundary, after the interfaces. The other listeners move after the plugin transaction. A failure moves the earlier ones back.
- [ ] `internal/component/ssh/ssh.go`, `internal/component/web/server.go`, `internal/component/api/grpc/server.go`, `internal/component/lg/server.go`, `cmd/ze/hub/service_mcp.go` - each opens its sockets with `net.ListenConfig`, keeps them with the address as key, and opens a new one before it closes an old one.
- [ ] `internal/component/api/rest/server.go` - the same, and `NewRESTServer` and `Reconfigure` refuse each address that is not loopback.
- [ ] `internal/component/gnmi/server.go`, `cmd/ze/hub/service_gnmi.go` - one listener. `gnmiBuildImpl` takes the first `server` entry and warns that it ignores the others. No reload moves it.
- [ ] `internal/component/telemetry/exporter/server.go` - opens every configured entry at the start. No reload moves one.
- [ ] `cmd/ze/hub/source_access.go`, `cmd/ze/hub/api_infra.go`, `internal/component/config/environment.go`, `internal/component/config/loader_extract.go`, `internal/component/config/lg_transport.go` - `ze.web.listen`, `ze.mcp.listen`, `ze.gnmi.listen`, `ze.looking-glass.listen`, `ze.api-server.rest.listen` and `ze.api-server.grpc.listen` replace the configured entries. SSH and Prometheus have no such variable.
- [ ] `internal/core/sourceaccess/commit_guard.go`, `commit_check.go` - `CheckCommitLockout` refuses a plain commit whose source lists or registered checks end the access of its session. No check asks whether the listener of the session is still there. `CommitOrigin` has the local address of the session, and no instance. `SupportsConfirm` is false for REST, gRPC, gNMI, MCP, the web terminal, the web upload and a restore.
- [ ] `internal/component/config/commit_lockout.go`, `LockoutMap` - gives a block that a registered check reads without its inactive parts. The blocks of the source lists, `environment` and `policy`, stay as they are written, because no registered check reads them today.
- [ ] `internal/component/config/listener_defaults.go`, `RegisterListenerWhenListEmpty` - the services that listen although their list is empty. Only `ze doctor` reads it (`CollectListenersWithDefaults`). The conflict check and `ze config validate` do not see these listeners.
- [ ] `internal/component/config/service_blocks.go`, `internal/component/config/tree_validators.go` - what a start leaves out. A service is registered as a whole block, so a refusal inside one `server` entry takes out the whole service. The check of the network instances has no block, so it refuses the whole text. A check for one entry (`RegisterEntryTreeValidator`) sees that entry alone.
- [ ] `internal/component/iface/instance_lockout.go` - `refuseSessionInterfaceMove` refuses a plain commit that moves the interface of the session to another instance. Its text says that the services answer in the default instance only.
- [ ] `internal/core/selfcert/selfcert.go` - `WebCertHosts` and `interfaceHosts` leave out the addresses of a named instance.
- [ ] `internal/component/doctor/checks_listener.go` - tries to open each configured endpoint, in the default instance.
- [ ] `internal/component/cli/sshclient/client.go` - a shell command such as `ze show version` reaches the daemon over SSH at `ze.ssh.host`, then at the address in the store, then at `127.0.0.1` port 2222, always from the default instance.
- [ ] `internal/core/vrfnet/vrfnet.go`, `internal/core/vrffollow/follower.go` - `Listen` opens a socket on a VRF device and fails when it is absent. `Follower` tells a user of a device its index, and 0 when it is gone.

**Behavior to preserve:**
- An entry with no `network-instance`, or with `default`, opens the same socket as today.
- Two entries of one instance that overlap are a conflict, with the same code and the same text.
- A new socket opens before the old one closes, and a failure moves everything back.
- An established SSH session stays when its listener moves. The kernel ends it only when its interface changes instance.
- A source access list belongs to the service and is checked on the connection.
- A listener that needs TLS or a login off loopback needs both in an instance too.

**Behavior to change:**
- The shared grouping has the leaf `network-instance`. Seven services accept another value than `default`. The others refuse it by name.
- A listener is identified by its instance and its address, in the conflict check, the reload, the doctor and the reports.
- A listener in an instance waits for its device, and opens again on a new one.
- gNMI opens every `server` entry. A commit moves the listeners of gNMI and of Prometheus.
- After a commit, a running service listens exactly where a start would. Today a removed listener stays open until the restart, and a commit cannot switch MCP or gNMI off.
- A plain commit that takes away the last listener that its own session can use is refused.
- The commit, the reload and `ze config validate` see the listener of an empty list.
- At a start, one `server` entry that cannot be served stays down alone.

### Every place that opens a management socket

Found with a search over `internal`, `cmd` and `pkg` for `net.Listen`, `ListenConfig`, `ListenPacket`, `ListenUDP`, `ListenAndServe` and `vrfnet.`. Positive control: it finds the BFD transport and `bindListeners` of SSH.

| Socket | Takes the leaf | Why |
|--------|----------------|-----|
| SSH, web, gRPC, gNMI, MCP, looking glass, Prometheus exporter | Yes | TCP services that an operator or a program uses to manage or watch the router |
| REST | Refuses it | It serves loopback only, because it has no TLS. The fix names gRPC |
| `bus hub server` (plugins and managed routers) | Refuses it (C-1) | The plugin programs that Ze starts connect to it from the main router |
| `as112` (two lists), `geodns`, `dns-resolver` | Refuses it (C-1) | They answer on UDP and TCP. For UDP, Linux does not accept one address and port in a VRF and outside it. They also send their own queries in the main router |
| `l2tp` | Refuses it (C-1) | The tunnels of the kernel and the subscriber routes are in the main router |
| BMP receiver | Refuses it (C-1) | Its routes go into the RIB of the main router. A session from a VRF needs the protocol work of the parent |
| WireGuard `listen-port` | Has no leaf | The kernel holds the socket, and the list does not use the grouping. The VRF of a WireGuard interface is a choice of `network { instance }` |
| `ze.pprof` | Has no leaf | Loopback only, for a developer on the router |
| `ze.ssh.ephemeral` | Has no leaf | Loopback only, for tests and the first start |
| Update server (`ze update serve`, `update serve start listen`) | Has no leaf | Its address comes from a command, not from the configuration |
| RADIUS CoA, DHCP, TFTP and image servers | Have no leaf | They serve subscribers and booting machines, not the management of the router. Their lists do not use the grouping |
| BGP, BFD, OSPF, LDP, RSVP-TE, IKE, router advertisements | Have no leaf | Protocols. The other children of the parent own them |
| Unix sockets, container and appliance agents | Have no leaf | A Unix socket is in no VRF |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Shared listener grouping | `internal/component/config/yang/coreyang/ze-types.yang`, `grouping listener` | Gives each listener `ip` and `port` | Extends: one leaf more, in this one place |
| Instance name type | `ze-network-instance-conf.yang`, typedef `network-instance-name` with `ze:reference` | Offers and judges the names of the instances | Moves to `ze-types`, so that the grouping can use it. The reference source stays in the plugin |
| Listener discovery and conflict check | `internal/component/config/listener.go`, `DiscoverListenerServices`, `FindListenerConflict` | Finds the listeners from the schema and compares them | Extends: an endpoint has its instance, and the comparison starts with it |
| Facts that a service registers for its listeners | `listener.go`, `RegisterListenerProtocols` and its siblings | Each service states what the schema cannot say | Extends: one more registration, "this service can listen in an instance" |
| Refusal of an address of another instance | `internal/plugins/networkinstance/validate.go`, `listenAddressUse` | Refuses an address that a named instance holds | Extends: judges the address in the instance of the entry |
| Socket in a VRF | `internal/core/vrfnet`, `Listen` | Opens a TCP listener on the VRF device, and never falls back | Reuses |
| Follower of a device | `internal/core/vrffollow`, `Follower` | Calls its user when a device goes or comes | Extends: a listener that uses it, for every service |
| Listener migration | `cmd/ze/hub/listener_migrate.go`, `listenerMigrator` | Moves the listeners on a reload, and back on a failure | Extends: compares instance and address, and gets gNMI and Prometheus |
| Management boundary | `cmd/ze/hub/main_reload.go`, the management apply hook | SSH moves after the interfaces and before the protocols | Reuses, with no change of the order |
| Lockout check | `internal/core/sourceaccess`, `RegisterCommitCheck`, `CommitOrigin` | Refuses a plain commit that ends its own access | Extends: one more registered check, and the origin knows its instance |
| Service that cannot be served at a start | `cmd/ze/hub`, `notStarted` and `reportServiceNotStarted` | Keeps a service down, and names it in the log and in `ze doctor` | Reuses, for one entry |
| Doctor probe of listeners | `internal/component/doctor/checks_listener.go` | Tries each endpoint | Extends: tries it in its instance |
| Self-signed certificate names | `internal/core/selfcert`, `WebCertHosts` | Lists the addresses of the main router | Extends: takes the instance |
| Listener of an empty list | `internal/component/config/listener_defaults.go`, `RegisterListenerWhenListEmpty` | Says which service listens although its list is empty, and at which address. Only `ze doctor` asks it | Extends: the commit, the reload, the lockout check and `ze config validate` ask it too |
| What a start leaves out | `internal/component/config`, `RegisterEntryTreeValidator`, `RegisterServiceBlock` | Leaves out one entry, or one whole service | Extends: a check of a `server` entry sees the whole configuration, and leaves out that entry and not its service |
| Refusal of a changed setting of a running service | `cmd/ze/hub/mgmt_auth_reload.go`, `mcpAuthReloader`, `checkGNMIAuthReload` | Refuses a change of `enabled`, of the login and of TLS for MCP and gNMI | Extends: `enabled` is applied. The login and TLS stay refused |

## Design

### Configuration

The leaf is `network-instance`, in `grouping listener`. Its type is `network-instance-name` and its default is `default`. The two typedefs move from `ze-network-instance-conf` to `ze-types`, and their two users of today import them from there. A build without network instances has no reference source for the type. There the only value is `default`, and the refusal says that this Ze has no network instances.

SSH in `mgmt` for the network team, and in the main router for commands on the router itself:

```
network {
    instance mgmt {
        table 1000;
        interface [ eth0 ];
    }
}
environment {
    ssh {
        enabled true;
        server local {
            ip 127.0.0.1;
            port 2222;
        }
        server mgmt {
            ip 0.0.0.0;
            port 22;
            network-instance mgmt;
        }
    }
}
```

Two entries can also have the same address and port:

```
environment {
    web {
        enabled true;
        server main { ip 0.0.0.0; port 3443; }
        server mgmt { ip 0.0.0.0; port 3443; network-instance mgmt; }
    }
}
```

### What an address means

| The entry says | Meaning |
|----------------|---------|
| `0.0.0.0` or `::`, no instance | Each address of the main router, as today. No address of a named instance |
| `0.0.0.0` or `::`, `network-instance mgmt` | Each address of the interfaces of `mgmt`, also one that comes later |
| An address that an interface of `mgmt` holds, `network-instance mgmt` | That address |
| An address that only an interface of another instance holds, the main router included | Refused. The message names the interface, its instance, and the line that corrects the entry |
| A loopback address, `network-instance mgmt` | Refused, because Ze gives an instance no loopback address (A-4). The fix is `0.0.0.0`, an address of `mgmt`, or `network-instance default`. The address that counts is the one that Ze would open. MCP without `bind-remote true` and a web server with `insecure true` serve 127.0.0.1 only, whatever the entry says, so their entries are refused too, and the fix names that leaf. A variable or an option can also give a loopback address (AC-17) |
| An address that no interface has in the configuration, for example one from DHCP in the main router, or one from a router advertisement in an instance | Accepted, as today. The bind decides |
| The same address and port in two instances | Two listeners. No conflict |

A container port and a flat listener list have no instance. They count as `default`.

### The listener that follows its device

`internal/core/vrffollow` gets a listener that every service uses for an entry in a named instance. For the service it is one listener that stays: `Accept` waits while the device is absent, and returns connections again when it is back. Under it, the socket is replaced when the index of the device changes. So the accept loops, the TLS and the source lists of the services do not change. The hub makes one `Follower` for all of them. An entry of the default instance opens its plain socket as today and is not followed.

A socket is identified by a value with two fields, instance and address. `internal/core/vrfnet` defines it. Its text is the address alone for the default instance, and the address with the instance after it for the others.

There are two ways to open:

| Way | Used by | Device absent | Another error |
|-----|---------|---------------|---------------|
| Now or not at all | A commit and a reload, for each listener that is new | The commit is refused. Every listener stays as it was | Refused, as today |
| Now or later | A start; a listener that goes back after a refused commit, an abort, or the end of a confirm window | The listener waits, and a warning names it | As today |

A reload that does not change an entry leaves its listener alone, also when it waits.

### When the device is not there

| Moment | What happens |
|--------|--------------|
| Start, device absent | Ze makes the VRF devices before SSH, so the listener opens. If Ze cannot make one, the interfaces fail and the start fails, as today (K-10 (1)) |
| Start, somebody deletes the device before the listener opens | The listener waits. The other listeners serve |
| Device deleted while Ze runs | The connections through it end, because Linux removed it. The listener waits. The listeners of the other instances are not touched |
| Device made again | The listener opens on it, at most one second later when the open succeeds, with no commit |
| Device back, and the address is in use there | The listener tries again after one second, then after twice as long each time, up to one minute |

While a listener waits, `ze show doctor` and `show warnings` have this finding, and the log has the same text once:

```
warning  doctor-listener-instance-device
  environment ssh server mgmt: does not answer, because VRF device mgmt does not exist
  a listener in a network instance is bound to the VRF device of that instance, and never answers in the main router
  fix: <the fix that doctor-instance-device prints for the same device>
```

The finding is per listener. The fix is the text that the interface component already prints for a lost device, from the same function, so the two never disagree. The finding goes away when the listener opens.

### A configuration that cannot be served

A commit, a reload and `ze config validate` refuse each entry that the table of addresses or the table of sockets above refuses. A start follows the rulings of Ze for a start:

| The configuration at a start | What Ze does |
|------------------------------|--------------|
| An entry names an instance that is not configured | The text is refused, as for each name that points to nothing. Ze runs the last configuration that ran, and says so (`doctor-config-rescue`) |
| An entry of a service that cannot answer in an instance, a loopback address in an instance, or an address that only another instance holds | That entry stays down, and is never opened in the main router. The other entries serve. The log and `ze doctor` name the entry and the fix |
| The same, and it was the only entry of the service | The service stays down. It does not go back to the address of an empty list, because nobody wrote that address |
| A named instance with `interface backend vpp` | The start is refused for the instance itself, before a listener is judged (K-14). Ze runs the last configuration that ran |

Today an address that another instance holds makes a start refuse the whole text. With this spec, that check judges each `server` entry by itself. The other checks of a network instance stay as they are, and refuse the text.

### Where a service listens after a commit

After a commit or a reload, a running service listens exactly where a start with that configuration, the variables and the options would listen. A listener that such a start would not open is closed, and the commit prints each listener that it closes. All that decides at a start counts: `--web`, `--mcp`, `ze.web.listen` and its siblings, `ze.web.enabled` and its siblings, and `ze.ssh.ephemeral`.

An empty `server` list does not mean "no listener". This table is what a start does today:

| Service enabled, no `server` entry | Listens at |
|------------------------------------|------------|
| SSH | 127.0.0.1:2222 |
| Web | 0.0.0.0:3443 |
| Looking glass | 0.0.0.0:8443 |
| gNMI | 0.0.0.0:9339 |
| MCP | 127.0.0.1:8080 |
| REST | 127.0.0.1:8081 |
| gRPC | 127.0.0.1:50051 |
| Prometheus | 127.0.0.1:9273 |
| Any of them, with `enabled false` or no block | Nowhere, unless a variable or an option starts it |

Today only `ze doctor` knows these addresses. The commit, the reload and `ze config validate` then know them too, so two services that would open the same address are refused, also when nobody wrote one of the two (AC-25). The conflict check of a start stays with the written entries, so no start that works today is refused. The service that then cannot open its address stays down, and the log and `ze doctor` name both listeners and the fix. Today SSH and the web server leave only a warning in this case, and no finding. Such a router starts, but refuses each later commit or reload until the conflict is corrected. `ze config validate` does not know the variables and the options of the daemon.

A closed service keeps its server with no listener. So a later commit, or the end of a confirm window, opens it again, with the login it had. A service without a listener is not refused for a missing login. The sessions that are open stay, as after a move. A service that was off at the start still needs a restart to run, as today.

A commit can also set `enabled` of MCP and gNMI to `false` and back. Today both refuse this. A change of their login or of TLS still needs a restart.

Whether a removed listener closes at the commit is C-4.

### A commit that touches the operator's own access

Two checks judge a plain commit of a remote session. Both are part of `CheckCommitLockout`, so each surface that commits has them.

1. **The interface of the session moves.** This check exists. It stays. Its text changes, because a service can now answer in the instance.
2. **The listener of the session goes.** New. The commit is refused when the listeners before it accept the local address of the session, in the instance through which the session came in, and the listeners after it do not. It judges the listeners that Ze would really open: the entries, the address of an empty list, the variables and the options. The port may change: the operator can connect to the new one.

The second check also holds with no VRF at all. The ruling of 2026-12-12 (`yang-config-design.md`, Design decisions) asks a confirmed commit for each management change that locks out its own session. Today an SSH session can move the only listener to an address that it cannot reach, and the next login fails. It can also delete that listener: SSH answers there until the restart, and then no more, so a confirmed commit proves nothing. The rule of the section above ends the second case.

A session through `ze.ssh.ephemeral` is judged like each other one. Ze opens that listener on 127.0.0.1 only while the configuration has no SSH, so a commit that enables SSH replaces it. The commit passes when the new SSH listeners accept 127.0.0.1, as an empty list does.

The instance of a session comes from the listener that accepted it, not from its address, because two instances can hold the same address.

`commit confirmed` passes both checks. The operator then opens a new session through the new listener and accepts. If that fails, the window ends and Ze goes back. Going back opens the old listeners in the "now or later" way, so a lost device cannot stop it. The local console passes too.

A tool on REST, gRPC, gNMI or MCP has no confirmed commit, so it cannot remove its own listener. The message says to do this change over SSH or the web interface. When the router has neither, it says to add a listener first that keeps the access, or to use the console.

The check reads `environment`, so `LockoutMap` then gives that block in the form for a registered check, without its inactive parts. The check of the source lists reads the same block, and its answers must not change (`TestSourceListsReadTheLoweredEnvironment`).

### A router with SSH only in a VRF

A shell command such as `ze show version`, entered on the router, connects over SSH from the main router. With SSH only in `mgmt` it finds nothing. Ze accepts this configuration and gives a warning in the commit and in `ze show doctor` (`doctor-ssh-no-default-listener`), with the fix that keeps both: `set environment ssh server local ip 127.0.0.1`. The guide shows both entries. This is C-2.

### Environment variables and options

`ze.web.listen` and its siblings hold an address and a port. They replace these two, and keep the instance (parent AC-16, P-13):

| The configuration has | `ze.web.listen` is set |
|-----------------------|------------------------|
| No entry | One listener in the main router, as today |
| Entries in one instance | They are replaced by the value, in that instance. One line in the log names what was replaced, with the instance |
| Entries in two or more instances | The variable changes nothing. One warning, in the log and in `ze show doctor`, says so and names the entries |

Today a reload reads web, MCP, REST and gRPC from the configuration only, and so moves a listener away from the address of its variable. With one function that answers the listeners for the start, the reload and the lockout check, this ends. It comes with Phase 3, before a service with such a variable can listen in an instance. The doctor uses the same function from Phase 6 on.

This can be built now. Two parts of parent AC-16 need `spec-env-cli-layering-and-system-log.md`: the option that is derived from the variable, and the variable of the whole list entry, `ze.environment.web.server="mgmt ip 0.0.0.0 port 3443 network-instance default"`. They are Phase 7.

### Source access lists and the firewall

`allow-from` and `deny-from` stay on the service, and hold for its listeners in each instance. The service checks the address of the peer on the connection, so the lists work in a VRF with no change. A list for one entry alone is C-3.

The firewall sees a packet to a listener in `mgmt` in the input hook with the VRF device `mgmt` as its input interface, and not `eth0`. A rule with no input interface judges it as before. A rule for `eth0` in the input hook does not match it any more. The guide says so where it describes the move of the management card. Rules that name an instance belong to `plan/post-release/features/spec-vrf-7-firewall-and-conntrack.md`.

### VPP

With `interface backend vpp`, the commit, the reload and `ze config validate` refuse each listener entry with an instance other than `default`. The message names the entry and the instance, says that Ze has no VRF of the host on VPP, and gives the line that deletes the leaf. It is refused also when an operator has the Linux control plane of VPP enabled. The two VPP specs replace this refusal when their part works.

### The self-signed certificate

A web or looking-glass listener on a wildcard address with no named certificate gets a certificate with the addresses of its own instance (K-20). Each instance has its own, with a key of its own in the store. The key of the main router stays as it is, so its certificate does not change. The listener decides which certificate a client gets.

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/web-interface.md` | TLS | `internal/component/web` | "An address of a named instance is left out, because the listener is not reached there" | departs | True for a listener of the main router only. The certificate of a wildcard listener in an instance names the addresses of that instance (AC-21) |
| `docs/architecture/pki/tls-listeners.md` | Decision: rotation does not rebind the hub listeners | `internal/component/config` | "its own self-signed store and SAN hint" | departs | A service has one self-signed certificate for each instance it listens in, so its handle carries one name list for each. A rotation still keeps the sockets |
| `docs/architecture/pki/tls-listeners.md` | Decision: rotation does not rebind the hub listeners | `internal/component/lg` | "A reloaded config that starts no looking glass describes no listener. The running listeners stay, with their protocol" | departs | When a reload disables the looking glass (`enabled false`) or removes its block, Phase 3 closes its running listeners instead of leaving them open (AC-24), and a later commit or rollback reopens them |
| `docs/architecture/config/yang-config-design.md` | Service source access lists | `internal/component/config` | "named network instance, because the management services answer in the default" | departs | A service can answer in an instance. The move of the interface still needs `commit confirmed`, with another reason in the text (AC-14) |
| `docs/architecture/config/environment.md` | Listener Service Variables | `internal/component/config` | "`ip:port` format (multiple endpoints comma-separated, IPv6 bracket" | agrees | The value keeps this form. It has no instance, so it keeps the one of the configured entries (AC-17, AC-18) |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/networkinstance` | "Most routing protocols and services of Ze still run in the default instance only" | departs | Seven management services can run in an instance. The root of the commands does not change |
| `docs/architecture/hub-architecture.md` | What the daemon does at start | `cmd/ze/hub` | "or the running gNMI server's `environment gnmi enabled` (when config-driven)" | departs | A commit can switch gNMI off and on again (AC-24). A change of its login or of TLS is still refused, as the row says |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/core/vrffollow` | "Any service with a socket that is bound to a device can use the same" | agrees | The listener uses `Follower`, and is its second user |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/core/vrffollow` | "Down. When the device exists and the first sockets cannot be opened on it, the commit" | agrees | A new listener that cannot open refuses the commit too. A listener is stricter than BFD: a commit that opens one on an absent device is refused as well (K-10, AC-5b) |
| `docs/architecture/config/apply-ordering.md` | A lost VRF device | `internal/component/config` | "Both operations are addressing, so they run before the management boundary and before each" | agrees | This is why SSH finds the device in the commit of AC-5c |
| `docs/architecture/config/apply-ordering.md` | A lost VRF device | `internal/component/config` | "look never refuses a return. In two cases the plan is the one without the look, and Ze raises the" | agrees | A listener that goes back waits in place of a refusal, so it never stops a return either (AC-16) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "In Linux v7.3 a socket bound to a device holds the index of that device, and the deletion of the device does not change it. A device made again with the same name gets a new index, so the socket stays bound to the device that is gone." | agrees | The reason for the listener that follows its device. `vrf-mgmt-listener-device` runs it on a real kernel |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "For a packet received on a member of a VRF, Linux v7.3 compares the input interface of a routing rule with the VRF device, not with the member. The netfilter prerouting hook sees the packet twice, first with the member and then with the VRF device, and the input hook sees the VRF device. For an IPv6 packet, the input hook of Linux v6.12 sees the VRF device too." | agrees | What the guide says about a firewall rule for `eth0` |
| `standards/rfc/short/openconfig-gnmi-authentication.md` | Compliance Checklist | `internal/component/gnmi` | "[OPENCONFIG-GNMI-AUTHENTICATION-x-6] [MUST] Use a single gRPC endpoint service for all operations" | agrees | Each listener leads to the same one gRPC server, so every operation is on every listener |
| `standards/rfc/short/openconfig-gnmi-authentication.md` | Compliance Checklist | `internal/component/gnmi` | "[OPENCONFIG-GNMI-AUTHENTICATION-x-12] [MUST NOT] Fallback to unencrypted communication is prohibited." | agrees | Ze gives an instance no loopback address (A-4), so gNMI there needs TLS, or it is refused |
| `standards/rfc/short/rfc8522.md` | Compliance Checklist | `internal/component/lg` | "[RFC8522-6-1] [REQUIRED] The use of HTTPS is required to ensure a high level of security, privacy, and confidentiality during transit." | agrees | The rule holds for each connection, whatever the instance of its listener |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed modules go through the same cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Git gets the YANG source, and no generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature X" | agrees | The instance of a listener is a setting of the listener, and is defined with it. The list of instances stays with its plugin |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD is not touched, except for the module its type comes from |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | No BFD client changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "offers adoption when it opens" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity (account and origin)." | agrees | Editing sessions do not change. The instance of a connection is no part of the identity |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set` permission" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are verb first" | agrees | No session verb changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source lists of a service are checked by the service itself" | agrees | The service checks each connection, in each instance (AC-23) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | WireGuard does not use the shared grouping and is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is Ze's one named list of addresses and prefixes" | agrees | The source lists of a service still take `@name`, also for a listener in an instance |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "may stand alone in any address list and means nobody" | agrees | No list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is accepted and blocks nobody: writing `none` is explicit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references by `@name` lives under `policy`" | agrees | `network-instance` names an instance without `@`, as each reference to one does today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source of its members by the form of its entries" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined empty group alongside other members." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A nonempty group with no address of the table’s family is refused" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | The lists stay on the service, with this rule, in each instance (C-3) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Equal-length matches on both service lists deny access." | agrees | The same rule in each instance |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | The new check covers the two cases that are open today: a listener that moves away, and one that is removed (AC-15). A tool with no confirmed commit gets the refusal too |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group has at most one membership source" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`, referenced as" | agrees | The row is superseded, and no group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The two 2026-12-18 rows above are superseded" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "factor it into a reusable grouping or typedef and reach it through YANG import" | agrees | The leaf is in the one grouping, and the type in the one module that the grouping can import |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "for IS-IS and OSPF key references" | agrees | Their YANG does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every service that contacts a configured server states the source address of its packets" | agrees | Clients belong to child 4c. A listener answers from the address it was reached at |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The source address of the row above is set on each server, not once for the service" | agrees | The instance is set on each entry too |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Ze has no built-in server." | agrees | No server to contact is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Completion lists the well-known public DNS servers" | agrees | That completion does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "On a service that binds its own listeners" | agrees | The rule needs one listener whose address the client can use. A listener in an instance is one more entry it can match, and child 4c takes the one in the instance of the server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "row above stands with the earlier-configuration start path: startup never cuts or prunes `policy`" | agrees | `policy` is not touched. An unknown instance name leads to the same earlier configuration (AC-4) |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "The token-position rule for operational commands stays unchanged." | agrees | No command changes its words |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | BGP is not touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | A looking glass in an instance needs its `auth-mode` too, because the leaf is on the service |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "Login form + session cookie (matching the web UI)" | agrees | The login does not depend on the listener |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | One handler serves each listener, in each instance |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | The rights of a user do not depend on the instance |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "is sent to the login page and returned to the page it asked for after login" | agrees | The pages do not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | `show gnmi` keeps `secret-set`. Only its address becomes a list |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | The same in an instance. Ze gives an instance no loopback address (A-4), so `secret` and `user` need TLS there |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | It answers on the listeners of the entry, in their instance |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "modifies an existing config line (such as inserting automatic members into a" | agrees | No configuration line is changed by Ze. A listen variable changes what Ze opens, and the log says it |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "Everything on the bus is a participant named by its configuration path." | agrees | The bus does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "replaces the destinations its messages have by registration" | agrees | The bus does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "limits who may address a participant. Absent means everybody" | agrees | The bus does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "exist on every participant: absent means everything declared, empty means nothing" | agrees | The bus does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "compile into one filter per participant" | agrees | The bus does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "The bus does not arbitrate between participants" | agrees | The bus does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "One display shows every registered default beside what the operator wrote" | agrees | The display does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "Keep allowing plaintext gNMI on loopback" | agrees | Ze gives an instance no loopback address (A-4), so gNMI in an instance needs TLS |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The login is the same in an instance |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route is concerned |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "goes to a destination peer on the direct rail" | agrees | No route is concerned |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "The dissemination role graph is compiled once per input generation" | agrees | No route is concerned |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/gnmi` | "commits its recorded changes (delta against its starting configuration)" | agrees | The commit of an API session does not change. The new check judges its result |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start interfaces first, then configured SSH independently of BGP" | agrees | An SSH listener in an instance opens at the same point, after its device is made |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | No protocol moves |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH waits for nothing new. A listener whose device is absent waits alone, and the others serve |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | No protocol moves |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Measure one second between the beginnings of successive protocol applies." | agrees | No protocol moves |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "when any eBGP peer is configured, and by `rib distance ibgp`" | agrees | No protocol moves |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Replace `firewall domain-group` with an address group" | agrees | No group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Move the bounded change log for sourced address groups" | agrees | No group changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command path names the subject and stops" | agrees | `show gnmi` keeps its path, and the pipes work on its rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A pipe operation works on the answer of the command before it." | agrees | Pipes do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The marker does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "a record holding scalar keys beside a nested list renders" | agrees | `show gnmi` has scalar keys beside the list `listeners`, and is printed by this rule |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command" | agrees | A listener moves by a commit, and no command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Each operational subject owns one rich, logically nested data tree." | agrees | The listeners of gNMI are in the answer of `show gnmi`, and get no command of their own |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "are standard pipe commands across subjects" | agrees | Pipes do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "fits the terminal horizontally" | agrees | Four short columns |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Identity-keyed maps no longer exist in" | agrees | `listeners` is a list of rows, and each row has its `name` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Carry both fields with distinct meanings on all five commands" | agrees | None of these commands changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Uniform route payload shape and pipe lookup" | agrees | No route is shown |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "keys declares one default selector" | agrees | `show gnmi` declares no `\| limit` keys, so it declares no default selector |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "When the one word typed after a command names a view that command registers" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A word left over after a command's declared grammar" | agrees | The refusal does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "a word typed after the command is the value of that default key, judged by that key's type" | agrees | The grammar does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "the value is a registered BGP address-family name only" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | So `listen-address` of `show gnmi` goes with no alias |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "whose name is the name of one of that command's child commands" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A configured object whose name is the word of a child command" | agrees | `show gnmi` has no child command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "is an IP form and only an IP form, as on other routers" | agrees | The grammar does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "is pre-processing: it narrows the command's own data" | agrees | No command gets a filter |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "form: the session state name when the session is not established" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The keys are `listeners`, `name`, `address`, `network-instance` and `state` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "On `show bgp peer`, the default key is `name`." | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "matching one remote IPv4 or IPv6 address" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "selects a configured name only. A remote address, list or address pattern belongs to `ip`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A named commit holds announcements through its own action" | agrees | No BGP command changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is a screen display only." | agrees | The printer does not change. The examples here use the short form as it is |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens a context" | agrees | The view does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | A deactivated `server` entry is not opened, so the lockout check does not count it |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "refuses a config name the folder's store holds as a stored config" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The password of a configured peer is always bound to the peer's own address" | agrees | BGP is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | BGP is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "leaves down only the peers that route reaches" | agrees | The same rule for a listener: one entry that cannot be served stays down alone, and a commit that holds it is refused (AC-11, AC-12, AC-13) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | An instance on a listener needs a Linux VRF device, so VPP refuses it (AC-9) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "by one verdict that is the same at each" | agrees | The commit, the reload and `ze config validate` use one check |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`)" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "use standard last-write-wins folding" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every automatic filter-chain member Ze inserts" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | At a start only the entry that cannot be served stays down, with an error line and a finding, and the others serve (AC-11, AC-12, AC-13). A service whose only entry is refused stays down, and gets no address in its place. A reload stays refused |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is superseded for the start: ze starts, that feature stays off" | agrees | On VPP the instance itself holds the start (K-14), so no listener is judged there |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The seven services are additional services |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Each plugin registers its own implied entry in" | agrees | Superseded on 2026-12-14. No such entry is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. No such mode is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Keep existing plugin failure handling." | agrees | No plugin failure is handled in another way |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "reaches the peers without the reactor lock" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is reported for the affected peers. Ze remains in service" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The lists do not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The profiles do not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A BGP prefix-list entry may name an address group" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | BGP is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze never starts with a policy route" | agrees | Policy routes are not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "rows above stand with the earlier-configuration start path: a service that fails a post-parse check" | agrees | An unknown instance name is refused text, so the earlier configuration runs (AC-4). A service that cannot listen in an instance, a loopback address and an address of another instance fail a check after the parse, so that entry alone is left out (AC-11, AC-12, AC-13) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/networkinstance` | "a command that parses a config starts each declared external program in query mode" | agrees | The leaf is in the core schema, so no query changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/networkinstance` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Routing plugins are not touched; management services remain single-process with per-entry listeners |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/plugins/networkinstance` | "key that declares a value check completes its value from that declaration" | agrees | The new leaf completes from its reference: `default` and the configured instances |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Every registered environment setting automatically exposes a matching GNU `--<kebab>` command-line option derived from its name" | agrees | AC-19 tests the option and the variable. The order in this row is superseded |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Configuration settings remain in their own configuration blocks" | agrees | `network-instance` stays in its entry, and the variable made from the path of the list sets it (Phase 7). A listen variable that cannot say which of two instances it sets gives the warning that this row asks for (AC-18) |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "precedence is strictly (1) command-line option, (2) environment variable, (3) configuration" | agrees | AC-17 and AC-19. `ze.web.listen` wins for the address and the port, which are all that its value holds |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "selects which configuration file Ze uses by default" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Ze writes logs to a bounded in-memory buffer accessible from the CLI" | agrees | The outputs of the log do not change |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "organized by output type (`stderr`, `stdout`, `kmsg`, `syslog`), with per-subsystem overrides" | agrees | The settings of the log do not change |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "supports multiple syslog hosts (each with its own address or hostname and `source-address`)" | agrees | Syslog is a client and belongs to child 4c |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore does not change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Hold affected BGP evaluations while the firewall switches the complete rules and sets." | agrees | Restore does not change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker does not change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/config` | "runs inside the daemon only, for now" | agrees | IPsec is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The follower reads the events of today, and the delivery does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "a plugin that only an optional dependency edge loads" | agrees | No dependency changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "mints one internal, non-wire boolean grant" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | The listener of `bus hub` stays in the main router, and its reload does not change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "An authorized operator can commit the first or a later version of a declared device" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/gnmi` | "checks only the kernel capabilities it actually requires" | agrees | No scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/gnmi` | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/gnmi` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Not touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | The update of Ze is not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "Every shipped optional feature is default-on and compile-out-able" | agrees | Each service keeps its gate, and registers from its own package that it can listen in an instance |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | The same in an instance |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | The order stays: a named certificate first, then the self-signed one. The self-signed one is chosen by instance |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze from starting." | agrees | The same in an instance |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The same in an instance |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops against directly connected networks" | agrees | No route is concerned |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | `cmd/ze/hub` | "MCP gives no access to a caller that did not log in." | agrees | The same in an instance |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/vrfnet` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | None is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/vrfnet` | "runs the first flip immediately, then coalesces bursts" | agrees | BGP is not touched. The follower has its own clock |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/vrfnet` | "is the candidate family toward the peer whose answer changed" | agrees | BGP is not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/vrfnet` | "A peer's link scope is published by the watch fan-out" | agrees | BGP is not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/vrfnet` | "A commit that removes an address BGP uses is refused" | agrees | BGP is not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/core/vrfnet` | "The loss of its local address does not stop an established session" | agrees | BGP is not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/config` | "The RIB code the reactor code are based on the same commit compile" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/ssh` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | The login does not change. The client gets its instance in child 4c |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `internal/component/config` | "An enabled image server names the interfaces it listens on" | agrees | It has no `server` entry of the shared grouping, and stays in the main router |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | The resolver does not change |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | The CLI does not change |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | The CLI does not change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device by default" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an explicit answer" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "no `request interface` mutation command" | agrees | No interface command is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged." | agrees | VPP is not touched. A listener refuses an instance there |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a failure, when the VPP process is alive, forwarding continued" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and the loss declaration use the same time" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence of data" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no withdrawal" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP, the one installed with Ze." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to VPP version 26" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP, test images included" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "nFPM stays the tool that assembles the package" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The first release ships the Linux kernel data plane and carries no VPP" | agrees | The VPP part of this child waits for `spec-vrf.md` and `spec-bgp-netns` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts VPP only in a way that it controls" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Who starts VPP and which VPP runs are two questions." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | VPP is not touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | BGP is not touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "is a same-session write that carries the stored sent receipt" | agrees | BGP is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "The proposed alarm defaults apply together." | agrees | The fleet pages do not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Show a new alarm only if fresh samples qualify." | agrees | The fleet pages do not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "When a critical alarm becomes visible again after its cause clears" | agrees | The fleet pages do not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Leave unstarted devices on their prior version" | agrees | The fleet pages do not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Add the device Alarms tab" | agrees | The fleet pages do not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Do not build the fleet interface in ze by default" | agrees | The gate does not change |

## Data Flow (MANDATORY)

### Entry Point
- Configuration: `network-instance` in a `server` entry, from a file, an editor, or a config session of an API.
- Environment and options: `ze.web.listen` and its siblings, `ze.web.enabled` and its siblings, `ze.ssh.ephemeral`, `--web` and `--mcp`.
- Kernel: a VRF device that is deleted or made.

### Transformation Path
1. The parser stores the leaf. The reference check refuses a name that no instance has.
2. `CollectListeners` makes one endpoint for each entry, with its instance. The conflict check, the address check, the service check and the VPP check judge it.
3. The hub resolves the entries and the variables to the endpoints that Ze opens.
4. At a start each server opens its endpoints. On a reload `listenerMigrator` compares old and new endpoints and calls `Reconfigure` of each server that changes.
5. `vrfnet.Listen` opens the socket, and the listener of `vrffollow` replaces it when the device changes.
6. The accepted connection carries the instance of its listener to the login and to the commit check.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Configuration to listener | The endpoint, instance and address (`vrfnet.Endpoint`, `config.ServerEndpoint.Endpoint`) | Yes (`TestListenerLeafInEveryService`, `vrf-mgmt-listener`) |
| Hub to server | `Reconfigurable` with `[]vrfnet.Endpoint` (`cmd/ze/hub/listener_migrate.go`) | Yes (`TestListenerMigrateNetworkInstanceChange`, `vrf-mgmt-listener-move`) |
| Hub to exporter | `metrics.StartExporter` receives `vrffollow.Follower` and `vrfnet.Endpoint` slice (`cmd/ze/hub/register_telemetry.go`) | Yes (`TestExporterReconfigure`, `vrf-mgmt-telemetry`) |
| Listener to kernel | `SO_BINDTODEVICE` through `vrfnet.Listen` (`internal/core/vrfnet/bind_linux.go`) | Yes (`vrf-mgmt-listener`, `vrf-mgmt-telemetry`, `vrf-mgmt-listener-device`) |
| Session to commit check | `CommitOrigin.NetworkInstance` tagged on accepted connection via `vrfnet.WrapConnInstance` / `AddrNetworkInstance` | Yes (`TestCommitKeepsSessionListener`, `commit-lockout-own-listener`, `vrf-mgmt-move-confirmed`) |

### Changed-Wire Census

**Search evidence:** search over `internal`, `cmd`, `pkg`, `test`, `scripts` and `website` for `listen-address`, `secret-set`, `uses zt:listener` and `network-instance`. Positive control: it finds `ServerStatus` in `internal/component/gnmi/server.go` and its reader in `internal/test/fixture/gnmi_auth_fixtures.go`. The configuration text and the JSON answer of `show gnmi` are the two wires that change. No packet of a protocol changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Listener entry in the configuration | writer | The operator, and the serializers of `internal/component/config` | They print what the schema has | A new leaf, optional. An old file has the same meaning |
| Listener entry in the configuration | reader | `internal/component/config/listener.go`, `CollectListeners`; `internal/component/config/loader_extract.go`, `ExtractServerEntries` | Both read `ip` and `port` | Both read the instance |
| Listener entry in the configuration | reader | `internal/component/telemetry/exporter/server.go`, `extractTelemetryConfig` | Reads the entries from a map | Reads the instance |
| JSON of `show gnmi` | writer | `internal/component/gnmi/server.go`, `Status` | `listen-address` has one address | Becomes `listeners`, a list of rows with `name`, `address`, `network-instance` and `state`. No release has the old form |
| JSON of `show gnmi` | reader | `internal/test/fixture/gnmi_auth_fixtures.go`, `gaFieldListenAddress` | Reads `listen-address` | Changes with it |
| JSON of `show gnmi` | reader | A program of an operator, over REST, gRPC or MCP | Outside the repository | The guide names the new fields |

### Integration Points
- `config.CollectListeners` and `FindListenerConflict` - get the instance
- `listenerMigrator` and `Reconfigurable` - compare endpoints
- `sourceaccess.RegisterCommitCheck` - the check of the listener
- `networkinstance.Registry.Ref` - from the name to the device
- `metrics.StartExporter` - gets the function that opens a listener

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config parsing (`ze-types.yang`) -> `CollectListenersWithDefaults` / `ResolveManagementServiceListeners` -> `listenerMigrator` -> per-service `openListener` -> `vrffollow.Listen` -> `vrfnet.Listen` |
| No unintended coupling (components stay isolated) | Yes | Compile-out tags preserved (`ze_ssh`, `ze_web`, `ze_lg`, `ze_grpc`, `ze_gnmi`, `ze_mcp`, `ze_telemetry`); hub uses seams (`Reconfigurable`, `instanceTLSUpdatable`) without importing gated packages directly |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extended `grouping listener`, `vrffollow.Follower`, `vrfnet.Listen`, `listenerMigrator`, `sourceaccess.CheckCommitLockout`, `selfcert.WebCertHosts`, and unified management listener resolution in `config.ResolveManagementServiceListeners` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane config and socket lifecycle only; no BGP/wire hot path touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Each VRF-capable service calls `config.RegisterListenerInstances` and (for loopback clamps) `config.RegisterListenerLoopbackClamp` from its own package; lockout check registers via `sourceaccess.RegisterCommitCheck`; doctor codes register via `diagnostic.Register` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | `DiscoverListenerServices` walks schema `ze:listener` lists; `refuseListenerAddresses` and `refuseUnknownListenerInstance` derive listeners from schema; `network-instance` completion derives from `ze:reference "network-instance"` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | One TCP address and port can be open in a VRF and in the main router at once | `docs/architecture/iface/management.md`, "Facts"; `TestListenAndDialInInstance` | "Same port in two instances" would need another design | `test/plugin/vrf-mgmt-listener.ci` (PASS 19.6s Linux 7.4.0-ze) & `test/plugin/vrf-mgmt-telemetry.ci` (PASS 17.5s Linux 7.4.0-ze) | confirmed |
| A-2 | The two typedefs can move to `ze-types` with no other change of the schema | Two modules use them today, found by search | The grouping would need a plain string with a reference of its own | `TestListenerLeafInEveryService` (`internal/component/config/infra/listener_instance_test.go`) | confirmed |
| A-3 | The HTTP and SSH servers accept a listener whose `Accept` blocks for a long time and whose address does not change | They block in `Accept` today when nobody connects | Each server would need to start and stop its accept loop | `TestListenerSurvivesDevice` (`internal/core/vrffollow/listener_test.go`) & `test/plugin/vrf-mgmt-listener-device.ci` (PASS 8.7s Linux 7.4.0-ze) | confirmed |
| A-4 | Ze gives a VRF device no loopback address, so nobody can reach 127.0.0.1 in an instance | `internal/plugins/iface/netlink/instance_linux.go` makes the device with a table and no address | The refusal of loopback and of REST would be too strict, and gNMI on loopback in an instance would not need TLS | Confirmed on Linux 7.4.0-ze in Phase 1 (VRF device has no loopback IP; 127.0.0.1 inside VRF unreachable) and enforced by `TestLoopbackRefusedInInstance` + `test/parse/vrf-listener-refusals.ci` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A move from the main router to `mgmt` with the same address and port does nothing | The reload reports no change | The endpoint is the key in each map and comparison (AC-6) |
| R-2 | A listener in `mgmt` also answers in the main router | A connection from the main router succeeds | The socket is bound to the device, and the test tries from both sides (AC-1) |
| R-3 | Two copies of "which listeners does Ze open" differ, and the lockout check judges another set than the one Ze opens | A commit passes and the session is lost | One function for the start, the reload and the check from Phase 3, and for the doctor from Phase 6 (AC-17, AC-24) |
| R-4 | Ze gives up its privileges after the start (`ze.user`), and cannot open port 22 again on a new device | The finding stays after the device is back, with the error of the system | The same limit as a reload today. The finding names the error. The guide says it |
| R-5 | The new lockout check refuses a commit that an automation tool makes today | A refusal over REST, gRPC, gNMI or MCP | The ruling of 2026-12-12 asks for it. The message names the way |
| R-6 | A service that an operator removed long ago is still open today, and closes at the first commit after the update | Somebody loses a service that the configuration does not have | The commit prints each listener that it closes (AC-24) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An operator can lose access to the router, or a service answers where it must not. Routing is not touched |
| How is it reverted? | Each phase is one commit that can be reverted. A configuration that has the leaf must lose it first |
| Who else touches this path? | `spec-env-cli-layering-and-system-log.md` (listen variables), child 4c (clients of the same services), child 4e-1 (the hub), `spec-vrf.md` and `spec-bgp-netns` (VPP) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `environment ssh server mgmt network-instance mgmt` in the file of a start | → | `ssh` `bindListeners`, `vrfnet.Listen` | `test/plugin/vrf-mgmt-listener.ci` |
| A commit that changes only `network-instance` | → | `listenerMigrator`, `Reconfigure` | `test/plugin/vrf-mgmt-listener-move.ci` |
| A plain commit that removes the listener of its session | → | `CheckCommitLockout`, the new check | `test/plugin/commit-lockout-own-listener.ci` |
| A commit with `environment web enabled false` | → | the listener function, `listenerMigrator` | `test/plugin/listener-closed-by-commit.ci` |

## Acceptance Criteria

AC-1 to AC-10 keep their numbers. "Parent" is `spec-vrf-4-protocols-and-services.md`. Where a client gets "connection refused", the test uses an address that an interface of the tried instance holds, with nothing listening there and no firewall, so that the kernel answers.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | SSH, web, gRPC, gNMI, MCP, looking glass and Prometheus, each with an entry in `mgmt` | Each answers a client in `mgmt`. A client in the main router gets "connection refused" at the same address and port | None. K-12 allows no fallback |
| AC-2 | One service with two entries, the same address and port, in `default` and in `mgmt` | Both answer, each in its own instance | A conflict inside one instance is still refused, because only one of the two can open |
| AC-3 | An entry with `network-instance default` | It opens as an entry without the leaf does, also when a device named `default` exists on the host | None |
| AC-4 | An entry names `mgnt`, and only `mgmt` is configured | The commit, the reload and `ze config validate` refuse it. The message names the entry, `mgnt` and the configured instances. A start refuses the text and runs the last configuration that ran, with the finding `doctor-config-rescue` | None. The answer comes from the configuration, never from a socket |
| AC-5a | Something outside Ze deletes the device of `mgmt` while Ze runs, and makes it again later (parent AC-10) | The listener waits, and the others serve. `ze show doctor` names the entry, the device and the fix. After the device is back a client in `mgmt` connects, with no commit, and the finding is gone | The TCP sessions through the old device end, because Linux removed it |
| AC-5b | A commit moves SSH into `mgmt` and changes nothing else, while the device is absent (parent AC-29) | The commit is refused, and names the entry and the device. SSH still answers in the main router. The same commit succeeds when the device is back | A listener that already waits stays, because this commit does not open it |
| AC-5c | The same commit also changes something under `network` (parent AC-31) | Ze makes the device again, and then SSH answers in `mgmt`. When a device of another type has the name, the commit is refused and SSH stays where it was | None |
| AC-6 | A reload changes only the instance of `0.0.0.0:2222`, from `default` to `mgmt` and back | After each commit SSH answers in the new instance and gives "connection refused" in the old one | The SSH sessions that are open stay, as after each move today |
| AC-7 | `show gnmi`, the start output, the log and `ze show doctor`, with a listener in `mgmt` | Each names the instance of the listener beside its address | For the main router the address stands alone, so today's text stays |
| AC-8 | `interface backend vpp`, the Linux control plane of VPP enabled, an entry in `mgmt` | Refused as in AC-9 | None in this spec. `spec-vrf.md` and `spec-bgp-netns` make it work, and change this row |
| AC-9 | `interface backend vpp`, an entry in `mgmt` | The commit, the reload and `ze config validate` refuse it. The message names the entry, the instance and the line that deletes the leaf. A start refuses the instance itself (K-14), so no listener opens in the main router in its place | None |
| AC-10 | `interface backend vpp`, an entry with `default` or no leaf | The listener opens as today | None |
| AC-11 | An entry of `bus hub`, `as112`, `geodns`, `dns-resolver`, `l2tp`, the BMP receiver or REST names `mgmt` | The commit, the reload and `ze config validate` refuse it. The message names the entry, says why this service cannot answer in an instance, and gives the line that deletes the leaf. At a start that entry stays down, the others serve, and the log and `ze doctor` name it with the same fix | `network-instance default` is accepted, because it changes nothing |
| AC-12 | An entry in `mgmt` has an address that only `eth1` of the main router holds, or an entry of the main router has an address of `mgmt` | The commit, the reload and `ze config validate` refuse it. The message names the address, `eth1`, its instance, and the line that corrects it | An address that both instances hold is accepted in both. An address of no configured interface is accepted, because DHCP or a router advertisement can bring it. At a start that entry stays down, the others serve, and the log and `ze doctor` name it. If it was the only entry, the service stays down, and does not listen at the address of an empty list |
| AC-13 | Ze would open a listener in `mgmt` on a loopback address. The entry has `127.0.0.1` or `::1`; or MCP has an entry in `mgmt` without `bind-remote true`; or the web server has `insecure true` and an entry in `mgmt`. The address that counts is the one that Ze would open, not the one that is written. AC-17 has the case of a variable or an option | The commit, the reload and `ze config validate` refuse it. The message says that Ze gives an instance no loopback address (A-4), and names the fix: `0.0.0.0` or `::` for the entry, `bind-remote true` for MCP, `insecure` for the web server. At a start that entry stays down, the others serve, and the log and `ze doctor` name it. If it was the only entry, the service stays down | None |
| AC-14 | An SSH session through `eth0` commits a move of `eth0` into `mgmt`, first with no SSH entry in `mgmt`, then with one in the same commit (parent AC-15) | Both need `commit confirmed`. After the second, a new SSH session through `eth0` works before the deadline, and `commit accept` in it keeps the change | A plain commit from the console, which the move does not end |
| AC-15 | An SSH session commits, with a plain commit: the deletion of its own `server` entry; a move of it into `mgmt` or to another address; or `enabled false`. After each, no SSH listener would accept the address of the session. The same for a session on the web interface, and for a tool on REST, gRPC, gNMI or MCP | Refused. The message names the listener, where the service would answer after the commit, and `commit confirmed`. For a tool it names SSH or the web interface, or, when the router has neither, another listener first or the console. The service answers as before | A change of the port alone, because the operator can connect to the new port. A session on another entry that stays. A listener of an empty list, a variable or an option that accepts the address, also for a session through `ze.ssh.ephemeral`. The console |
| AC-16 | `commit confirmed` of AC-15, and nobody accepts, also when the device of an instance was lost in the meantime | At the deadline the old listeners answer again. One in an instance without its device waits, and has the finding of AC-5a | None |
| AC-17 | `ze.web.listen` is set, and the configuration has web entries in `mgmt` only (parent AC-16) | The web server answers in `mgmt` at the address of the variable, after the start and after each reload. One line of the log names what was replaced and the instance. When the variable or the option gives a loopback address, for example `ze.web.listen=127.0.0.1:3443`, or `ze.mcp.enabled` with its 127.0.0.1:8080, that listener stays down at a start, and is not opened in the main router. The log and `ze doctor` name the variable and the fix: another value, or no variable. A commit and a reload are refused with the same message | `ze config validate` accepts it, because it does not know the variables of the daemon |
| AC-18 | `ze.web.listen` is set, and the configuration has web entries in `default` and `mgmt` (parent AC-16) | The servers run as configured. One warning, also in `ze show doctor`, names the variable and the entries | None |
| AC-19 | `ze.environment.web.server="mgmt ip 0.0.0.0 port 3443 network-instance default"`, and the option of `ze.web.listen` (parent AC-16) | The first moves the web server out of `mgmt`. The option wins over the variable | Phase 7 only, because the other spec builds the mechanism |
| AC-20 | SSH has entries in `mgmt` only | The commit is accepted, with one warning, also in `ze show doctor`: shell commands of `ze` on this router cannot reach the daemon. The fix is the entry on 127.0.0.1 | The configuration is allowed, because an operator can want it (C-2) |
| AC-21 | A web entry on `0.0.0.0` in `mgmt` and one in the main router, with no named certificate (parent AC-33) | The certificate of the first names the addresses of `mgmt` and none of the main router. The one of the second is as today | A named certificate is served in both, as it is |
| AC-22 | gNMI has two entries, and a commit changes, adds or deletes one. The same for Prometheus | Each entry answers. After the commit exactly the new set answers | None |
| AC-23 | `deny-from [ 192.0.2.0/24 ]` on SSH, with entries in `default` and `mgmt` | A client from 192.0.2.7 is refused in both instances, and one from 198.51.100.7 gets a login in both | None |
| AC-24 | SSH, web, gRPC, MCP, REST, the looking glass, gNMI or Prometheus runs, and a confirmed commit, or a commit of another session, deletes a `server` entry, sets `enabled false`, or deletes the block | After the commit the service listens exactly where a start with that configuration would. A removed address gives "connection refused", and the commit prints it. `enabled true` in a later commit, and the end of a confirm window, open the service again | The open sessions stay, as after a move. A listener that a variable or an option starts stays. A service that was off at the start needs a restart, as today. A change of the login or of TLS that is refused today stays refused |
| AC-25 | A service is enabled with no `server` entry, and an entry of another service has the address and port that the first one opens. For example SSH with an empty list, and a web entry on 127.0.0.1 port 2222 | The commit, the reload and `ze config validate` refuse it with `config-listener-conflict`, and the message says that the first address comes from an empty list | A start is not refused for it. The service that cannot open its address stays down, and `reportServiceNotStarted` reports it: one error line in the log and one finding of `ze doctor`, with the code `doctor-service-not-started`. Both name the two listeners, say which address comes from an empty list, and give the fix: a `server` entry with another address or port. Each later commit or reload is refused until the conflict is corrected |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Starts Ze with SSH in `mgmt` and on loopback | File, interfaces, SSH at the management boundary, `vrfnet.Listen` | `test/plugin/vrf-mgmt-listener.ci` |
| 2 | Moves the card and SSH into `mgmt` over SSH | `commit confirmed`, new session, `commit accept` | `test/plugin/vrf-mgmt-move-confirmed.ci` |
| 3 | Looks why SSH in `mgmt` does not answer | Device lost, follower, finding, `ze show doctor` | `test/plugin/vrf-mgmt-listener-device.ci` |
| 4 | Watches the router from the management network with Prometheus and gNMI | Entries in `mgmt`, exporter and gNMI server | `test/plugin/vrf-mgmt-telemetry.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Red when | Status |
|------|-----------|----------|--------|
| `TestListenerLeafInEveryService` | A-2: each service that the schema has offers the leaf, with `default` | The leaf is taken out of the grouping | |
| `TestListenerConflictPerNetworkInstance` | AC-2 | The conflict check ignores the instance | |
| `TestDefaultInstanceIsNoVRF` | AC-3 | `default` is passed on as the name of a device | |
| `TestMissingInstanceNamedNotConflict` | AC-4 | The reference is taken off the typedef | |
| `TestUnsupportedServiceRefusesInstance` | AC-11, for each service that the schema has and that did not register | A service that did not register is accepted | |
| `TestStartKeepsRefusedListenerDown` | AC-11, AC-12, AC-13 at a start: the entry stays down, the others serve, the finding names it; an only entry leaves the service down | The entry is opened in the main router, the whole service stays down beside a good entry, the text is refused, or an only entry gives the address of an empty list | |
| `TestListenAddressJudgedInItsInstance` | AC-12, both directions, and an address that both hold | The address is judged in the main router only | |
| `TestLoopbackRefusedInInstance` | AC-13: a written loopback address; from Phase 4 on MCP on `0.0.0.0` with and without `bind-remote true`, and a web server with `insecure true` | The loopback check is taken out, or judges the written address | |
| `TestListenerVPPRefusesInstance` | AC-8, AC-9, AC-10 | The VPP check is taken out, or also refuses `default` | |
| `TestListenerSurvivesDevice` | AC-5a, A-3: `Accept` waits, and returns a connection on the new device | The socket is not replaced on a new index | |
| `TestListenerOpenNowRefusesAbsentDevice` | AC-5b | The commit way waits as the start way does | |
| `TestListenerMigrateNetworkInstanceChange` | AC-6, and the way back after a failure | The comparison uses the address only | |
| `TestReloadKeepsWaitingListener` | A reload with no change of the entry leaves a waiting listener | The reload opens every entry again | |
| `TestRevertWaitsForDevice` | AC-16 | The way back uses "now or not at all" | |
| `TestCommitKeepsSessionListener` | AC-15: deletion, move, `enabled false`, port change, a second entry, two instances with one address, an empty list, a variable, an option, `ze.ssh.ephemeral` before and after SSH is enabled, an address that was not accepted before the commit either, and the text for a tool with and without SSH and web | The check compares addresses without the instance, counts a disabled service, or reads the entries only | |
| `TestListenersOfConfiguration` | The table of empty lists, for each service, and `enabled false`, no block, each variable and each option | An empty list means no listener, or a disabled service listens | |
| `TestCommitClosesRemovedListener` | AC-24, for each service: entry, `enabled false`, block, open again, the way back after a failure | A service that the configuration does not have makes no change | |
| `TestValidateSeesListenerOfEmptyList` | AC-25, for each service that listens with an empty list, `as112` and `geodns` too, and that a start is not refused | The conflict check reads the written entries only | |
| `TestStartReportsDefaultListenerConflict` | AC-25 at a start, for SSH and for the web server: the log line and the finding have the code, both listeners and the fix, and the other service serves | The service stays down with a warning and no finding | |
| `TestSourceListsReadTheLoweredEnvironment`, in `internal/component/config/commit_lockout_test.go` | The answers of the source lists do not change with the new form of `environment` | The lists are read from a form that they do not know | |
| `TestListenVariableKeepsInstance` | AC-17, AC-18, for each variable, at a start and a reload; a loopback value, and `ze.mcp.enabled`, with entries in an instance | The reload reads the configuration only, or a loopback value is opened | |
| `TestWebCertificateNamesInstanceAddresses` | AC-21 | The names come from the main router | |
| `TestGNMIOpensEveryEntry` | AC-22 | The first entry alone is opened | |
| `TestExporterReconfigure` | AC-22 | The reload leaves the exporter alone | |

Five tests of today expect what AC-24 changes. `ze-test-judge` decides on each change before it lands:

| Test | What it expects today | Phase |
|------|-----------------------|-------|
| `TestReloadSSHListenerIgnoresDisabledAndAbsentBlocks`, in `cmd/ze/hub/listener_migrate_ssh_test.go` | Its five "running" cases say that the listener stays | 3 |
| `TestMCPAuthReloadRejectsFixedSettingsChanges`, in `cmd/ze/hub/mgmt_auth_reload_test.go` | Its case "enabled" says that the reload is refused | 3 |
| `TestMCPAuthReloadEnvStartedIgnoresEnabledLeaf`, in the same file | Its last part says that a change of `enabled` is refused for an MCP that the configuration started | 3 |
| `TestMCPAuthReloadPreservesFixedSettings`, in the same file | Its last step says that the listener stays when the block is removed | 3 |
| `TestLGAndGNMIAuthReloadRefusal`, in `cmd/ze/hub/main_reload_test.go` | Its case "config-driven enabled changed" says that the reload is refused | 5 |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `port` in an instance | 0-65535 | 65535 | N/A | 65536 |

Port 0 in an instance: the system chooses the port at the first open, and a listener that opens again uses the same one. `TestListenerSurvivesDevice` has this case.

### Functional Tests
| Test | Location | End-User Scenario | Red when | Status |
|------|----------|-------------------|----------|--------|
| `vrf-mgmt-listener` | `test/plugin/vrf-mgmt-listener.ci` (needs Linux) | AC-1, AC-2, AC-7, AC-23 for SSH, web, gRPC, MCP and the looking glass | The device is not passed to `vrfnet.Listen` | |
| `vrf-mgmt-telemetry` | `test/plugin/vrf-mgmt-telemetry.ci` (needs Linux) | AC-1, AC-22 for gNMI and Prometheus | As above, or no reload | |
| `vrf-mgmt-listener-move` | `test/plugin/vrf-mgmt-listener-move.ci` (needs Linux) | AC-5b, AC-5c, AC-6 | The key has no instance | |
| `vrf-mgmt-listener-device` | `test/plugin/vrf-mgmt-listener-device.ci` (needs Linux) | AC-5a | The listener is not registered with the follower | |
| `vrf-mgmt-move-confirmed` | `test/plugin/vrf-mgmt-move-confirmed.ci` (needs Linux) | AC-14, AC-16 | The interface check accepts a plain commit | |
| `commit-lockout-own-listener` | `test/plugin/commit-lockout-own-listener.ci` | AC-15 in the main router, over SSH and over the web interface | The check is not registered | |
| `listener-closed-by-commit` | `test/plugin/listener-closed-by-commit.ci` | AC-24 in the main router for SSH, web and MCP. Phase 5 adds gNMI and Prometheus | The migration skips a service that is switched off | |
| `vrf-listener-refusals` | `test/parse/vrf-listener-refusals.ci` | Phase 1: AC-4, AC-11 and the conflict of AC-2. Phase 2 adds AC-9, AC-10, AC-12, AC-13 and the warning of AC-20, because they need a service that can listen in an instance. Phase 3 adds AC-25. Phase 4 adds AC-13 for MCP without `bind-remote true` and for a web server with `insecure true` | Each check is taken out in turn | |
| `vrf-listen-variable` | `test/plugin/vrf-listen-variable.ci` (needs Linux) | AC-17, AC-18; AC-19 in Phase 7 | The variable opens the listener in the main router | |

### Interop Tests (Scope: protocol)

None. No packet of a protocol changes.

## Subsystems changed

- `internal/component/config/yang/coreyang` - the leaf and the two typedefs
- `internal/plugins/networkinstance` - uses the typedefs from there; judges a listen address in its instance
- `internal/component/config` - the instance in the endpoint, the conflict check, the registration of a service, the refusals, the variables
- `internal/core/vrfnet` - the value with instance and address
- `internal/core/vrffollow` - the listener that follows its device
- `internal/core/sourceaccess` - the instance of the session in the commit origin
- `internal/core/selfcert` - the names of an instance
- `internal/component/iface` - the text of the lockout check
- `internal/component/ssh` - listeners by instance and address
- `internal/component/web` - the same, and one certificate for each instance
- `internal/component/api/grpc` - the same as SSH
- `internal/component/api/rest` - a reload can close its last listener and open it again
- `internal/component/gnmi` - several listeners, a reload, `show gnmi`
- `internal/component/lg` - the same as the web interface
- `internal/component/telemetry/exporter` - listeners by instance and address, a reload
- `internal/component/doctor` - the probe in the instance, the findings
- `cmd/ze/hub` - the follower, the migration, MCP, the resolution of the variables, the lockout check

The tests are named in the TDD Test Plan.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/config/yang/coreyang/ze-types.yang` |
| YANG validation constraints | Yes | The typedef has the pattern and the length of an instance name |
| YANG custom validators | No | `ze:reference` judges the name. The other refusals need several leaves, and are in the listener checks |
| CLI commands/flags | No | No command is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | Yes | The reference source offers `default` and each configured instance |
| Functional test for new RPC/API | Yes | The table above |
| Pipe completeness | Yes | `show gnmi` answers rows, so the generic pipes work on them |
| Env var registration | No | The variables exist. Those of a list entry come from the other spec |
| Doctor check for runtime dependencies | Yes | The probe of a listener opens in the instance |
| Doctor code per problem class | Yes | `doctor-listener-instance-device`, `doctor-ssh-no-default-listener`, `doctor-listen-variable-ignored`; each registered by the package that raises it. An entry that stays down at a start uses the code that exists for a service that did not start |
| Prometheus counters/metrics | No | The finding is on the report bus, and `ze_reports` counts findings already. No new state needs a series |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, the answer of `show gnmi` |
| 4 | API/RPC added/changed? | No | No RPC changes its arguments |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/network-instances.md`, `docs/guide/gnmi.md`, `docs/guide/monitoring.md`, `docs/guide/source-access-lists.md`, `docs/guide/config-reload.md`, `docs/guide/authentication.md`, `docs/guide/mcp/overview.md` |
| 7 | Wire format changed? | No | No packet changes |
| 8 | Plugin SDK/protocol changed? | No | No SDK call changes |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC is concerned |
| 10 | Test infrastructure changed? | No | The tests use the runners of today |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `### Public Pages` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/web-interface.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/bfd.md` (the second user of the follower), `docs/architecture/iface/management.md`, `docs/architecture/hub-architecture.md`, `docs/architecture/pki/tls-listeners.md`, `docs/architecture/cli/command-namespacing.md` |
| 13 | Route metadata keys added/changed? | No | No route is concerned |
| 14 | Prometheus counters added/changed? | No | No series is added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None is registered |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec` lists them for each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The examples of `docs/guide/network-instances.md` are run in the phase that changes them |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md` | Says that the services of the router work in the default instance only | 2, 4, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md` | Says that SSH and the web interface run in the main router only, and how to move the management card without them | 2, 3, 4, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/configuration.md` | The `server` entries have no instance; `ze.web.listen` keeps it. "Port Conflict Detection" does not have the address of an empty list. It also gets that such a router starts, but refuses each later commit or reload until the conflict is corrected (AC-25) | 1, 3, 6 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/gnmi.md`, `docs/guide/monitoring.md` | One gNMI listener, and a restart for a change of the listener or of `enabled` | 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-reload.md` | "Moving a Management Listener" does not say what happens to a removed listener. The table "What Requires Restart" has `enabled` of gNMI | 3, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/authentication.md`, `docs/guide/mcp/overview.md` | They say that a change of `enabled` for MCP is refused until a restart | 3 |
| Feature declaration (`features/`) | `features/graceful-listener-migration.md` | Has nothing on a removed listener, which now closes, and does not name gNMI and Prometheus | 3, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/source-access-lists.md` | The lists hold for each instance; the new refusal | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/features/interfaces.md` | "Protocols, static routes and services run in the default instance only." | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/migrating-from-vyos.md` | The rows on `service ssh` have none for `service ssh vrf`. It gets one | 2 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `grep -rniE "network.instance\|VRF" website/use-cases website/faq website/labs website/guides` finds the link to the guide in `website/guides/index.md` alone, which stays true | | |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/data/comparisons/nos.json`, feature "VRF / routing instances", and `website/compare/nos.md` | The data says that the services of the router run in the default instance only. The page names routes only | 2, 5 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/configuration-interfaces.md`, `../wiki/configuration-reference.md`, `../wiki/comparison.md`, `../wiki/show-commands.md`, `../wiki/health-checks.md` | They follow the pages above. The search finds more pages that name an instance, and the sync judges each | wiki sync |

## Design presentation

### What changes

You write `network-instance mgmt` in the `server` entry of SSH, the web interface, gRPC, gNMI, MCP, the looking glass or Prometheus. That server then answers in the VRF `mgmt`, and nowhere else. A service can have one entry in the main router and one in a VRF, also with the same port. When the VRF device disappears, the server waits, `ze show doctor` says so, and the server answers again when the device is back. Ze refuses a plain commit that would take away the server your own session came through. After a commit, a service listens only where the configuration says: a listener that you delete closes at once.

### Before and after

**1. SSH in a management VRF.**

Before, no configuration does this. With `eth0` in the VRF `mgmt`, nobody reaches SSH through `eth0`.

After:

```
environment {
    ssh {
        enabled true;
        server local { ip 127.0.0.1; port 2222; }
        server mgmt { ip 0.0.0.0; port 22; network-instance mgmt; }
    }
}
```

**2. You delete the listener you are connected through.** An SSH session to 192.0.2.1 enters `delete environment ssh server main` and `commit`.

Before: the commit succeeds, and SSH still answers at 192.0.2.1. After the next restart it answers at 127.0.0.1:2222 only, and you cannot log in. `commit confirmed` proves nothing, because the old listener is still there.

After:

```
this commit closes the SSH listener 192.0.2.1:22 that your session uses
after it, SSH answers at 127.0.0.1:2222 only, so you could not connect again
fix: run commit confirmed <seconds> to apply with automatic rollback
```

**3. The VRF device is lost.** Somebody enters `ip link delete mgmt`.

After, `ze show doctor`:

```
warning  doctor-listener-instance-device
  environment ssh server mgmt: does not answer, because VRF device mgmt does not exist
```

**4. A service that cannot.**

```
service dns-resolver listener main: this service cannot listen in network instance mgmt
it answers on UDP and TCP and sends its queries in the main router
fix: delete service dns-resolver listener main network-instance
```

**5. gNMI with two listeners.** Before, Ze opens the first one and warns about the second, and a commit that changes the address does nothing until a restart. After, both answer, and the commit moves them. `show gnmi` lists them:

```
name   address          network-instance  state
main   192.0.2.1:9339   default           listening
mgmt   0.0.0.0:9339     mgmt              listening
```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One leaf on the service (`environment ssh network-instance mgmt`) | One service could not answer in two instances. You chose the entry on 2026-12-21 |
| A second leaf in each service instead of the shared grouping | Fifteen copies of one leaf. The ruling of 2026-12-21 on shared YANG forbids it |
| One socket for all instances (`tcp_l3mdev_accept`) | Every service of the main router would then answer in each customer VRF |
| Each server watches the device itself | Seven copies of the same waiting |
| A commit is accepted while the device is absent, and the listener waits | The commit would say "done" while nobody can log in. K-10 decides against it |
| Find the instance of a session by its local address | Two VRFs can hold the same address |
| Try the port in the VRF to see whether the VRF exists | VyOS did, and took a missing VRF for a free port (T9559) |
| The shell client connects inside the VRF by itself | It would have to know the instance and an address in it before it can ask the daemon. The entry on 127.0.0.1 does the same with one line |

### Documents departed from

| Document | What it says | What this design does | Phase that corrects the page |
|----------|--------------|-----------------------|------------------------------|
| `docs/architecture/web-interface.md` | "TLS": the self-signed certificate leaves out an address of a named instance | The certificate of a listener in an instance has the addresses of that instance, and no other | 4 |
| `docs/architecture/pki/tls-listeners.md` | "Decision: rotation does not rebind the hub listeners": a listener handle carries one self-signed store and one name list | It carries one for each instance that the service listens in | 4 |
| `docs/architecture/pki/tls-listeners.md` | "Decision: rotation does not rebind the hub listeners": a reloaded config that starts no looking glass keeps the running listeners with their protocol | A reload that disables the looking glass or removes its block closes its running listeners, and a later commit or rollback opens them again (AC-24) | 3 |
| `docs/architecture/config/yang-config-design.md` | "Service source access lists": the management services answer in the default instance only | They can answer in an instance. The move of the session's own interface still needs `commit confirmed`, and so does the loss of its listener | 3 |
| `docs/architecture/cli/command-namespacing.md` | "Why the shipped CLI isn't `router`-rooted, and what VRF changes": the services of Ze run in the default instance only | Seven of them can run in an instance. The commands keep their root | 2 |
| `docs/architecture/hub-architecture.md` | "What the daemon does at start": a reload that changes `environment gnmi enabled` on a running server is refused | The commit closes the gNMI listeners, or opens them again. `auth-mode`, `secret` and the TLS files stay refused | 5 |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The leaf is in the shared grouping, so the plugin hub, `as112`, `geodns`, the DNS resolver, L2TP and the BMP receiver show it too. The parent says that "the other users" of the grouping are also in this child | (a) They refuse it by name for now, and each one gets it when somebody needs it (recommended). An operator reads why. (b) This child also moves the DNS services and the BMP receiver. A DNS service for a customer VRF then works, but the UDP sockets need another design, and the child gets about half as long again | |
| C-2 | SSH only in a VRF: `ze show version` in a shell of the router does not reach the daemon | (a) Accept, with a warning that names the entry on 127.0.0.1 (recommended). (b) Refuse the commit. An operator who wants no SSH in the main router then cannot have that. (c) Ze always opens SSH on 127.0.0.1 port 2222. Nothing to configure, but a socket that the configuration does not show | |
| C-3 | Source lists such as `allow-from` | (a) They stay on the service and hold in each instance (recommended). (b) Each `server` entry can have its own. An operator could allow everybody in `mgmt` and only one host in the main router. Today one list that names the hosts of both does it | |
| C-4 | A listener that a commit removes, with or without a VRF | (a) It closes at the commit, so the router answers where the configuration says, and `commit confirmed` tests the real result (recommended). A commit that deletes a service then really stops it. (b) It stays open until the restart, as today. Nobody is surprised at the commit, but the restart can take the access away, and a deleted service still answers. `commit confirmed` then proves nothing for a removed listener, because the old one still answers | |

## Implementation Steps

Each phase is one commit, and Ze works after each of them. A test that is red before its phase lands with the phase that makes it green.

1. **Phase: Wiring (MANDATORY FIRST)** -- the leaf and every refusal
   - The draft of `vrf-mgmt-listener` fails, because the parser does not know the leaf. It lands with Phase 2
   - The typedefs move, the leaf is in the grouping, an endpoint has its instance, and the conflict check uses it. No service has registered yet, so each one refuses a named instance. A start leaves out one refused entry. AC-3, AC-4, AC-11, and AC-2, AC-8 to AC-10, AC-12 and AC-13 as units, with a service that the test registers
   - A-4 is tried on a real kernel before the refusal of loopback lands
   - Tests: `TestListenerLeafInEveryService`, `TestListenerConflictPerNetworkInstance`, `TestDefaultInstanceIsNoVRF`, `TestMissingInstanceNamedNotConflict`, `TestUnsupportedServiceRefusesInstance`, `TestStartKeepsRefusedListenerDown`, `TestListenAddressJudgedInItsInstance`, `TestLoopbackRefusedInInstance`, `TestListenerVPPRefusesInstance`, `vrf-listener-refusals`
2. **Phase: SSH in an instance** -- the listener that follows its device, the two ways to open, the migration with instance and address, the doctor. AC-1, AC-2, AC-5a to AC-7, AC-9, AC-10, AC-12, AC-13 and AC-20 for SSH, AC-23
   - Tests: `TestListenerSurvivesDevice`, `TestListenerOpenNowRefusesAbsentDevice`, `TestListenerMigrateNetworkInstanceChange`, `TestReloadKeepsWaitingListener`, `TestRevertWaitsForDevice`, `vrf-mgmt-listener`, `vrf-mgmt-listener-move`, `vrf-mgmt-listener-device`, and `vrf-listener-refusals` with SSH
3. **Phase: the operator's own access** -- one function answers the listeners that Ze opens, for the start, the reload and the check, with the rule for a listen variable and its warning in the log. A removed listener closes, for the six services of `listenerMigrator`, and `enabled` of MCP is applied. The commit and `ze config validate` see the listener of an empty list. The instance of the session, the check of its listener, the new text of the interface check. AC-14, AC-15, AC-16, AC-24 for the six services, AC-25, and AC-17 and AC-18 as units
   - A gNMI session is judged from Phase 5 on, because until then no commit moves or closes its listener
   - Tests: `TestListenersOfConfiguration`, `TestCommitClosesRemovedListener`, `TestValidateSeesListenerOfEmptyList`, `TestStartReportsDefaultListenerConflict`, `TestListenVariableKeepsInstance` (with a service that the test registers, because SSH has no such variable), `TestCommitKeepsSessionListener`, `TestSourceListsReadTheLoweredEnvironment`, `listener-closed-by-commit`, `commit-lockout-own-listener`, `vrf-mgmt-move-confirmed`, and `vrf-listener-refusals` with AC-25
4. **Phase: web, gRPC, MCP and the looking glass** -- they register and use the listener; the certificate of an instance. AC-1, AC-2, AC-6, AC-7, AC-21, and AC-13 for MCP without `bind-remote true` and for a web server with `insecure true`
   - Tests: `TestWebCertificateNamesInstanceAddresses`, `TestLoopbackRefusedInInstance` and `vrf-listener-refusals` with these two cases, and `vrf-mgmt-listener` with these services
5. **Phase: gNMI and Prometheus** -- each entry opens, a commit moves and closes them, `enabled` of gNMI is applied, `show gnmi` lists them, and the lockout check judges a gNMI session. AC-1, AC-7, AC-22, and AC-15 and AC-24 for these two
   - Tests: `TestGNMIOpensEveryEntry`, `TestExporterReconfigure`, `vrf-mgmt-telemetry`, and `TestCommitClosesRemovedListener`, `TestCommitKeepsSessionListener` and `listener-closed-by-commit` with these services
6. **Phase: the listen variables** -- the doctor uses the function of Phase 3, and has the finding of AC-18. AC-17 and AC-18 from the start to the client
   - Tests: `vrf-listen-variable`
7. **Phase: the variable of a list entry** -- after `spec-env-cli-layering-and-system-log.md` is in the tree. AC-19
   - Tests: `vrf-listen-variable` with the two forms

Phase 3 comes before the web interface, so that a VRF move over the web cannot cut off its operator. It also brings the one function for the listeners, so the check never judges another set than the one that Ze opens. The rule for a listen variable comes with that function, because the web interface can listen in an instance from Phase 4 on: without the rule `ze.web.listen` would then open it in the main router, which K-12 forbids.

**Notes for the implementer of Phase 3**

- The conflict check has two callers in the daemon and its commands: `ze config validate` (`FindListenerConflict`) and the BGP loader (`ValidateListenerConflicts` in `internal/component/bgp/config/loader_create.go`). No call was found on the commit path of a router without BGP, so AC-25 may need a new one there. Verify this first. `detectConflicts` in `cmd/ze/hub/listener_migrate.go` compares the listeners that a reload moves, and is not this check.
- The BGP loader refuses the load when two written entries conflict, also at a start. The addresses of an empty list stay out of it at a start.
- `RegisterBuiltinListenerDefaults` runs only when the doctor collects the listeners. The commit, the reload and `ze config validate` need these registrations too.
- `as112` and `geodns` also listen with an empty list, and register that themselves.
- "Closed" needs a meaning of its own in `Reconfigure`. Web, looking glass, MCP, REST and gRPC refuse an empty list, and SSH reads one as 127.0.0.1:2222.

## Checklist
- [x] Tests written for each acceptance criterion
- [x] Tests FAIL before the change of their phase, for the reason in "Red when"
- [x] Tests PASS after it: `./le test unit config`, `./le test functional parse`, and `./le test functional plugin` on Linux
- [x] `vrf-mgmt-listener` passes on Linux
- [x] The public pages of the phase are in its commit
- [x] The doctor codes have their entries
- [x] Review Gate

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (Wiring & refusals):** Moved `network-instance-label` and `network-instance-name` into `internal/component/config/yang/coreyang/ze-types.yang`, added `leaf network-instance` (default `default`) to `grouping listener`, extended `ListenerEndpoint` / `FindListenerConflict` per instance (`internal/component/config/listener.go`, `listener_instance.go`), added `RegisterListenerInstances` / `RegisterListenerLoopbackClamp` / `RegisterLocatedTreeValidator`, and added per-entry startup exclusion and cross-instance/loopback/VPP listener validation (`internal/plugins/networkinstance/listener_address.go`, `validate.go`). Confirmed A-4 on Linux 7.4.0-ze.
- **Phase 2 (SSH & device follower):** Added `vrfnet.Endpoint` (`internal/core/vrfnet/endpoint.go`), `vrffollow.Listener` (`ListenNow`, `ListenNowOrLater`, `WithWait`, `ReportWaiting` with `doctor-listener-instance-device` in `internal/core/vrffollow/listener.go`, `report.go`), shared `networkinstance.MissingDeviceFix`, hub `startListenerFollower` + `nameRefusedEntry` (`cmd/ze/hub/listener_follow.go`), SSH VRF listeners (`internal/component/ssh/listener_open.go`, `ssh.go`, `doctor_instance.go` with `doctor-ssh-no-default-listener`), and per-instance doctor bind probes (`internal/component/doctor/checks_listener.go`).
- **Phase 3 (Own-listener lockout, live close, empty-list conflicts, unified resolver):** Unified management listener resolution in `internal/component/config/mgmt_listener_resolve.go` & `cmd/ze/hub/listener_resolve.go`; extended `listenerMigrator` to compare `vrfnet.Endpoint` and close removed/disabled listeners immediately while keeping servers alive (including live `enabled` toggle on MCP); wired `CollectListenersWithDefaults` (`ensureBuiltinListenerDefaults`) into validation/commit/reload and `reportServiceNotStarted` for startup bind conflicts; added `vrfnet.WrapConnInstance`/`AddrNetworkInstance`, `CommitOrigin.NetworkInstance`, `judgeSessionListenerCommit` (`cmd/ze/hub/listener_lockout.go`), updated `refuseSessionInterfaceMove` text (`internal/component/iface/instance_lockout.go`), and `vrffollow.WithWait` on rollback.
- **Phase 4 (Web, gRPC, MCP, Looking Glass & per-instance certs):** Registered all four services for named instances, wired `vrffollow.Listener` into `internal/component/web`, `internal/component/api/grpc`, `internal/component/lg`, and `cmd/ze/hub/service_mcp.go`, added loopback clamps for `web insecure true` and `mcp` without `bind-remote true`, and implemented isolated per-instance self-signed certificates (`selfcert.WebCertHostsInInstance`, `LoadOrGenerateCertInInstance`, `pkg/zefs/keys.go` `KeyWebInstanceCert`/`KeyWebInstanceKey`, `WebServer.getCertificate`, `LGServer.getCertificate`).
- **Phase 5 (gNMI & Prometheus):** Extended `internal/component/gnmi` (`server.go`, `listener_open.go`, `show.go`) and `internal/component/telemetry/exporter` (`server.go`, `listener_open.go`) to open all configured entries, support named instances and live `Reconfigure` add/move/close/reopen (including live gNMI `enabled` toggle), emit `listeners` rows (`name`, `address`, `network-instance`, `state`) in `show gnmi`, and enforce own-listener commit lockout on gNMI sessions.
- **Phases 6 & 7 (Listen variables, doctor findings, path-level overrides):** Wired `internal/component/doctor/checks_listener.go` to `config.ResolveManagementServiceListeners` with `doctor-listen-variable-ignored` (AC-18), verified AC-17 single-instance preservation and loopback refusal, and verified AC-19 `ze.environment.<svc>.server` list-entry env override + derived CLI flag precedence (`cmd/ze/ze_core_dispatch.go`, `cmd/ze/vrf_listen_override_test.go`).
- **Functional tests:** Promoted all 9 verified `.ci` tests in `0d3fc589b4` (all 9 PASS on Linux 7.4.0-ze; the 3 non-QEMU tests also passed 80/80 stress-repro under 64-burner load).

### Bugs Found/Fixed
- `e4965d04c2`: Bound exact IPv4/IPv6 TCP family (`vrfnet.Endpoint.TCPNetwork()`) so Linux does not open `0.0.0.0` as dual-stack `[::]` causing reload mismatch; fixed live doctor checks for waiting listeners and ignored listen variables. Covered by `vrf-mgmt-listener-move.ci`, `vrf-mgmt-listener-device.ci`, `vrf-listen-variable.ci`.
- `340c1fba03`: Fixed looking-glass env TLS inheritance and exporter test HTTP keep-alive socket hold during close assertions. Covered by `TestExporterReconfigure` and `cmd/ze/hub/lg_transport_test.go`.
- `b8f5b447cc`: Sent `Mcp-Method` header in `client/vrf-mcp-list` test fixture probe. Covered by `vrf-mgmt-listener.ci`.
- `bf52d7dce7`, `3eabec6453`, `0d5f64e651`, `8d06f67cf2`: Fixed Phase 3–5 test harness expectations and nil-container edge cases; all 5 AC-24 pre-existing test updates approved via `ze-test-judge` (`Weakening-approved:` trailers in `005b040fee`, `c325e24fc3`, `f98f754d33`).

### Documentation Updates
- Departed architecture docs updated (all 6 `departs` rows in `## Design documents`):
  - `docs/architecture/web-interface.md` (`## TLS`, isolated hunk `tmp/session/2026-12-25-125101/scratch/web-interface-tls.patch` in Commit A) — `<!-- source: internal/core/selfcert/selfcert.go -- WebCertHostsInInstance, LoadOrGenerateCertInInstance -->`, `<!-- source: pkg/zefs/keys.go -- KeyWebInstanceCert, KeyWebInstanceKey -->`, `<!-- source: internal/component/web/server.go -- WebServer.getCertificate -->`
  - `docs/architecture/pki/tls-listeners.md` (updated in `005b040fee`, `a773a8ecad`) — per-instance self-signed stores and closing removed LG listeners
  - `docs/architecture/config/yang-config-design.md` (updated in `2ff7928086`, `c325e24fc3`) — updated lockout text and own-listener check
  - `docs/architecture/cli/command-namespacing.md` (updated in Commit A) — seven remote management services in named network instances (`<!-- source: internal/component/config/listener_instance.go -- RegisterListenerInstances -->`)
  - `docs/architecture/hub-architecture.md` (updated in `f98f754d33`) — live gNMI `enabled` and listener reload via `listenerMigrator`
- Additional architecture docs updated in `Spec-work` commits: `docs/architecture/api/architecture.md`, `docs/architecture/config/environment.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/config/syntax.md`, `docs/architecture/bfd.md`, `docs/architecture/iface/management.md`.
- Public pages (`### Public Pages`):
  - `features/network-instance.md` (Commit A): updated `Real-path tests` (all 9 promoted `.ci` files), `Scope gaps`, `Description`, source anchors, and `Doc review` (2026-12-27).
  - `features/graceful-listener-migration.md` & `features/gnmi.md` (landed in `005b040fee`, `f98f754d33`).
  - `docs/guide/network-instances.md` (Commit A), `docs/features/interfaces.md` (Commit A), `website/compare/nos.md` + `website/data/comparisons/nos.json` (Commit A).
  - `docs/guide/configuration.md` (updated in Commit A to fix 2 stale source anchors), `docs/guide/config-reload.md` (updated in Commit A to fix 1 stale source anchor `setExporter` -> `setPrometheus`), `docs/guide/authentication.md`, `docs/guide/gnmi.md`, `docs/guide/mcp/overview.md`, `docs/guide/migrating-from-vyos.md`, `docs/guide/monitoring.md`, `docs/guide/source-access-lists.md` (landed in `Spec-work: vrf-management-listeners` commits).
  - Checked unchanged tied pages (`website/changes/fragments/vrf-management-listeners.md` `checked:`): `docs/guide/policy-routing.md`, `docs/guide/command-reference.md`, `website/compare/bgp.md`, `website/compare/bgp/api.md`, `website/compare/bgp/management.md`, `website/compare/bgp/monitoring.md`, `website/compare/bgp/projects.md`, `website/developers/index.md`, `website/faq/faq.md`, `website/project/index.md`, `website/use-cases/appliance-lifecycle/index.md`, `website/use-cases/as-path-topology/index.md`, `website/use-cases/fleet-management/index.md`, `website/use-cases/route-server/index.md`.
- `./le doc check all`: all in-repo checks (YANG/handler contract, command usage/help shape, source anchors, rules render/round-trip/gate-map/format/digest, discovery indexes, doc hierarchy/coverage, 3238 digest anchors) pass; only external sandbox-restricted paths (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`) and 2 pre-existing unrelated journal rows (`behavior-change-leaves-repository-users-stale.md`, `command-takes-an-untyped-positional-value.md`) reported.
- Wiki pages left behind until next wiki sync (from `./le doc pages list spec vrf-management-listeners`): `address-families.md`, `address-groups.md`, `bgp-adj-rib-in.md`, `bgp-hostname.md`, `bgp-route-modify.md`, `bgp-softver.md`, `class-of-service.md`, `community-filters.md`, `configuration-bgp.md`, `configuration-interfaces.md`, `configuration-reference.md`, `configuration.md`, `dhcp-server.md`, `fib-kernel.md`, `gnmi.md`, `mcp.md`, `monitoring.md`, `ntp.md`, `overview.md`, `peers.md`, `source-access-lists.md`, `sysctl.md`, `system.md`, `telemetry.md`, `yang-model.md`.

### Deviations from Plan
- None in behavior or scope. All 7 phases (including Phase 7 AC-19 after `spec-env-cli-layering-and-system-log` landed) and all 25 acceptance criteria were delivered in full.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `docs/features/interfaces.md` line 146 and `website/data/comparisons/nos.json` / `website/compare/nos.md` were not updated during Phases 2/4/5 and still stated only SSH could listen in a named instance | All 7 remote management services listen in named network instances | Closure step 4 public-pages audit (`./le doc pages list` + grep) | Repaired in Commit A alongside `features/network-instance.md` and `docs/guide/network-instances.md` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Shared `zt:listener` grouping gets `network-instance` (default `default`) | Done | `internal/component/config/yang/coreyang/ze-types.yang` (`grouping listener`, `typedef network-instance-name`) | All 15 listener lists inherit it |
| Listener in an instance answers there and never falls back to `default` (K-12) | Done | `internal/core/vrfnet/vrfnet.go` (`Listen`), `internal/core/vrffollow/listener.go` (`Listener`) | Verified on Linux 7.4.0-ze for all 7 services |
| Changing `network-instance` alone moves the listener | Done | `cmd/ze/hub/listener_migrate.go` (`listenerMigrator`, `Reconfigurable` using `[]vrfnet.Endpoint`) | Verified by `vrf-mgmt-listener-move.ci` |
| Lost VRF device recovered without commit (K-10) | Done | `internal/core/vrffollow/listener.go` (`ListenNowOrLater`, `Follower`) | Verified by `vrf-mgmt-listener-device.ci` |
| Plain commit cannot remove/move away its own session's listener | Done | `cmd/ze/hub/listener_lockout.go` (`judgeSessionListenerCommit`), `internal/core/sourceaccess/commit_guard.go` | Verified by `commit-lockout-own-listener.ci`, `vrf-mgmt-move-confirmed.ci` |
| Unsupported services, loopback, cross-instance IPs, VPP refused by name with fix | Done | `internal/plugins/networkinstance/listener_address.go` (`refuseListenerAddresses`), `internal/component/config/listener_instance.go` | Verified by `vrf-listener-refusals.ci` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/vrf-mgmt-listener.ci`, `test/plugin/vrf-mgmt-telemetry.ci` | All 7 services answer in `mgmt`, refuse in `default` on Linux 7.4.0-ze |
| AC-2 | Done | `TestListenerConflictPerNetworkInstance`, `vrf-listener-refusals.ci`, `vrf-mgmt-listener.ci`, `vrf-mgmt-telemetry.ci` | Same `ip:port` in `default` and `mgmt`; in-instance conflict refused |
| AC-3 | Done | `TestDefaultInstanceIsNoVRF` (`internal/component/config/listener_instance_test.go`) | `default` maps to empty device (`""`) |
| AC-4 | Done | `TestMissingInstanceNamedNotConflict`, `test/parse/vrf-listener-refusals.ci` | Unknown instance refused naming entry, unknown name, configured instances; rescue on start |
| AC-5a | Done | `TestListenerSurvivesDevice`, `test/plugin/vrf-mgmt-listener-device.ci` | Live delete/recreate recovers without commit; `doctor-listener-instance-device` raises & clears |
| AC-5b | Done | `TestListenerOpenNowRefusesAbsentDevice`, `test/plugin/vrf-mgmt-listener-move.ci` | Commit moving listener onto absent device refused; existing listener stays |
| AC-5c | Done | `test/plugin/vrf-mgmt-listener-move.ci` | Commit touching `network` recreates VRF device before SSH moves; foreign dummy device refused |
| AC-6 | Done | `TestListenerMigrateNetworkInstanceChange`, `test/plugin/vrf-mgmt-listener-move.ci` | Instance-only reload moves listener between `default` and `mgmt` |
| AC-7 | Done | `TestShowGNMIStatus_Running`, `TestInstanceProbeFindingNamesTheInstance`, `vrf-mgmt-listener.ci`, `vrf-mgmt-telemetry.ci` | `show gnmi`, start output, logs, and `ze show doctor` name the instance |
| AC-8 | Done | `TestListenerVPPRefusesInstance` | VPP with LCP enabled refuses named-instance listeners |
| AC-9 | Done | `TestListenerVPPRefusesInstance`, `test/parse/vrf-listener-refusals.ci` | VPP refuses named-instance listener naming entry, instance, and `delete` fix |
| AC-10 | Done | `TestListenerVPPRefusesInstance`, `test/parse/vrf-listener-refusals.ci` | VPP accepts `default` / omitted `network-instance` |
| AC-11 | Done | `TestUnsupportedServiceRefusesInstance`, `TestStartKeepsRefusedListenerDown`, `test/parse/vrf-listener-refusals.ci` | All 7 unsupported listener services refused at validate/commit and excluded per entry at start |
| AC-12 | Done | `TestListenAddressJudgedInItsInstance`, `TestStartKeepsRefusedListenerDown`, `test/parse/vrf-listener-refusals.ci` | Cross-instance listen addresses refused in both directions; shared & dynamic addresses accepted |
| AC-13 | Done | `TestLoopbackRefusedInInstance`, `TestStartKeepsRefusedListenerDown`, `test/parse/vrf-listener-refusals.ci` | Written loopback, MCP without `bind-remote true`, and web `insecure true` refused in named instance |
| AC-14 | Done | `test/plugin/vrf-mgmt-move-confirmed.ci`, `test/plugin/ni-commit-lockout.ci` | Interface move requires `commit confirmed`; new session in `mgmt` runs `commit accept` |
| AC-15 | Done | `TestCommitKeepsSessionListener`, `test/plugin/commit-lockout-own-listener.ci` | Plain commit removing/moving own listener refused on SSH, web, REST, gRPC, gNMI, MCP; port-only allowed |
| AC-16 | Done | `TestRevertWaitsForDevice`, `test/plugin/vrf-mgmt-move-confirmed.ci` | Confirmed-commit timeout restores old listeners with `vrffollow.WithWait` even if VRF device disappeared |
| AC-17 | Done | `TestListenVariableKeepsInstance`, `test/plugin/vrf-listen-variable.ci` | `ze.*.listen` preserves single named instance across start/reload and refuses loopback in named instance |
| AC-18 | Done | `TestListenVariableKeepsInstance`, `internal/component/doctor/checks_listener_variable_test.go`, `test/plugin/vrf-listen-variable.ci` | Listen var ignored across 2+ instances with `doctor-listen-variable-ignored` warning |
| AC-19 | Done | `TestAC19WebListEntryEnvOverrideAndCLIFlagPrecedence` (`cmd/ze/vrf_listen_override_test.go`), `test/plugin/vrf-listen-variable.ci` | `ze.environment.web.server` overrides instance; CLI flag overrides env var |
| AC-20 | Done | `internal/component/ssh/doctor_instance_test.go`, `test/parse/vrf-listener-refusals.ci` | SSH-only-in-VRF accepted with `doctor-ssh-no-default-listener` warning and `127.0.0.1` fix |
| AC-21 | Done | `TestWebCertificateNamesInstanceAddresses`, `test/plugin/vrf-mgmt-listener.ci` | Wildcard web/LG listeners in `mgmt` serve isolated cert with `mgmt` IPs only |
| AC-22 | Done | `TestGNMIOpensEveryEntry`, `TestExporterReconfigure`, `test/plugin/vrf-mgmt-telemetry.ci` | gNMI and Prometheus open all entries and add/change/delete live on commit |
| AC-23 | Done | `test/plugin/vrf-mgmt-listener.ci`, `test/plugin/vrf-mgmt-telemetry.ci` | `deny-from` enforced on every service in both `default` and `mgmt` |
| AC-24 | Done | `TestCommitClosesRemovedListener`, `test/plugin/listener-closed-by-commit.ci` | Removed/disabled listeners close live on all 8 services and reopen on re-enable/rollback |
| AC-25 | Done | `TestValidateSeesListenerOfEmptyList`, `TestStartReportsDefaultListenerConflict`, `test/parse/vrf-listener-refusals.ci` | Empty-list conflicts refused at validate/commit/reload; start reports `doctor-service-not-started` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestListenerLeafInEveryService` | Done | `internal/component/config/infra/listener_instance_test.go` | Exact name |
| `TestListenerConflictPerNetworkInstance` | Done | `internal/component/config/listener_instance_test.go` | Exact name |
| `TestDefaultInstanceIsNoVRF` | Done | `internal/component/config/listener_instance_test.go` | Exact name |
| `TestMissingInstanceNamedNotConflict` | Done | `internal/component/config/infra/listener_instance_test.go` | Exact name |
| `TestUnsupportedServiceRefusesInstance` | Done | `internal/component/config/listener_instance_refusal_test.go` | Exact name |
| `TestStartKeepsRefusedListenerDown` | Done | `internal/component/config/infra/listener_instance_test.go` | Exact name |
| `TestListenAddressJudgedInItsInstance` | Done | `internal/plugins/networkinstance/listener_address_test.go` | Exact name |
| `TestLoopbackRefusedInInstance` | Done | `internal/plugins/networkinstance/listener_address_test.go` | Exact name |
| `TestListenerVPPRefusesInstance` | Done | `internal/plugins/networkinstance/listener_address_test.go` | Exact name |
| `TestListenerSurvivesDevice` | Done | `internal/core/vrffollow/listener_test.go` | Exact name |
| `TestListenerOpenNowRefusesAbsentDevice` | Done | `internal/core/vrffollow/listener_test.go` | Exact name |
| `TestListenerMigrateNetworkInstanceChange` | Done | `cmd/ze/hub/listener_endpoints_test.go` | Exact name |
| `TestReloadKeepsWaitingListener` | Done | `internal/component/ssh/listener_instance_test.go` | Exact name |
| `TestRevertWaitsForDevice` | Done | `cmd/ze/hub/listener_follow_test.go` | Exact name |
| `TestCommitKeepsSessionListener` | Done | `cmd/ze/hub/listener_lockout_test.go` | Exact name |
| `TestListenersOfConfiguration` | Done | `cmd/ze/hub/listener_resolve_test.go` | Exact name |
| `TestCommitClosesRemovedListener` | Done | `cmd/ze/hub/listener_close_test.go` | Exact name |
| `TestValidateSeesListenerOfEmptyList` | Done | `internal/component/config/cli/validate_empty_list_conflict_test.go` | Exact name |
| `TestStartReportsDefaultListenerConflict` | Done | `cmd/ze/hub/listener_resolve_test.go` | Exact name |
| `TestSourceListsReadTheLoweredEnvironment` | Done | `internal/component/config/commit_lockout_test.go` | Exact name |
| `TestListenVariableKeepsInstance` | Done | `cmd/ze/hub/listener_resolve_test.go` | Exact name |
| `TestWebCertificateNamesInstanceAddresses` | Done | `internal/core/selfcert/instance_test.go` | Exact name |
| `TestGNMIOpensEveryEntry` | Done | `internal/component/gnmi/listener_instance_test.go` | Exact name |
| `TestExporterReconfigure` | Done | `internal/component/telemetry/exporter/reconfigure_test.go` | Exact name |
| 9 Functional `.ci` tests | Done | `test/parse/vrf-listener-refusals.ci`, `test/plugin/{commit-lockout-own-listener,listener-closed-by-commit,vrf-listen-variable,vrf-mgmt-listener-device,vrf-mgmt-listener-move,vrf-mgmt-listener,vrf-mgmt-move-confirmed,vrf-mgmt-telemetry}.ci` | All 9 promoted in `0d3fc589b4`, PASS on Linux 7.4.0-ze |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 15 declared directories under `## Subsystems changed` | Done | Every changed file lies under declared subsystems, tests, fixtures, or planned documentation (`git log --grep="Spec-work: vrf-management-listeners" --name-only`) |

### Audit Summary
- **Total items:** 25 ACs, 24 TDD unit tests, 9 functional tests, 6 `departs` doc rows, 15 subsystems
- **Done:** All 25 ACs, 24 unit tests, 9 functional tests, 6 `departs` doc rows, all public pages & news fragment
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Listeners in a named VRF answer only there with no fallback to `default` (K-12) | Functional (Linux 7.4.0-ze QEMU netns) | `test/plugin/vrf-mgmt-listener.ci` (PASS 19.6s: SSH, web + AC-21 cert, LG, gRPC, MCP) and `test/plugin/vrf-mgmt-telemetry.ci` (PASS 17.5s: gNMI, Prometheus) |
| Instance-only reload moves listener cleanly | Functional (Linux 7.4.0-ze QEMU netns) | `test/plugin/vrf-mgmt-listener-move.ci` (PASS 18.6s) + `TestListenerMigrateNetworkInstanceChange` |
| Lost VRF device recovers listeners without commit (K-10) | Functional (Linux 7.4.0-ze QEMU netns) | `test/plugin/vrf-mgmt-listener-device.ci` (PASS 8.7s: live `ip link del`/`add`, `doctor-listener-instance-device` raises and clears) |
| Plain commit cannot remove/move its own session's listener; confirmed rollback works even if VRF device disappears | Functional (host + Linux 7.4.0-ze QEMU netns) | `test/plugin/commit-lockout-own-listener.ci` (PASS 9.1s, 80/80 stress-repro) and `test/plugin/vrf-mgmt-move-confirmed.ci` (PASS 21.8s) |
| Removed/disabled listeners close live; listen vars preserve single instance and honor path overrides | Functional (host + Linux 7.4.0-ze QEMU netns) | `test/plugin/listener-closed-by-commit.ci` (PASS 15.2s, 80/80 stress-repro) and `test/plugin/vrf-listen-variable.ci` (PASS 16.2s) |
| Invalid VRF listeners, unsupported services, loopback, cross-instance IPs, VPP, and empty-list conflicts refused by name with fix | Functional (Linux parse/doctor) | `test/parse/vrf-listener-refusals.ci` (PASS 5.2s, 80/80 stress-repro) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — every in-scope item (Phases 1–7, AC-1..AC-25) is implemented and verified; VPP named-instance listeners and outbound management clients were explicitly outside this spec's scope | Already owned by sibling VRF specs | `plan/post-release/features/spec-vrf.md` (VPP) and `plan/post-release/features/spec-vrf-4-protocols-and-services.md` (child 4c outbound clients) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Main thread runs `./le spec review record ...` (sandbox forbids `git apply --cached` on `.git/objects/` for `hunks docs/architecture/web-interface.md`) |
| `./le spec review check` | Main thread runs `./le spec review check ...` right before Commit A |
| Rounds | 1 |
| Reviewer lenses used | wiring+spec-completeness (`/ze-review-spec`), logic+security+guards+style (`/ze-review`), design-documents+public-pages |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | `docs/features/interfaces.md`, `website/data/comparisons/nos.json`, and `website/compare/nos.md` still stated only SSH could listen in a named network instance | `docs/features/interfaces.md`, `website/data/comparisons/nos.json`, `website/compare/nos.md` | Updated in Commit A to list all seven remote management services with source anchors |
| doc-2 | ISSUE | Three stale source-anchor symbols flagged by `./le doc check all`: `applyListenOverride` & `bindListeners` (`docs/guide/configuration.md`) and `setExporter` (`docs/guide/config-reload.md`) | `docs/guide/configuration.md`, `docs/guide/config-reload.md` | Updated in Commit A to `syncIgnoredListenVariable` + `ResolveListenOverride`, `Server.Start, Server.Reconfigure`, and `setPrometheus`; moved `docs/guide/config-reload.md` to `pages:` in news fragment |
| note-1 | NOTE | `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` `list instance` description prose still mentions SSH alone | `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` | Recorded as NOTE (non-blocking prose inside YANG description; no code behavior affected) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/parse/vrf-listener-refusals.ci` | Yes | `-rw-r--r-- 14752 test/parse/vrf-listener-refusals.ci` |
| `test/plugin/commit-lockout-own-listener.ci` | Yes | `-rw-r--r-- 3013 test/plugin/commit-lockout-own-listener.ci` |
| `test/plugin/listener-closed-by-commit.ci` | Yes | `-rw-r--r-- 6919 test/plugin/listener-closed-by-commit.ci` |
| `test/plugin/vrf-listen-variable.ci` | Yes | `-rw-r--r-- 9467 test/plugin/vrf-listen-variable.ci` |
| `test/plugin/vrf-mgmt-listener-device.ci` | Yes | `-rw-r--r-- 4752 test/plugin/vrf-mgmt-listener-device.ci` |
| `test/plugin/vrf-mgmt-listener-move.ci` | Yes | `-rw-r--r-- 10338 test/plugin/vrf-mgmt-listener-move.ci` |
| `test/plugin/vrf-mgmt-listener.ci` | Yes | `-rw-r--r-- 11561 test/plugin/vrf-mgmt-listener.ci` |
| `test/plugin/vrf-mgmt-move-confirmed.ci` | Yes | `-rw-r--r-- 8366 test/plugin/vrf-mgmt-move-confirmed.ci` |
| `test/plugin/vrf-mgmt-telemetry.ci` | Yes | `-rw-r--r-- 10912 test/plugin/vrf-mgmt-telemetry.ci` |
| `website/changes/fragments/vrf-management-listeners.md` | Yes | Created in Commit A with all required front-matter keys and 6 operator headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-2, AC-7, AC-21, AC-23 | 7 VRF listeners, same-port coexistence, instance display, isolated web/LG certs, `deny-from` | `RegisterListenerInstances` (`internal/component/config/listener_instance.go`), `WebCertHostsInInstance` (`internal/core/selfcert/selfcert.go`), `vrf-mgmt-listener.ci` PASS 19.6s, `vrf-mgmt-telemetry.ci` PASS 17.5s |
| AC-3..AC-4, AC-8..AC-13, AC-20, AC-25 | Default-is-no-VRF, unknown instance, VPP/unsupported/cross-instance/loopback refusals, SSH-only warning, empty-list conflicts | `refuseUnknownListenerInstance`, `refuseListenerAddresses`, `checkSSHDefaultListener`, `ensureBuiltinListenerDefaults`, `vrf-listener-refusals.ci` PASS 5.2s (80/80 stress-repro) |
| AC-5a..AC-6, AC-16 | Device follower live delete/recreate, commit refusal on absent device, `network` recreate, instance-only move, waiting rollback | `vrffollow.Listener` (`ListenNow`/`ListenNowOrLater`/`WithWait`), `vrf-mgmt-listener-device.ci` PASS 8.7s, `vrf-mgmt-listener-move.ci` PASS 18.6s, `vrf-mgmt-move-confirmed.ci` PASS 21.8s |
| AC-14..AC-15 | Interface-move lockout and own-listener plain-commit lockout | `refuseSessionInterfaceMove` (`internal/component/iface/instance_lockout.go`), `judgeSessionListenerCommit` (`cmd/ze/hub/listener_lockout.go`), `commit-lockout-own-listener.ci` PASS 9.1s (80/80), `vrf-mgmt-move-confirmed.ci` PASS 21.8s |
| AC-17..AC-19 | Listen-variable single-instance preservation, multi-instance ignore + doctor warning, path-level list-entry override & CLI precedence | `ResolveManagementServiceListeners` (`internal/component/config/mgmt_listener_resolve.go`), `TestAC19WebListEntryEnvOverrideAndCLIFlagPrecedence`, `vrf-listen-variable.ci` PASS 16.2s |
| AC-22, AC-24 | gNMI/Prometheus multi-listener reload + live close/reopen of removed/disabled listeners across all 8 services | `TestGNMIOpensEveryEntry`, `TestExporterReconfigure`, `TestCommitClosesRemovedListener`, `vrf-mgmt-telemetry.ci` PASS 17.5s, `listener-closed-by-commit.ci` PASS 15.2s (80/80) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `environment ssh/web/lg/grpc/mcp/gnmi/prometheus server ... network-instance mgmt` at start | `test/plugin/vrf-mgmt-listener.ci`, `test/plugin/vrf-mgmt-telemetry.ci` | Yes (read headers & verified PASS on Linux 7.4.0-ze) |
| Live commit changing only `network-instance` / absent device / `network` recreate | `test/plugin/vrf-mgmt-listener-move.ci` | Yes (read header & verified PASS on Linux 7.4.0-ze) |
| Live VRF device delete & recreate without commit | `test/plugin/vrf-mgmt-listener-device.ci` | Yes (read header & verified PASS on Linux 7.4.0-ze) |
| Plain commit removing/moving own listener & confirmed rollback | `test/plugin/commit-lockout-own-listener.ci`, `test/plugin/vrf-mgmt-move-confirmed.ci` | Yes (read headers & verified PASS) |
| Commit disabling/deleting service listeners (`enabled false`) | `test/plugin/listener-closed-by-commit.ci` | Yes (read header & verified PASS 80/80) |
| Listen variables & AC-19 path override / CLI precedence | `test/plugin/vrf-listen-variable.ci` | Yes (read header & verified PASS on Linux 7.4.0-ze) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `test/plugin/vrf-mgmt-listener.ci` (PASS 19.6s) & `test/plugin/vrf-mgmt-telemetry.ci` (PASS 17.5s) bind identical `ip:port` simultaneously in `default` and `mgmt` on Linux 7.4.0-ze |
| A-2 | confirmed | `TestListenerLeafInEveryService` (`internal/component/config/infra/listener_instance_test.go`) confirms all 15 `ze:listener` lists inherit `zt:network-instance-name` from `ze-types.yang` |
| A-3 | confirmed | `TestListenerSurvivesDevice` (`internal/core/vrffollow/listener_test.go`) & `test/plugin/vrf-mgmt-listener-device.ci` (PASS 8.7s) confirm SSH/HTTP/gRPC accept loops block cleanly across VRF device loss and resume on recreation |
| A-4 | confirmed | Tested on Linux 7.4.0-ze in Phase 1: Linux VRF device created by `instance_linux.go` has no loopback address; loopback enforcement verified by `TestLoopbackRefusedInInstance` & `test/parse/vrf-listener-refusals.ci` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| All 6 `departs` architecture docs (`web-interface.md`, `pki/tls-listeners.md` x2, `yang-config-design.md`, `command-namespacing.md`, `hub-architecture.md`) | Verified each updated section against `selfcert.go`, `web/server.go`, `listener_migrate.go`, `listener_lockout.go`, `listener_instance.go`, `mgmt_auth_reload.go` | Yes |
| Feature declarations (`features/network-instance.md`, `features/graceful-listener-migration.md`, `features/gnmi.md`) | All 9 `.ci` paths, `Scope gaps`, `Description`, source anchors, and `Doc review` 2026-12-27 match producing functions | Yes |
| Public user guides & comparisons (`docs/guide/*`, `docs/features/interfaces.md`, `website/compare/nos.md`, `website/data/comparisons/nos.json`) | Verified against producing functions; stale `interfaces.md` and `nos.json`/`nos.md` fixed in Commit A; unchanged tied pages read and listed under `checked:` in `website/changes/fragments/vrf-management-listeners.md` | Yes |
| Non-applicable categories (API/RPC args, new plugins, wire format, SDK, RFCs, test infra, route metadata, Prometheus series, registry inventory) | Verified via `git log --grep="Spec-work: vrf-management-listeners" --name-only`: no wire packet, SDK method, RFC, or metric series added | Yes |
