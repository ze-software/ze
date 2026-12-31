# Spec: cli-command-tunnel-1 -- One command through an SSH tunnel, and the shared tunnel part

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Adds a new way to reach a machine. Every supported release feature works without it. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

## Task

An operator types a Ze command on their own computer. The command runs on a
fleet machine that the computer cannot reach directly. Ze opens a tunnel for
that command, sends only that command's connection through it, and closes it
with the command.

This child builds two things:

1. **The shared part.** The configuration of tunnels and saved targets, the one
   connection point that every remote command uses, the registration of tunnel
   technologies, and the rules that bind all of them.
2. **The first technology, SSH.** Ze logs in to a machine that the computer can
   reach and opens the connection to the target through that login. The hub is
   the usual such machine, so Ze's own SSH server learns to forward, off unless
   configured.

The umbrella is `spec-cli-command-tunnel-0-umbrella.md`. Children 2 (WireGuard)
and 3 (tunnels of the Linux kernel, IPsec first) register with the shared part
built here. This spec can be built, tested and shipped without them. The order
of the children is a building order only: no technology is preferred.

### What Thomas said (verbatim)

| # | Words |
|---|-------|
| 1 | "yes you are right thar rhe command tp request a command with fleet but we should be able to commect to the fleet machine ans run the command from a local machine. for example the local machind could have a wireguard conf with the fleet and bring it up on demand when in need to run a command" |
| 2 | Asked whether the tunnel ends on the hub (recommended), on each router, or both: "yes. ut only the command is going through whatever tunnel we create" |
| 3 | "and it is not always up only when running command" |
| 4 | "or at least it should be an option" |
| 5 | "and not route any traffic via the tunnel but thr command" |
| 6 | "ssh os fine as one of the tunneling tech" |
| 7 | "no order the config decide what should be used" |
| 8 | "if we can bring a tunnel we can use it from the commands" |
| 9 | "so ipsec, etc also options" |
| 10 | "need to be secure tho" |

The readings the main session made of these words are in the umbrella, under
"Readings, not rulings". They are not Thomas's words.

### What the operator types and sees

The computer's own `ze.conf` holds the tunnel and the target:

```
connect {
    tunnel hub {
        ssh {
            address hub.example.net;
            port 2222;
            user operator;
            login agent;
            source-address auto;
        }
    }
    target edge-01 {
        address 10.0.0.7;
        port 2222;
        user operator;
        tunnel hub;
    }
}
```

The operator runs one command:

```
$ ze cli --remote edge-01 -c "show version"
password for operator@edge-01 (10.0.0.7:2222, through tunnel hub):
ze 26.12.27 ...
```

`login agent` proves the operator to the hub with a key held by the SSH agent.
The password belongs to `edge-01` and travels encrypted from the computer to
`edge-01`: the hub carries it and cannot read it. When the answer is printed,
the tunnel is closed.

The hub permits exactly this:

```
environment {
    ssh {
        forward edge-01 {
            address [ 10.0.0.7 ];
            port 2222;
            user [ operator ];
            source-address auto;
        }
    }
}
```

### When a tunnel is needed

| The operator wants | Tunnel |
|--------------------|--------|
| A command on the hub, and the computer reaches the hub's SSH port | None. SSH already encrypts the connection and proves both ends. The target names no tunnel. |
| A command on a router, and only the hub reaches the router | `tunnel` with `ssh` naming the hub |
| A command on the hub or a router behind another company SSH server | `tunnel` with `ssh` naming that server |
| A command relayed by the hub over the fleet session | None. `request fleet command device edge-01 run "..."` is implemented (`docs/architecture/fleet-config.md`, `docs/guide/fleet-config.md`; `spec-fleet-9-device-command-relay`, closed 2026-12-31). This spec does not change it. An operator can type that command to the hub, with or without a tunnel. |

## Post-Compaction Recovery

1. This file, then the umbrella's security section.
2. `internal/component/cli/sshclient/answer.go` (`dialDaemonContext`) and
   `client.go` (`ProbeDaemon`, `DaemonAddressOf`, `hostKeyCallback`): the two
   places the client opens a connection today.
3. `internal/component/ssh/passwordauth.go` (`isLocalTransport`): why the hub
   must never forward to a loopback address.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform rules
  → Constraint: `pkg/` is imported from outside the repository. This spec adds no symbol there. It changes one description text in `pkg/zefs/keys.go`.
- [ ] `standards/rfc/full/rfc4254.txt`, sections 5.1, 5.3 and 7.2 - the request the hub newly serves
  → Constraint: see "RFC Documentation" for the requirements, the reason codes and the tests.
- [ ] `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` - stored password hash
  → Constraint: a server accepts the stored hash only from a local transport. A forward that ends on the hub's loopback would make a remote caller local.
- [ ] `docs/architecture/resolve.md` - name resolution of the local CLI
  → Decision: local CLI DNS settings live in the standard `ze.conf`, not in a client-only file.
- [ ] `docs/architecture/config/environment.md` - where settings live
  → Decision: a setting is not placed under `environment` only to get an environment variable. So tunnels and targets get their own block, `connect`.
  → Constraint: a registered environment variable gets a command-line option automatically. A password must not be on a command line, so the gateway password has no variable.
- [ ] `docs/architecture/config/yang-config-design.md` - configuration rules
  → Constraint: a technology's settings are defined by its own module and attached by `augment`; they do not exist in a build without it.
  → Constraint: Ze states the source address of each connection it starts to a configured server.
  → Constraint: a list of addresses to match takes policy address groups through the shared type.
- [ ] `docs/architecture/cli/error-surface.md` - errors
  → Constraint: each refusal states the problem, the reason and the fix, with the fix last.

**Key insights:**
- The SSH library in `vendor/` already opens a connection through a login (`Client.DialContext`). No new module.
- Ze's SSH server forwards nothing today: the vendored server registers only the `session` channel type and refuses the others.
- An SSH client that registers no handler rejects every channel the far end tries to open, so nothing comes back from the gateway.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/cli/sshclient/answer.go` - `dialDaemonContext` opens every SSH login of the shared client: name resolution, host key check, TCP connect, handshake deadline, password login
- [ ] `internal/component/cli/sshclient/client.go` - credentials, the saved default target, `ProbeDaemon` (a second, separate TCP connect of at most two seconds), and `hostKeyCallback`, which skips the check for loopback names and under `ze.ssh.insecure`
- [ ] `internal/component/cli/sshclient/reach.go`, `host_keys.go`, `refusal.go`, `terminal.go` - probe then credentials, `known_hosts`, refused logins, interactive session
- [ ] `internal/component/cli/client/main.go`, `daemon_unanswered.go` - `ze cli`: a `show version` login before `-c`, a DNS lookup of the target name when credentials are missing, a probe after a failure, and the offline fallback
- [ ] `internal/plugins/connect/main.go` - `ze connect add`, `list`, `remove`, `default` over the local store
- [ ] `internal/appliance/cmd_config_push.go` - its own SSH connect, with agent keys and its own host key check
- [ ] `internal/plugins/skills/agent_context.go` - its own TCP connect to the saved default target
- [ ] `internal/component/ssh/passwordauth.go`, `login.go`, `subsystem.go`, `panic_guard.go`, `idle_timeout.go` - server login, authorizer, session limits
- [ ] `internal/component/ssh/yang/ze-ssh-conf.yang` - `environment ssh`
- [ ] `internal/component/resolve/cli/offline_dns.go` - finds and reads the local `ze.conf`
- [ ] `vendor/charm.land/ssh/server.go` - `ChannelHandlers`; `DirectTCPIPHandler` exists and is not registered

**Facts found that shape the design:**
- An SSH channel used as a connection refuses every deadline: the vendored `chanConn` answers `SetDeadline` with an error. `dialDaemonContext` sets one before the handshake and clears it after, and treats either error as a failed connect. So the login above the connection point must change too.
- `cmdSSHExec` in `internal/plugins/signal/main.go` loads the credentials of the default target and then replaces the host with `--host`. The default target's user and stored hash go to the other machine. This happens today.
- `readCredentials` fills a missing port, user and hash from the store, and refuses a target with no stored user.
- `parseRemote` answers port 2222 when none was typed, so a typed port cannot be told from a missing one.
- `ProbeDaemon` proves only that something accepts a TCP connection. `ze status` uses it and never logs in. `ze signal` does not probe.
- `runStoredEditor` loads credentials for the default target, probes it, and when nothing answers starts a temporary daemon and replaces the host with that daemon's address.
- `sshBuildImpl` gives the SSH server its settings once. A reload tells the server of new listeners, source lists and accounts, and of nothing else, so a new `forward` would not apply without the work of package 11.
- A block that a build does not know is an unknown keyword, and the refusal stops the whole file. The generated table behind `GatedAddedNodeRequirements` names, in every build, each word that a gated module adds to another module's tree.
- `ReadFirstPassSubtree` reads one marked block of a file strictly and skips the rest, so an error elsewhere, or a block of an external program, does not stop it.
- `ze connect add` stores a password as a bcrypt hash. A server accepts that hash only from a local transport, so a saved remote target can log in today only through `ZE_SSH_PASSWORD`, or through a prompt for another user.
- One variable, `ze.ssh.password`, holds the only password. A second hop needs its own source, or the target's password would be offered to the gateway.
- Loopback names skip the host key check. Through a tunnel, a loopback name means the far machine, so the exemption must not apply there.
- `readLocalConfigBytes` answers "no bytes" for a missing file, an unreadable file and an unreadable store alike. The shared part needs the reason, or it could not fail closed.
- A connection to `0.0.0.0` or `::` reaches this computer itself. Go's `net.Dial` says "the local system is assumed", and `internal/component/plugin/process/process.go` relies on it. So a check for loopback alone lets a listed prefix `0.0.0.0/0` open the hub's own SSH port, where the hub sees a loopback caller and accepts a stored hash (`isLocalTransport`).
- The stored key `meta/ssh/default` holds `host/port`. `resolveHostPort` answers a plain error for a value with no `/`. `validateStoreCredentials` in `internal/plugins/init/automatic.go` calls it malformed and proposes to create the store again. `daemonAddress` in `internal/component/config/storage/cli/cmd_backup.go` prints that it "is not host/port". `ListRemotes` in `internal/plugins/connect/main.go` lists only entries with a stored login, so it would not show it.
- `parseHostPort` in `internal/plugins/connect/main.go` fills in port 2222, and `SetDefault` and `RemoveCredentials` refuse a target with no stored login.
- `RealDialer` in `internal/core/network/network.go` looks a name up once and dials the answers. Its `CheckAddr` refuses one answer and goes on to the next, so alone it cannot refuse a command.
- `appliance config-push` connects to `device.address` with `ssh.port`, which is mandatory. It has no way to name a target. The same `device.address` is where `appliance push` sends an image over HTTPS.
- `ze-host`, the program that carries `ze appliance` on the build machine, is built with `HostTags` in `internal/le/build/compile/build.go`: `ze_core ze_setup`, and no feature gate. A gated SSH tunnel would be missing from it.
- `InterfaceAddrsInInstance` in `internal/core/network/connected_linux.go` lists the addresses of the default or of a named network instance. A failed read is an error, never an empty list. A named instance whose VRF device is absent, or does not carry Ze's mark, answers nil with no error.
- `Log.Record` in `internal/core/audit/audit.go` bounds only refused logins: 20 kept for each surface and minute, with the rest counted on the newest entry, in a file of their own. Every other action is written each time. A logged-in user who repeats a refused forward would push older records out of the log.
- A list of the type `address-member` refuses two kinds of group at commit, at reload and in `ze config validate`: a group filled from `url`, `dns` or `country`, whose members change without a commit, and a group filled from `dynamic` or `external`, whose members the firewall's packet path holds. A leaf accepts the first kind only when it declares one capability, and the second only when it declares another (`inspectGroupCapability` in `internal/component/policy/address_group.go`; `ReferenceContext` in `internal/component/config/yang/reference_context.go` holds both).
- `ze config edit` with a path takes the store of that path's folder. With no path it opens the default configuration of the default folder, by the same function that the local lookup uses (`resolve.DefaultConfig`). With `--config-file` that function answers a full path, and `internal/component/config/cli/cmd_edit.go` does not open that file. `selectConfig` looks for the full path among the names in the default folder's store. When the store holds other configurations it asks for one of them, and when it holds none it makes a new one. The editor then opens what was chosen, under the default folder.

**Behavior to preserve:**
- A target with no tunnel connects as today: same errors, same probe, same offline fallback.
- The target's login, host key check, authorization, session limits and audit.
- `ze connect` commands, their store keys, and the store.
- The hub refuses forwarding when nothing is configured.
- `appliance config-push` keeps its agent login, its host key check and its messages.
- Name server selection from the local `ze.conf`, with its present answers.

**Behavior to change:**
- `--remote`, `--host` and the saved default accept the name of a configured target.
- A saved default that is a name must be a configured target. It is never looked up in DNS.
- A target that names a tunnel is reached through that tunnel only.
- A typed address that is the address of a tunnelled target is refused, with the command that uses the name. A typed DNS name that resolves to such an address is refused too.
- When `ze.conf` exists and cannot be read, or its `connect` block does not parse or fails a check, only the daemon of this computer can be reached. The same holds when a file or folder that the operator named does not exist. Today only name resolution notices.
- A device of `ze appliance` may name a target, and config-push then uses the target's address, port, user and tunnel.
- Credentials are looked up after the target is known, and only for that target. `ze signal --host` no longer sends the default target's login to another machine.
- The bound on the handshake comes from a context that closes the connection, not from a deadline on it. The limits stay the same.
- The hub can forward, for named users to named addresses, and a commit that takes a permission away closes what it had permitted.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared SSH client | `internal/component/cli/sshclient/answer.go`, `dialDaemonContext` | Opens the connection of nearly every remote command | Extends: the TCP connect becomes the shared connection point, which asks the configuration for the tunnel first. The login above it stays. Its deadline becomes a context that closes the connection. |
| Credential lookup | `internal/component/cli/sshclient/client.go`, `readCredentials`, `resolveHostPort` | Host, port, user and password, each from the first source that has it | Extends: the target is found first, and every later lookup is for that target only |
| Reachability probe | `internal/component/cli/sshclient/client.go`, `ProbeDaemon` | A bare TCP connect, then close | Extends: uses the shared connection point. For a tunnelled target it opens nothing and answers "not probed", which no caller may read as "running". |
| Saved targets | `internal/plugins/connect/main.go` | Host, port, user and hash in the store; one default | Extends: `ze connect default` accepts the name of a configured target and stores the name with no port. `list` shows that default and its tunnel. `add` refuses such a name and gives `ze connect default <name>` as the fix, so no stored password can exist for it. `remove` clears a default stored as a name. The keys stay. |
| Readers of the saved default outside the client | `internal/plugins/init/automatic.go`, `validateStoreCredentials`; `internal/component/config/storage/cli/cmd_backup.go`, `daemonAddress` | Expect `host/port` | Extends: both accept a name. The first then asks for no stored login. The second is a hint about the daemon that holds the local store, so it says that the default is another machine. |
| One lookup, then a check of each answer | `internal/core/network/network.go`, `RealDialer`, `CheckAddr` | One lookup; refuses single answers | Extends: the shared connection point looks the name up through the same function, compares every answer, refuses the command when one is a tunnelled target's address, and gives the dialer the answers it checked. No second lookup happens. |
| Addresses of this router | `internal/core/network/connected_linux.go`, `InterfaceAddrsInInstance` | Lists the addresses of one network instance | Used as it is, for the default and each named instance. Its nil answer for a named instance refuses the open. |
| Device entry of an appliance | `internal/appliance/config.go`, `DeviceConfig` | `address` and `update-port` | Extends: one optional key, `ssh-target` |
| Reading one block of a file | `internal/component/config/first_pass.go`, `ReadFirstPassSubtree` | Reads one marked block strictly and skips the rest | Extends: `connect` is marked, and the client reads it this way. No second parser. |
| Words of a feature the build lacks | `internal/component/plugin/registry`, `GatedAddedNodeRequirements`; `config.KeywordHint` | A generated table, in every build, of the words gated modules add; the parser refuses such a word and names the build tag | Extends: the two readers of the operator's own file keep the word and skip its block. Every other door refuses it as today. |
| Refusal of a word that is wrong in one place | `internal/component/config/misplaced_block.go`, `MustRegisterMisplacedBlock` | A registered text for a word an operator may expect under a list | Extends: `gre`, `l2tp`, `ipip` and `vxlan` under `connect tunnel`. The registration may give its own sentence, made when the refusal is printed, because the fix names the technologies registered in this build. |
| Claims of configuration blocks | `internal/component/config/claims/allowlist.json` | A test and a doctor check refuse a block that nothing reads; an entry with a reason and an owner answers them | Extends: one entry for `connect` |
| Reload of SSH settings | `cmd/ze/hub/main_reload.go`, `mgmtChanged`; `cmd/ze/hub/listener_migrate.go`, `applySourceAccessPolicy` | Compiles the new source lists before anything is applied, installs them in the management step, and returns an undo | Extends: the forward permission takes the same path |
| Local `ze.conf` lookup | `internal/component/resolve/cli/offline_dns.go`, `readLocalConfigBytes` | Finds the operator's `ze.conf` for name servers | Extends: the same lookup also gives the shared part its configuration, with the reason when it cannot. No second search order. |
| Host key trust | `internal/component/cli/sshclient/host_keys.go` | `known_hosts` check, never enrolls | Extends: the same file for both hops, in a strict form with no exemption |
| Agent login | `internal/appliance/cmd_config_push.go`, `sshExecReal` | Logs in with keys held by the SSH agent | Extends: the agent part moves to the shared client; config-push and the SSH tunnel both use it |
| Vendored forward handler | `vendor/charm.land/ssh`, `DirectTCPIPHandler` | Connects with the host resolver, no source address, no bound, no audit | Does not apply: it states no source address and bounds nothing. Ze registers its own handler for the same channel type. |
| Explicit wrapping of a non-session entry | `internal/component/ssh/subsystem.go`, `RegisterSubsystem` | Gives a subsystem the panic boundary, session count and authorizer | Extends: the forward handler takes the same wrapping |
| Audit log | `internal/core/audit/audit.go`, `Recorder` | Session start, session end, refused login. Refused logins alone are bounded (`refused.go`). | Extends: three forward actions. A refused forward takes the bound of refused logins, with a budget and a count of its own, so that a flood of one never hides the other. |
| Source address grouping | `ze-types.yang`, grouping `source-address` | One mandatory statement of the local address for a configured server | Extends: the SSH tunnel uses it as it is. A target cannot: the grouping is mandatory, and a target behind a tunnel has no local address to state. A target's `source-address` has the same shared type (`source-address-value`), and a check requires it with no tunnel and refuses it with one. So `edge-01` in the example is valid. |
| Source address grouping of a service with listeners | `ze-types.yang`, grouping `listener-source-address` | The same, and it also takes `listener`, or `source-listener <name>`. Its owner checks that exactly one is stated. `environment mcp` uses it. | Extends: used by a hub forward, because the SSH server binds listeners |
| Policy address groups | `ze-policy-conf.yang`, typedef `address-member` | One type for every list of addresses to match | Extends: the `address` list of a hub forward uses it, so `address [ @edge-routers ]` works for a group that holds `cidr` or `none`. The leaf declares neither capability of the shared check, so it refuses a group filled from `url`, `dns` or `country`, whose members change without a commit, and one filled from `dynamic` or `external`, which the firewall's packet path holds. The refusal names the group and the fix. For the second kind the fix proposes a `dns`, `url` or `country` group today, which this leaf refuses too. It will propose only what the leaf accepts. |
| Feature gates | `feature-gates.txt` | Default-on features that a build can leave out | Extends: one gate for the SSH tunnel client. The hub side is inside `ze_ssh`. |
| Fleet command relay | `spec-fleet-9-device-command-relay` (closed 2026-12-31; documented in `docs/architecture/fleet-config.md` and `docs/guide/fleet-config.md`) | Hub sends a command over the device's managed session | Does not apply: there the hub asks for the operator. Here the operator has their own login on the target. |
| Port forward by the system's SSH | `docs/guide/operations.md`, the `ssh -N -L` example | Opens a listening port on the computer | Does not apply: every program on the computer can use that port |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/resolve.md` | Design decisions | primary page of `resolve/cli` | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | The gateway's name goes through the present lookup. A tunnelled target has no name to resolve. |
| `docs/architecture/resolve.md` | Design decisions | primary page of `resolve/cli` | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | The gateway's name and a typed DNS name use those servers. A saved target name uses none: it must be configured. |
| `docs/architecture/resolve.md` | Design decisions | primary page of `resolve/cli` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Tunnels and targets go in the same file, found by the same lookup. The row is about DNS; using it for tunnels is this design's reading, shown as C-1. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "The pipe wins: a command path names the subject and stops" | agrees | No command is added and no pipe changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "A pipe operation works on the answer of the command before it." | agrees | The typed line reaches the target unchanged, pipes included. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "reserve storage for its restart marker before it is needed" | agrees | No restart or restore is touched. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "a list holding a single object renders vertically as key-value rows" | agrees | The answer is printed as without a tunnel. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "are retired into `show bgp`" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "interface/IP migration are declarative through configuration editing" | agrees | No interface is created or changed. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "they change the machine's state directly, in place of the Unix commands" | agrees | This design changes no machine state. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "Each operational subject owns one rich, logically nested data tree." | agrees | No operational subject is added. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "are standard pipe commands across subjects" | agrees | No pipe changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "fits the terminal horizontally" | agrees | Rendering is unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | No answer shape changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "Uniform route payload shape and pipe lookup" | agrees | No route answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "The plugin declares it where it registers its pipe filters." | agrees | No default selector is added. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "names a view that command registers (one of its pipe operations or pipe aliases)" | agrees | No view is added. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "A word left over after a command's declared grammar" | agrees | The target's dispatcher judges the line, as for a direct login. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "You should have a default key for each limit for each command" | agrees | No key is added. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "judged by that type's check, the address-family registry lookup with no shorthand expansion" | agrees | No family key changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No spelling is replaced. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "whose name is the name of one of that command's child commands" | agrees | No view or child command is added. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "A configured object whose name is the word of a child command" | agrees | No command selects a target or a tunnel by one word. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | No RIB command changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "is pre-processing: it narrows the command's own data" | agrees | Narrowing stays on the target. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "The BGP peers are their own subject" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "an administratively disabled peer reads `disabled`" | agrees | No BGP answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | New configuration words, metric labels and doctor codes are lowercase words joined by hyphens or underscores. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "When you have a list of peers you index them by peer name" | agrees | No BGP key changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "we also want to be able to filter per the destination ip (ip)" | agrees | No BGP key changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "selects peers in remote AS 65001" | agrees | No BGP key changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "A remote address, list or address pattern belongs to `ip`." | agrees | No BGP key changes. |
| `docs/architecture/api/commands.md` | Design decisions | primary page of `plugins/skills` | "A named commit holds announcements through its own action" | agrees | No announcement path changes. |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `sshclient/answer.go` | "Every registered environment setting automatically exposes a matching GNU" | agrees | The target's user is the option, then `ze.ssh.username`, then the target's `user`. The target's password has a variable and no configuration leaf. The gateway password has no variable, because a variable would get an option on the command line. |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `sshclient/answer.go` | "Configuration settings remain in their own configuration blocks rather than being placed under" | agrees | Tunnels and targets are in `connect`, not in `environment`. The hub's `forward` extends the SSH server's block where it stands today. |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `sshclient/answer.go` | "When two overlapping environment keys are set for the same setting" | agrees | Same order as above: option, environment, configuration. No environment key is added, so none can overlap. |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `sshclient/answer.go` | "selects which configuration file Ze uses by default" | agrees | The lookup already honors it, so it selects the file that holds the tunnels too. |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `sshclient/answer.go` | "Syslog accepts hostnames as well as addresses" | agrees | Logging is unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `sshclient/answer.go` | "organized by output type" | agrees | Logging is unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `sshclient/answer.go` | "supports multiple syslog hosts" | agrees | Logging is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "we should use/store the hash of the yang we pre-compiled" | agrees | The new modules go through the generator. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Only YANG source is committed. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "The interactive CLI and config editor follow shell key conventions" | agrees | Ctrl-C ends a `-c` command as today. In a session the key goes to the target. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "MUST NOT exist in a binary that does not carry X" | agrees | Each technology's settings are in its own module, attached by `augment`, and gated with it. A build without the technology has no node for them, not even one whose use is refused: the client's reader only notes that the word stood there, from the generated table of gated words, so that it can name the missing feature. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD setting is touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Standardize all BFD clients on the BGP form" | agrees | No BFD setting is touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "offers adoption when it opens" | agrees | An editor session through a tunnel is the target's own session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "It does not check whether the earlier session's connection is still open" | agrees | Unchanged. Through a hub the origin is the hub's address, so two operators with one account behind one hub share an origin, as behind any gateway. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Adopting requires the `config set` permission" | agrees | The target's authorization is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | The rule is unchanged and uses the address the target sees. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "The config editor's session verbs are verb first" | agrees | No verb is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "The allow and deny source lists of a service are checked by the service itself" | agrees | The SSH server's source list applies before a login, so before any forward. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | WireGuard is child 2. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "is Ze's one named list of addresses and prefixes" | agrees | The `address` list of a hub forward is matched against a request, so it uses the shared type and takes `@group`. A target's `address` is where to connect, not a match. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A forward permits; it blocks nothing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "may stand alone in any address list and means nobody" | agrees | `address [ none ]` on a forward permits no target. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "A deny, drop or reject rule whose own address list is the literal" | agrees | A forward is not such a rule. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "it must be accepted" | agrees | A forward is not a blocking rule. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Every named definition a config references by `@name` lives under `policy`" | agrees | The forward names a policy group and defines none. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "An address group names each source of its members by the form of its entries" | agrees | Groups are used as they are. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "A list may name a defined empty group alongside other members." | agrees | The shared type applies the rule to the forward's list. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Keep `address-group` with `cidr`" | agrees | No group name changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "A nonempty group with no address of the table’s family is refused" | agrees | A forward has no family; both match. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "The longest matching prefix wins across service" | agrees | The SSH server's lists are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Equal-length matches on both service lists deny access." | agrees | The SSH server's lists are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "would lock out the committing session requires a confirmed commit" | agrees | A forward never ends on the hub, so removing one cannot lock out a session on that hub. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Startup is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec policy is touched here. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Members of a bracketed match list are alternatives (OR)." | agrees | A forward permits any listed address and any listed user; address, port and user must all match. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "accepts HTTP and HTTPS without a scheme warning" | agrees | Group sources are unchanged. The shared check refuses such a group on a forward, as on every list whose reader does not follow its changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Use the group-level `invert yes` modifier" | agrees | Group sources are unchanged. An open to an own address stays refused with an inverted group. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Empty or unavailable source data must never yield a universal match." | agrees | The shared reader decides membership; the forward adds no reading of its own, and takes no group whose data can be unavailable. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | Group sources are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "stay separate from unary `address-group`" | agrees | The forward uses address groups only. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Group sources are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "firewall rules match unary `policy address-group` definitions" | agrees | No firewall rule is touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "make sure we use import if we have to define the same yang in two places" | agrees | The source address, the port and the address list come from shared groupings and types. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Use `tcp-mss` for the fixed MSS" | agrees | Neither word is used here. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Every service that contacts a configured server states the source address of its packets" | agrees | The tunnel and a direct target each state `source-address`, an address or `auto`. The hub's forward states that or a listener (the row on `listener` below). Ze refuses each when nothing is stated. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "it is required where Ze initiates the connection" | agrees | It is set on each entry. A target behind a tunnel takes none, because Ze opens no socket to it. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Ze has no built-in server." | agrees | Ze connects to the gateway and target that are written, and to no other. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is child 3. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "Completion lists the well-known public DNS servers" | agrees | No public service is offered. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "to send from the listener's binding address without duplicating it" | agrees | The hub's forward is an outgoing connection of the SSH server, which has listeners, so it uses the shared `listener-source-address` grouping: an address, `auto`, `listener`, or `source-listener <name>`. The commit refuses none and two. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `sshclient/reach.go` | "stands with the earlier-configuration start path" | agrees | Startup is unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `sshclient/terminal.go` | "Every engine operation names the message it carries" | agrees | No engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `sshclient/terminal.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event path changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `sshclient/terminal.go` | "At boot, a plugin that only an optional dependency edge loads" | agrees | No plugin is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `sshclient/terminal.go` | "mints one internal, non-wire boolean grant" | agrees | No plugin grant changes. |
| `docs/architecture/cli/command-completion.md` | Design decisions | design page of `cli/client` | "Keep it refused as long as the tab completion offers the autocomplete for the family" | agrees | Completion values come from the target as today. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | SSH forwarding programs no data plane. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data plane is involved. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall setting is touched. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Every data-plane selector names the plane it programs" | agrees | No selector is added. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Within an export chain, explicit next-hop sets" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Explicit next-hop addresses in" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Every automatic filter-chain member Ze inserts" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | At start, a `forward` that cannot be served stays off, SSH serves the rest, and `ze doctor` reports it. A commit is refused. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "is superseded for the start: ze starts, that feature stays off" | agrees | No data plane is involved. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "hold for the additional services only" | agrees | No essential service is touched. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Each plugin registers its own implied entry in" | agrees | No plugin is added. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "ze keeps only the management plane running" | agrees | The SSH server stays the hub's own. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Keep existing plugin failure handling." | agrees | Unchanged. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "reaches the peers without the reactor lock `r.mu`" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "yes we should allow the best parallelism" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "I agree list of value is the right way" | agrees | The forward's `address` and `user` are lists the editor changes one member at a time. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Table-0 MPLS ingress pushes flow through" | agrees | No route is installed. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Profiles judge commands on the target as today. A forward is permitted by its own user list. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "A BGP prefix-list entry may name an address group" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | No BGP change. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "start it and traffic goes where it should not" | agrees | No policy route is touched. The same thought applies here: no silent direct connect. |
| `docs/architecture/core-design.md` | Design decisions | design page of `cli/client/main.go` | "reports it under `doctor-config-rescue`" | agrees | Startup is unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "No, it should be on the same line and say what was added" | agrees | No implied configuration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "Everything on the bus is a participant named by its configuration path." | agrees | The bus is not used. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "list written on a participant replaces the destinations its messages have by registration" | agrees | The bus is not used. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "list limits who may address a participant" | agrees | The bus is not used. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "A send and a receive allow-list of message names" | agrees | The bus is not used. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "compile into one filter per participant" | agrees | The bus is not used. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "The bus does not arbitrate between participants" | agrees | The bus is not used. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "One display shows every registered default beside what the operator wrote" | agrees | The bus is not used. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "Keep allowing plaintext gNMI on loopback" | agrees | A forward never reaches the hub's loopback, so it cannot open this listener to a remote user. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | A forward needs a completed login, and the target still asks for its own. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "You just decide if something goes to the rib or from the rib." | agrees | No route path changes. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "The rail is chosen per NLRI and per destination peer" | agrees | No route path changes. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "The dissemination role graph is compiled once per input generation" | agrees | No route path changes. |
| `docs/architecture/api/architecture.md` | Design decisions | design page of `ssh/idle_timeout_test.go` | "commits its recorded changes (delta against its starting configuration)" | agrees | No configuration session changes. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "The short form at the edge of the tree is a screen display only." | agrees | The shared printer shows the new blocks. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "A list the printer groups into one multi-entry block" | agrees | The new lists are ordinary named lists. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "A validation hint whose line is the line that opens a context" | agrees | The shared editor shows the hints. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "A deactivated list entry never shares its key with another entry" | agrees | The shared parser applies this to `tunnel`, `target` and `forward`. A target that names a deactivated tunnel fails; it does not connect directly. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "refuses a config name the folder's store holds as a stored config" | agrees | The operator edits `ze.conf` with the same command. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "holds `password` alone" | agrees | No BGP change. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "We should never allow a single peer within a peer group" | agrees | No BGP change. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `ssh/listener_open.go` | "A duplicate watchdog route" | agrees | No BGP change. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | anchored to `ssh/ssh.go` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | The hub's login is unchanged, so a user from such a server may be named on a `forward`. |
| `docs/architecture/storage-backends.md` | Design decisions | design page of `core/audit` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | No restore changes. |
| `docs/architecture/storage-backends.md` | Design decisions | design page of `core/audit` | "Hold affected BGP evaluations while the firewall switches" | agrees | No restore changes. |
| `docs/architecture/storage-backends.md` | Design decisions | design page of `core/audit` | "A backup never arms another router" | agrees | No marker or backup changes. |
| `docs/architecture/fleet-config.md` | Design decisions | design page of `core/audit` | "installs it on the running listener at that reload" | agrees | The managed listener is unchanged. |
| `docs/architecture/fleet-config.md` | Design decisions | design page of `core/audit` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | No fleet session or web view changes. |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to `appliance/cmd_init.go` | "We should be able to pass the model to the builder" | agrees | Only config-push's connection changes. |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to `appliance/cmd_init.go` | "The n100 model is the one board Thomas uses" | agrees | Only config-push's connection changes. |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to `appliance/cmd_init.go` | "The n100 model names `IGC` for its four network ports" | agrees | Only config-push's connection changes. |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to `appliance/cmd_init.go` | "we should be able to install whatever is provided to us" | agrees | Only config-push's connection changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | design page of `appliance/diskverify.go` | "run on a disk that already holds a finished Ze install, updates it" | agrees | No installer changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | design page of `appliance/diskverify.go` | "The ext4 format of the persistent partition carries metadata checksums" | agrees | No installer changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | design page of `appliance/diskverify.go` | "installs the A/B layout: a boot partition, two root slots" | agrees | No installer changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | design page of `appliance/diskverify.go` | "An installer never reformats the persistent partition without telling the operator first." | agrees | No installer changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | design page of `appliance/diskverify.go` | "The partition table of an appliance disk is grown in an order" | agrees | No installer changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | design page of `appliance/diskverify.go` | "is formatted at image build on the build host" | agrees | No image build changes. |
| `docs/architecture/appliance/docker-host.md` | Design decisions | design page of `appliance/dockerhost` | "The QEMU test guest carries Python and ExaBGP" | agrees | The guest image is unchanged. |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | design page of `appliance/kernelargs.go` | "it warns and still starts VPP" | agrees | VPP is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | primary page of `cmd/ze/hub` | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order." | agrees | The SSH server starts where it starts today and receives its forward permission with its other settings. No routing session is waited for. |
| `docs/architecture/hub-architecture.md` | Design decisions | primary page of `cmd/ze/hub` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | No routing start changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | primary page of `cmd/ze/hub` | "Start configured SSH without waiting for VPP firewall programming. Enforce service access rules from the first connection." | agrees | The permission is compiled before the server listens, so the first login meets it. A permission that cannot be compiled at start leaves forwarding off and SSH on. |
| `docs/architecture/hub-architecture.md` | Design decisions | primary page of `cmd/ze/hub` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | No routing start changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | primary page of `cmd/ze/hub` | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | On a commit the new permission is installed by the same management step that installs SSH listeners and source lists, so after interfaces and before routing. |
| `docs/architecture/hub-architecture.md` | Design decisions | primary page of `cmd/ze/hub` | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No BGP apply changes. |
| `docs/architecture/mcp/overview.md` | Design decisions | anchored to files of `cmd/ze/hub` | "MCP gives no access to a caller that did not log in." | agrees | MCP is unchanged. A forward never reaches the hub itself, so it opens no way to MCP on loopback. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | The looking glass is unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | The looking glass is unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | The looking glass is unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | The looking glass is unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "A browser that presents no credential to the web UI" | agrees | No web login changes. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No shared secret is added. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | The looking glass is unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to files of `cmd/ze/hub` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The looking glass is unchanged. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | design page of `config/compiled_out_root.go` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | That gate is unchanged. The SSH tunnel's gate depends on no other. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | design page of `config/compiled_out_root.go` | "Every shipped optional feature is default-on and compile-out-able" | agrees | The SSH tunnel has its own default-on line in `feature-gates.txt`. A build without it refuses only the targets that need it. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to files of `cmd/ze/hub` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No TLS listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to files of `cmd/ze/hub` | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | No TLS listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to files of `cmd/ze/hub` | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate is involved. A bad `forward` follows the same thought: off and reported at start, refused at reload. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to files of `cmd/ze/hub` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No TLS listener changes. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | design page of `config/cli` tests | "The token-position rule for operational commands stays unchanged." | agrees | No operational command is added. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | design page of `config/cli` tests | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No BGP path changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to files of `cmd/ze/hub` and `config` | "Replace `firewall domain-group` with an address group" | agrees | The forward uses `policy address-group` and defines no list of its own kind. |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to files of `cmd/ze/hub` and `config` | "Move the bounded change log for sourced address groups" | agrees | Group sources are unchanged. |
| `docs/architecture/config/system-update.md` | Design decisions | anchored to files of `cmd/ze/hub` and `config` | "A Ze release is named YY.WW.DR" | agrees | No release name changes. |
| `docs/architecture/config/system-update.md` | Design decisions | anchored to files of `cmd/ze/hub` and `config` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | No release name changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | design page of `cmd/ze/hub/register_fleet_ui.go` | "The proposed alarm defaults apply together." | agrees | No fleet alarm changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | design page of `cmd/ze/hub/register_fleet_ui.go` | "Thomas chose the following rule for Resource high at reconnect." | agrees | No fleet alarm changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | design page of `cmd/ze/hub/register_fleet_ui.go` | "When a critical alarm becomes visible again after its cause clears" | agrees | No fleet alarm changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | design page of `cmd/ze/hub/register_fleet_ui.go` | "Leave unstarted devices on their prior version" | agrees | No rollout changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | design page of `cmd/ze/hub/register_fleet_ui.go` | "Add the device Alarms tab" | agrees | No fleet page changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | design page of `cmd/ze/hub/register_fleet_ui.go` | "Do not build the fleet interface in ze by default" | agrees | The fleet interface is unchanged. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | anchored to `cmd/ze/hub/service_not_started.go` | "An enabled image server names the interfaces it listens on" | agrees | The image server is unchanged. The same thought holds here: nothing is forwarded that the hub's configuration does not name. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | anchored to `config/plugin_map.go` | "runs inside the daemon only, for now" | agrees | IPsec is child 3. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `config/claims/claims.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A remote command does not validate the file. It reads the `connect` block alone, which no external module can extend, so it starts no program. `ze config validate` is unchanged. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `config/claims/claims.go` | "runs as one VRF-aware process serving all network instances" | agrees | No routing plugin changes. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli/validate_corpus_test.go` | "checks only the kernel capabilities it actually requires" | agrees | The new scenario states that it needs none. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli/validate_corpus_test.go` | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | That scenario is unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli/validate_corpus_test.go` | "Repair the scoped VPN helper startup race in spec #4." | agrees | That scenario is unchanged. |
| `docs/architecture/appliance/self-update.md` | Design decisions | anchored to files of `config` | "The automatic update is for Linux only." | agrees | No update path changes. |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `config/loader.go` | "The BGP RIB resolves next hops against directly connected networks" | agrees | No route path changes. |
| `docs/architecture/fleet-alarms.md` | Design decisions | anchored to `config/loader_extract.go` | "After the configured offline grace period from declaration" | agrees | No fleet alarm changes. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | No BGP change. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No BGP change. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No BGP change. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "A peer's link scope is published by the watch fan-out" | agrees | No BGP change. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "A commit that removes an address BGP uses is refused." | agrees | No address is removed. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "The loss of its local address does not stop an established session." | agrees | No BGP change. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | design page of `config/rib_distance.go` | "The RIB code the reactor code are based on the same commit compile" | agrees | No address family changes. |
| `docs/features/interfaces.md` | Design decisions | design page of `plugins/init/automatic.go` | "claims every discovered device by default, including the ones another program owns" | agrees | Only the check of the stored SSH default changes in `ze init`. No device is discovered or claimed differently. |
| `docs/features/interfaces.md` | Design decisions | design page of `plugins/init/automatic.go` | "takes only an explicit answer: `yes`, `y`, `no` or `n`" | agrees | No question of `ze init` changes. |
| `docs/features/interfaces.md` | Design decisions | design page of `plugins/init/automatic.go` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | No interface is created or changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "An install of Ze that is not a package lives under /usr/local" | agrees | No install path changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "The launcher runs the latest installed version" | agrees | No launcher changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | No unit changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "Old versions are kept: installing a version removes no other." | agrees | No install or removal changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "The version commands take the spelling the CLI grammar requires" | agrees | No version command changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "There is no install.sh." | agrees | No release file changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "Ze does not require root to run." | agrees | The SSH tunnel needs no right of the administrator. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "A first-release version directory holds ze alone" | agrees | No install path changes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to `plugins/init/main.go` | "emits the root-privileged kernel-module loading pre-step" | agrees | No kernel module is loaded. |
| `docs/architecture/container/image-store.md` | Design decisions | anchored to `pkg/zefs/keys.go` | "warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | One description text of another key changes. No container storage is touched. |
| `docs/architecture/container/image-store.md` | Design decisions | anchored to `pkg/zefs/keys.go` | "For a container's writable layer near its cap, `ze doctor` proposes a larger cap first" | agrees | No container check changes. |
| `docs/architecture/le-tooling.md` | Design decisions | primary page of `internal/le` | "Publish development documentation under `release/master/`" | agrees | No page is published differently. |
| `docs/architecture/le-tooling.md` | Design decisions | primary page of `internal/le` | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | One feature card and one guide page are added. The setup steps are in the guide only. |
| `docs/architecture/le-tooling.md` | Design decisions | primary page of `internal/le` | "Validate rendered examples using the checkout's daemon" | agrees | The examples of the new pages pass the present site check. |
| `docs/architecture/le-tooling.md` | Design decisions | primary page of `internal/le` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | No hook changes. |
| `docs/architecture/le-tooling.md` | Design decisions | primary page of `internal/le` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `le` gets one more build tag to pass when it builds `ze-host`. It links nothing new. |
| `docs/architecture/le-tooling.md` | Design decisions | primary page of `internal/le` | "`le` hands the building of an appliance image to `ze-host`." | agrees | The tunnel is linked into `ze-host`, which connects to the device. `le` connects to none. |

## Data Flow (MANDATORY)

### Entry Point
- The operator's command line: `--remote`, `--host`, or the saved default target.
- The `connect` block in the operator's `ze.conf`.
- On the hub: a `direct-tcpip` channel request on a logged-in SSH connection.

### Transformation Path
Every command follows one order: target, credentials, tunnel, host key, login.
No step uses anything found for another target.

1. **Target.** The command gives the shared client what the operator typed: a host or a name, and a port only when one was typed. With nothing typed the client takes the `ze.ssh.host` and `ze.ssh.port` pair, then the saved default, then `127.0.0.1:2222`. Host and port come from one source together: a port saved for one target never completes a host typed for another. A host with no port gets 2222.
2. The client reads the `connect` block of the local `ze.conf` and compares. A configured name takes the target's address and port. An address, in any spelling and with any port, that is the address of a tunnelled target is refused. A saved default with no port is a target's name: when it is not configured, the command is refused. Any other host is a direct target, as today. A typed or saved DNS name is looked up once, at step 4, and the command is refused when any answer is a tunnelled target's address. Only the addresses of that one answer are dialled.
3. **Credentials.** The user, then the password, for this target only (see "Decisions"). Every question to the operator, for the target and for the gateway, is asked here, before the first connection. The result is one credentials value that carries the target, its tunnel and whether questions are allowed. No caller changes its host afterwards.
4. **Tunnel.** No tunnel: a direct connect, as today. A tunnel: the shared part finds the registered technology and gives it the tunnel's configuration, the target's address and port, and the caller's context. It gets back one connection, or an error of a fixed kind.
5. SSH technology: connect to the gateway, check its host key strictly, log in with the one configured method, then ask it to open the target's address and port. The result is that one channel. No port listens.
6. **Host key, then login.** The target's handshake, strict host key check and login run over that connection.
7. Closing the target's SSH connection closes the channel and the gateway login. The tunnel has no other owner and no other life.

**How long each step may take.** Each step runs under a context that ends with
the caller's context or at the step's own limit. A caller with no limit of its
own is bounded by the step's. When the context ends, the shared part closes the
connection, and that ends the read that was waiting. It sets no deadline on a
connection. The error says which end did not answer, and is never reported as a
refused login.

| Step | Limit |
|------|-------|
| Find and connect to the gateway, or to a direct target | 10 seconds, as today |
| Gateway handshake and login | `ze.ssh.handshake.timeout`, 10 seconds by default |
| Gateway opens the target | 10 seconds. A Ze hub gives up after 5, so its answer arrives first. |
| Target handshake and login | `ze.ssh.handshake.timeout`, 10 seconds by default |

On the hub:
1. The login is complete, with its user and the result of the check that admitted it. A login whose check cannot be found opens no forward.
2. The forward handler parses the requested address and port. It refuses a name, an address with a zone, and a port outside 1 to 65535. An IPv4 address inside IPv6 (`::ffff:10.0.0.1`) becomes the IPv4 address, and every later step uses that form.
3. It refuses an address that can mean the hub or nobody: unspecified (`::` and all of `0.0.0.0/8`), loopback, multicast, link-local, and `255.255.255.255`. No list is read for this, so no list can permit it.
4. It looks for a `forward` entry whose addresses and port match and that names this user.
5. It refuses one of the hub's own addresses (below).
6. It counts the forward for the user and for the hub, and connects from the stated source address within five seconds.
7. **Before the first byte passes**, it reads both ends of the socket it opened. The far end must pass steps 3 and 5 again, with the hub's addresses read again. The near end must not be a loopback address, and must not be the same address as the far end. Else it closes the connection and refuses the open.
8. **It reads the permission again**, because the connect can take five seconds and a commit can be accepted in that time. Address, port and user must pass the permission that now applies, and a local user must still exist. Else it closes the connection and refuses the open with code 1. This check and the entry of the forward in the list of open forwards are one step, under the lock that the acceptance of a commit takes. So a commit finds the forward in the list, or the forward finds the new permission. Then the hub accepts the channel, writes the audit record, and copies bytes both ways. The end of data in one direction is passed on as the end of data in that direction only, after every byte before it.
9. It closes when both directions have ended, on an error, on the idle limit, on the time limit, or when a commit removes the permission. The end of the user's sessions does not close it. It writes the closing audit record.

**The hub's own addresses** are every address held by any interface of the
router, in the default and in every named network instance. The hub reads them
at each open. When it cannot read them, it refuses the open.

The named instances are those of the running configuration. For one whose VRF
device is absent, or is not Ze's own, `InterfaceAddrsInInstance` answers nil and
no error. The hub takes that nil as a list it could not read: it refuses the
open with code 1, and the audit record names the instance. A list that is empty
and not nil is an instance with no address, and refuses nothing.

**Why no hub service can take a forward for a local caller.** The hub decides
that a caller is local by the address the connection comes from. For a forward,
that is the near end of step 7, which is never loopback. A `forward` whose
`source-address` is loopback is refused at commit.

**A commit that changes the permission.** The hub compiles the new permission,
with its address groups resolved, before anything is applied. A permission that
cannot be compiled refuses the commit.

1. The hub compares the compiled permissions, old and new, so an edit of an address group counts as a change. A change of the local accounts counts too, although it changes no permission: it runs step 4.
2. The management step that installs SSH source lists installs the new permission. Until the commit is accepted, an open must pass both the old and the new one, and nothing is closed.
3. When a later step of the commit fails, the old permission returns. No forward was lost.
4. When the commit is accepted, the new permission stands alone. The server checks each open forward against it: address, port, user, and that a local user still exists. It closes the ones that no longer pass within one second, and audits the reason. A forward that is still connecting is not open yet: the hub's step 8 checks it against the new permission.

At start the permission is part of the server's first settings. One that cannot
be compiled then leaves forwarding off, SSH serves, and `ze doctor` says why.

### Decisions

| Question | Decision |
|----------|----------|
| Where the tunnel is declared | A top-level `connect` block in the operator's standard `ze.conf`. The forms compared are under "Alternatives set aside". Shown to Thomas as C-1. |
| How a technology is chosen | The `tunnel` entry holds exactly one technology container. The configuration refuses none and two. There is no default and no order. |
| Names | A tunnelled target's `address` is an address, never a name: a name would have to be resolved somewhere, and a local query would show the target outside the tunnel. The gateway's own address may be a name, resolved by Ze's configured servers. |
| How a target is chosen | By its name only. An address that belongs to a tunnelled target is refused, and the fix is the same command with the name. It is never dialled directly. The comparison is of parsed addresses, whatever the port, because the machine is the same one. |
| What a name may be | Letters, digits, dots, hyphens and underscores. A word that parses as an address, and `localhost`, are refused, so a target can never take over a command meant for this computer. |
| A port typed with a target's name | Refused, in every form (`edge-01:2222`, `--host edge-01 --port 22`, both variables): the target has its own port. The fix is the command without the port. `--port` alone goes with the default target, and is refused in the same way when that default is a name. |
| Loopback and unspecified addresses | Refused by the configuration as the address of a target or a gateway, and `localhost` with them. A gateway name that resolves to one is refused when it is dialled, before a connection opens. |
| Two targets with one address and port | Refused by the configuration. `known_hosts` names a machine by address and port, so each of the two machines would be accepted in place of the other. |
| One machine, tunnelled and direct | Refused by the configuration: a target with no tunnel, or a gateway, at the address of a tunnelled target, whatever the port. A gateway name, or the name of a direct target, that resolves to such an address is refused when it is dialled. |
| A saved default with no port | It is the name of a target, and only that. It must be configured in the file that was read. If not, or if the folder has no `ze.conf`, the command is refused. The message names the target, the file or the places searched, and the fix. It is never looked up as a DNS name, because the name was saved for a machine that a tunnel reached. |
| A saved default with a port | It is a host with the login stored for it, as today. When its host is a configured target's name it is refused like a typed port with a name, and when it is a tunnelled target's address it is refused like a typed address. The fix is `ze connect default <name>`. |
| A typed name that is not configured | A DNS name, as today. When it does not resolve, the message also says that no target has this name and prints the file that was read, or the places searched. |
| A DNS name that resolves to a tunnelled target's address | The command is refused, with the target's name in the fix. One lookup serves the comparison and the connection, so the answer cannot change between them. Every answer is compared, and one match refuses the command, because Ze would go on to that very address if another answer failed. |
| `ze.conf` that cannot be read | Only the daemon of this computer can be reached: `localhost`, a loopback or unspecified address, or an address held by an interface of this computer, by direct connection. Every other target is refused with the file, the line or permission, and the fix. No name is looked up. "Cannot be read" means one of three things. The file, or the store that holds it, exists and cannot be opened. Its `connect` block does not parse. A check inside `connect` fails: then no target of the block is used, because a wrong line can be the one that names the tunnel. A tunnel technology missing from the build is not such a failure (below). An error in another block, or a block of an external program, does not matter, because only `connect` is read. |
| A file or folder that the operator named and that does not exist | The same as a file that cannot be read. `--config-file`, `ZE_CONFIG_FILE`, `--config-dir` and `ZE_CONFIG_DIR` say which file holds the tunnels, so a wrong path must not mean "no tunnels". A folder that exists and holds no configuration means that no tunnel is configured. So does the default folder when it does not exist. |
| Which file, for each command | One lookup answers it for every command. A named file (`--config-file` or its variable) comes first. Else the folder decides, and the file is the default configuration of that folder. The folder is the one of the path given to the command (`ze config edit <path>`, the path of a store command), else `--config-dir`, else the default. The saved default and the stored logins come from that same folder. With a named file they come from the folder as today, and a saved name must then be in the named file. |
| `ze config edit` and the client's file | With no path, the editor opens the default configuration of the folder, the one the client reads. With `--config-file` and no path, it does what `ze config edit` does with that file as its path: it opens the file the client reads, from the store of that file's folder, and asks for no other. With a path to another configuration of the same folder, the editor's own connection still follows the folder's default configuration: the edited file describes a daemon, and the default one describes how this operator connects. A `connect` block in such a file is used only by a command that names the file with `--config-file`. A folder that holds a loose `ze.conf` and no stored one is read by the client, as for name servers today, and is edited with `ze config edit -f ze.conf`, because the decision of 2026-12-08 gives loose files to `-f`. Every message about targets prints the file that was read. |
| Repairing a broken `connect` block | `ze config edit` reaches this computer's daemon, or starts its temporary one, when nothing remote is saved. `ze config edit -f <path>` needs no daemon at all, and corrects a loose file in every case. |
| An account that cannot read the configuration folder | Ze cannot tell which targets need a tunnel, so remote targets are refused. The fix is a folder of the operator's own: `--config-dir <folder>`, or `ZE_CONFIG_DIR` for every command. An empty folder is enough when the operator has no tunnel. Their stored logins are then in that folder too. |
| A daemon that loads the same `ze.conf` | Checks the block and does nothing with it. The block has one entry in the claims list, `connect`, with that reason and the shared part's reader as its owner, so neither the claims test nor the doctor check of unread blocks reports it. |
| A build without the technology a tunnel names | It has no schema for that technology's settings. The client's reader finds the word in the generated table of words that gated modules add, keeps the word, and skips its block. A target that uses the tunnel is refused with the missing feature named; every other target works. The reader of the name servers parses the whole file today, so this one word would leave it with no servers. Its parse gets the same tolerance, for words of that table under `connect tunnel` only, so a target given by a DNS name still resolves. A word in no table is a mistake and is refused. The editor, `ze config validate`, a commit and a daemon refuse the block and name the build tag, as they do for every missing feature. |
| Lifetime | The tunnel belongs to one SSH connection to the target. `-c` opens one connection, so one tunnel. An interactive session, an editor or a monitor holds its one tunnel while it runs. |
| The extra `show version` login before `-c` | Not sent to a tunnelled target: one command, one tunnel. |
| Keepalive | None added. Both servers apply their own idle limit, as today. |
| Ctrl-C and a killed process | The tunnel lives in the process. When the process ends, the system closes the socket, and the gateway closes the channel. Nothing is on disk, and there is nothing to clean. |
| Failure | An error kind that ends the command. It runs no name lookup, no probe, no offline fallback, no other tunnel and no direct connect. |
| Gateway login | `login agent` or `login password`. Only the configured one is tried. The agent is never forwarded. |
| Gateway password | A terminal prompt that names the gateway, and nothing else. A script uses `login agent`. An environment variable would get a command-line option automatically, and a password must not be there. |
| Target user | `--user`, then `ze.ssh.username`, then the target's `user`. A configured target needs no stored user. For a target that is not configured, the last step is the user stored for that same address, as today. With none, the command ends and names the three ways. |
| Target password | `ze.ssh.password`, then a prompt that names the target. The configuration has no password leaf. The value goes to the command's one target and never to a gateway. Every variable gets an option today, this one too (`--ssh-password`), and Ze warns when a secret is given that way. This spec does not change that option, and no message or page of it proposes it. |
| Stored password | A stored hash is read only for the exact host and port it was stored for, and only for its own user. It is never sent to a configured target, whose server would refuse it. A host named by an option or a variable never receives what was stored for the default target. |
| Gateway user | The tunnel's `user` and nothing else: `--user` and `ze.ssh.username` name the user of the target |
| When a question may be asked | The credentials value says so, and the connection point obeys it for the gateway too. A caller that loads credentials without a prompt gets a value that forbids questions. Its zero value also forbids them. With questions forbidden, a tunnel with `login password` opens nothing, not even a TCP connection, and answers an error of its own kind. |
| Host keys | Both hops checked against `known_hosts`. For a gateway, and for a target behind a tunnel, neither `ze.ssh.insecure` nor the loopback exemption applies. |
| Algorithms | The vendored library's default sets. No setting enables the ones it marks insecure. |
| Tab completion | Runs through the tunnel only when no question to the operator is needed. Else it offers nothing. |
| `ze status` through a tunnel | Opens the tunnel, runs the target's key exchange, checks its host key, and closes. It sends the target no user and no password. It says "running" only when the target presented its known key. When the tunnel fails it says that it cannot tell, prints the tunnel's error, and exits with status 1. A direct target is probed as today. |
| `ze signal` | Logs in and sends its command, with no probe, as today. Through a tunnel the same login runs. A failure of the tunnel is a failure to send, so it keeps today's exit status for that, 4, where `ze cli` and `ze status` exit with 1. |
| Probe of a tunnelled target | Opens nothing and answers "not probed: reached through tunnel hub". This is not success. A caller that only wanted a better error goes on to the login. |
| Editor's temporary daemon | Started only when the target is the daemon of this computer. Its address must be a loopback address, and it receives the credentials of that same daemon. For any other target nothing is started: the login decides. |
| Addresses a hub forward permits | A list of the shared policy type: addresses, prefixes or `@group`. The hub itself is refused whatever the list says, `0.0.0.0/0` and `::/0` included: see the hub's steps 3, 5 and 7. The list `[ none ]` permits nobody. |
| Groups that change by themselves | Refused at commit: a group filled from `url`, `dns`, `country`, `dynamic` or `external`. The first three change without a commit, and the firewall's packet path holds the members of the last two. The shared group reader (`inspectGroupCapability` in `internal/component/policy/address_group.go`) accepts each kind only for a leaf that declares its capability, and the forward's leaf declares neither. Following them would let a web page or a DNS answer open a way into the fleet. |
| `ze connect add <configured name>` | Refused, with `ze connect default <name>` as the fix. The address of a tunnelled target is refused too. A login stored for either could never be used. |
| `ze connect default <configured name>` | Stores the name alone. It needs no stored login. `--port` with it is refused. A word that is neither a configured target nor a host with a stored login is refused, and the message names the file that was read. |
| `ze connect remove <name>` | Clears a default stored as that name, also when the target is no longer in `ze.conf`, and removes a login stored for that host. It exits with status 0 when it did either, and with 1 when it found neither. It needs no readable `ze.conf`. |
| `ze connect list` | Shows a default stored as a name, with its tunnel, and says so when that name is not configured or when `ze.conf` could not be read |
| `appliance config-push` and tunnels | One optional key in the device entry of the appliance's configuration, `ssh-target`, beside `address`. It names a target of the operator's `ze.conf`. With it, address, port, user and tunnel come from the target. `ssh.port` stays mandatory and `device.address` stays the HTTPS address of `appliance push`; config-push uses neither. The user is `ze.ssh.username`, then the target's `user`; `credentials.username` is not used, and with none the push is refused. The login stays the agent's. The name must be configured: it is never a DNS name, and a port in it is refused. Without `ssh-target`, config-push works as today, and the address of a tunnelled target, or a DNS name that resolves to one, is refused with `ssh-target` as the fix. |
| `config-push --all`, and a new appliance | `--all` takes the devices with `ssh-target` or `address`; `push --all` still takes those with `address`. A device with neither is refused, and the message names both keys. The batch file of `appliance init` accepts `device.ssh-target` beside `device.address`. |
| The gate and `ze-host` | The SSH technology's gate is `ze_connect_ssh`. `ze-host` is built with it, so config-push can use a tunnel. |
| How many forwards | `environment ssh forward-limit` holds two limits. `max-connections-per-user` (default 8) counts one user's open forwards over all of that user's logins. `max-connections` (default 64) counts every open forward of the hub. Both count over all `forward` entries. The session limit of the SSH server stays separate. |
| How long a forward lives | `max-time` on each `forward` entry. The idle limit is the SSH server's own. When `ze.ssh.idle-timeout` is 0 there is no idle limit, and `max-time` still ends the forward. |
| Handlers of the hub's SSH server | Setting the vendored server's table of channel handlers replaces its default table. Ze gives it both `session`, unchanged, and `direct-tcpip`. The forward handler is always present, so a request to a hub with no `forward` is refused and audited. |
| Audit of refused forwards | At most 20 for each minute, and the rest are counted on the newest one, as for refused logins. The budget and the count are the forwards' own, so a flood of refused forwards never hides a refused login, and neither one displaces the record of who changed what. |

### Reason codes a refused forward sends

RFC 4254 section 5.1 lets a server refuse a channel with a reason code. Ze's
client tells the cases apart by this code and by nothing else, so each refusal
of the hub has one code.

| Code (RFC 4254 section 5.1) | The hub sends it when | What Ze's client says |
|-----------------------------|-----------------------|-----------------------|
| 1, `SSH_OPEN_ADMINISTRATIVELY_PROHIBITED` | No entry permits this user, address and port. The request holds a name, a malformed address or a bad port. The address is of a refused kind or the hub's own, before or after the connect. The hub's own addresses, or the login's check, cannot be read. Forwarding is off. | "is up, and does not let operator open 10.0.0.7:2222" |
| 2, `SSH_OPEN_CONNECT_FAILED` | The target refused the connection, did not answer in five seconds, or has no route. The entry's `listener` has no listener of the target's family. | "is up, and 10.0.0.7:2222 refused the connection or did not answer" |
| 3, `SSH_OPEN_UNKNOWN_CHANNEL_TYPE` | A Ze hub never sends it for a forward. The library sends it for a channel type that the server does not know, so another server with forwarding compiled out can send it. | "is up, and hub.example.net does not forward connections" |
| 4, `SSH_OPEN_RESOURCE_SHORTAGE` | The user's limit or the hub's limit of open forwards is reached | "is up, and has reached its limit of open forwards" |
| Any other | Another server's own code | "is up, and refused with reason code N" |

The hub's text for code 1 is always "not permitted", so that a user cannot
learn from it which addresses the hub holds. The audit record holds the exact
reason. Ze's client does not print the text a gateway sends, because a hostile
gateway chooses it.

### What a technology provides to register

A technology registers from its own package's `init()` with its name, its
configuration container, the operating systems and rights it needs, and one
function that turns a tunnel's configuration and a target address into one
connection. The shared part, the commands and the shape of the `connect` block
do not change when one is added.

The connection may refuse deadlines, because the shared part sets none. The
context it is given bounds the opening. Closing the connection must end every
read and write that waits on it, and must return without waiting for the far
end. The SSH technology therefore closes the gateway's TCP connection first and
the channel after it. A technology that would ask the operator a question must
refuse when the context says that questions are forbidden.

It must pass the shared conformance tests, which each technology's package runs
against its own real far end:

| It must prove | Test asserts |
|---------------|--------------|
| It encrypts and authenticates both ends | A far end with another key is refused, and the target's address and data do not appear on the outer connection |
| It carries only the command's connection | A second process does not reach the target; the far end cannot open anything toward the computer |
| Closing it frees whoever waits | With a far end that stopped answering, a waiting read ends and the close returns, each within one second |
| It lives only as long as the command | Its sockets, and any system object it made, are gone when the connection closes or the process is killed |
| It falls back to nothing | Every failure is an error of a fixed kind, and the shared part received no connection |
| It leaves the computer as it was | Interfaces, routes, DNS settings and listening ports are the same before, during and after, as seen by other programs |

### Errors

The first line of each message names the target and the tunnel. The last line is the fix.

| Condition | Problem line | Fix line |
|-----------|--------------|----------|
| Gateway does not answer | tunnel hub: hub.example.net:2222 did not answer in 10s | check the address under `connect tunnel hub`, and that the network lets this computer reach it |
| Gateway accepts the connection and then goes silent | tunnel hub: hub.example.net:2222 accepted the connection, and did not finish the login in 10s | check that the address is an SSH server; `ze.ssh.handshake.timeout` gives a slow one more time |
| Gateway goes silent after the login | tunnel hub: is up, and hub.example.net:2222 did not answer the request for 10.0.0.7:2222 in 10s | try again; when it stays, check the gateway |
| Target goes silent | edge-01: 10.0.0.7:2222 accepted the connection, and did not finish the login in 10s; the tunnel worked | check the target's SSH server; `ze.ssh.handshake.timeout` gives a slow one more time |
| Address of a tunnelled target typed | 10.0.0.7 is the address of target edge-01, which is reached through tunnel hub | `ze cli --remote edge-01 -c "show version"`, the operator's own command with the name |
| DNS name of a tunnelled target typed | router1.example.net resolves to 10.0.0.7, the address of target edge-01, which is reached through tunnel hub | the operator's own command with `edge-01` |
| Port typed with a name | edge-01 has its port in ze.conf, so a port cannot be given | the operator's own command without the port |
| Port saved with a name | the saved default is edge-01 with port 2222, and edge-01 has its port in ze.conf | `ze connect default edge-01` |
| Saved name not configured | the saved default is target edge-01, and /etc/ze/ze.conf has no such target | add `connect target edge-01` to that file, or clear the default with `ze connect remove edge-01` |
| Saved name, and no `ze.conf` | the saved default is target edge-01, and /etc/ze holds no ze.conf | name the file that has it with `--config-file`, or clear the default with `ze connect remove edge-01` |
| Typed name neither configured nor resolved | edge-02 is no target in /etc/ze/ze.conf, and no name server knows it | correct the name, or add `connect target edge-02` to that file |
| Named file or folder missing | cannot tell whether edge-01 needs a tunnel: /home/op/ze.conf, given with `--config-file`, does not exist | correct the path |
| Folder not readable | cannot tell whether edge-01 needs a tunnel: /etc/ze cannot be read by this account | `ze --config-dir <folder> cli --remote edge-01 -c "show version"`, with a folder this account can read |
| Device address is a tunnelled target's | device lab-1: 10.0.0.7 is the address of target edge-01, which is reached through tunnel hub | set `"ssh-target": "edge-01"` in the `device` entry of lab-1 |
| Device target not configured | device lab-1: `ssh-target` names edge-01, and /etc/ze/ze.conf has no such target | add `connect target edge-01` to that file, or correct `ssh-target` |
| Stored login for a target | edge-01 is a target in /etc/ze/ze.conf, so no login is stored for it | `ze connect default edge-01` |
| Gateway name resolves to this computer | tunnel hub: hub.example.net resolves to 127.0.0.1, this computer | correct the name's address, or the address under `connect tunnel hub` |
| Question forbidden | tunnel hub: login password would have to ask, and this command must not ask | set `login agent` |
| Gateway host key unknown | tunnel hub: hub.example.net:2222 has no key in the known_hosts file | get the key from the machine's owner and add it to the named file |
| Gateway host key changed | tunnel hub: hub.example.net:2222 presented a key that differs from line N of the known_hosts file | find out why the key changed before you replace the line |
| Gateway refuses the login | tunnel hub: hub.example.net:2222 refused the login of operator | for `agent`: `ssh-add -l` lists the keys offered |
| No agent | tunnel hub: login agent needs an SSH agent, and SSH_AUTH_SOCK names none | start the agent, or set `login password` |
| Gateway password needed and no terminal | tunnel hub: login password needs a terminal to ask on | set `login agent` for a script |
| Gateway does not permit it | tunnel hub: is up, and does not let operator open 10.0.0.7:2222 | on a Ze hub, `environment ssh forward` must name this address, port and user |
| Tunnel up, target does not accept | tunnel hub: is up, and 10.0.0.7:2222 refused the connection or did not answer | check the target's SSH server from the hub |
| Gateway does not forward at all | tunnel hub: is up, and hub.example.net does not forward connections | turn forwarding on there, or use another gateway |
| Gateway's limit reached | tunnel hub: is up, and has reached its limit of open forwards | close another session through this hub, or raise `environment ssh forward-limit` on a Ze hub |
| Gateway refuses for another reason | tunnel hub: is up, and refused with reason code N | look for the refusal in the gateway's own log |
| Target host key unknown or changed | edge-01: as for the gateway, naming 10.0.0.7:2222 | as for the gateway |
| Target refuses the login | edge-01: refused the login of operator; the tunnel worked | use a user that edge-01 declares |
| `ze.conf` unreadable | cannot tell whether edge-01 needs a tunnel: ze.conf could not be read, with the path, and the line or the permission | correct the line, or make the file readable |
| Technology not in this build | tunnel hub: this Ze was built without the ssh tunnel | use a build that has it; Ze does not connect without the tunnel |

A wrong clock does not affect the SSH tunnel. The WireGuard child has its own rows for the clock.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Computer ↔ gateway | SSH login, one `direct-tcpip` channel | No |
| Gateway ↔ target | TCP connection that carries the inner SSH bytes | No |
| Command ↔ shared client | Host and port in, one SSH connection out | No |
| Shared part ↔ technology | Registered function | No |

### Changed-Wire Census

**Search evidence:** searched `cmd`, `internal`, `pkg` and `vendor/charm.land/ssh` for `direct-tcpip`, `NewClientConn`, `ssh.Dial`, `ChannelHandlers`, `RealDialer` and `sshclient` callers. Positive control: `internal/component/cli/sshclient/answer.go` is the one product caller of `NewClientConn` besides `internal/appliance/cmd_config_push.go`; the others are under `internal/test` and `internal/le`. The channel type is RFC 4254's; its bytes are written and read by the vendored libraries.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| SSH `direct-tcpip` channel open | writer | `vendor/golang.org/x/crypto/ssh`, `Client.DialContext`, called by the new SSH technology | No product code calls it today | New use, standard bytes |
| SSH `direct-tcpip` channel open | writer | OpenSSH `ssh -L` and `ssh -J` to a Ze hub (outside the repository) | Refused today as an unsupported channel type | Works for a permitted user and address; refused otherwise |
| SSH `direct-tcpip` channel open | reader | `internal/component/ssh`, the new forward handler | `vendor/charm.land/ssh/server.go` registers only `session` | New reader; refuses when nothing is configured |
| SSH `direct-tcpip` channel open | reader | OpenSSH or another SSH server as gateway (outside the repository) | Standard request | No change on that side |
| `connect` configuration | writer | The operator, or the Ze editor on their `ze.conf` | No top-level `connect` container exists in any YANG file | New; absent in every existing file |
| `connect` configuration | reader | The shared part, through the lookup of `internal/component/resolve/cli/offline_dns.go` | The lookup reads the file for name servers today | Extended reader. A daemon that loads the same file validates it and acts on none of it. |
| Store key `meta/ssh/default` | writer | `internal/plugins/connect/main.go`, `SetDefault`, `RemoveCredentials` | Writes and clears `host/port` | Also writes and clears a target's name with no port |
| Store key `meta/ssh/default` | writer | `internal/plugins/init/main.go`, `internal/plugins/init/automatic.go`, `internal/plugins/imageserver/handler.go`, `internal/appliance/cmd_assemble.go` | Each writes `host/port` for a daemon's own store | Unchanged: none of them knows a target |
| Store key `meta/ssh/default` | reader | `internal/component/cli/sshclient/client.go`, `resolveHostPort` | Refuses a value with no `/` | Reads a value with no `/` as a target's name |
| Store key `meta/ssh/default` | reader | `internal/plugins/init/automatic.go`, `validateStoreCredentials` | Calls a value with no `/` malformed | Accepts it, and then checks the local administrator's login only |
| Store key `meta/ssh/default` | reader | `internal/component/config/storage/cli/cmd_backup.go`, `daemonAddress`, which `cmd_restore.go` calls too for the same hint | Prints that it is not host/port | Prints that the saved default is target edge-01, so the store does not name its daemon's address |
| Store key `meta/ssh/default` | reader | `internal/plugins/connect/main.go`, `ListRemotes` | Marks the entry with that host and port | Also shows a name, which has no entry |
| `device.ssh-target` in an appliance's `config.json` | writer | The operator; `internal/appliance/cmd_init.go` from the batch file | New optional key beside `address` | Absent in every existing file; its absence keeps today's behavior |
| `device.ssh-target` in an appliance's `config.json` | reader | `internal/appliance/cmd_config_push.go`, `configPushOne`, `configPushAll` | Read `device.address` and `ssh.port` today | New reader. `internal/appliance/cmd_push.go` reads `device.address` as today. |

### Integration Points
- `dialDaemonContext` and `ProbeDaemon` - call the shared connection point.
- `DaemonAddress` and `DaemonAddressOf` - replaced by functions that answer the target (name, address, port, tunnel) in place of a bare host and port. The two old functions keep their signatures until package 5 moves their last caller and deletes them. Until then they answer an error for a target with a tunnel and for a name that is saved but not configured, so a caller that has not moved yet never connects directly.
- `readCredentials` - takes that target and answers credentials for it alone.
- `internal/component/ssh` server construction - gives the server its two channel handlers and its first forward permission.
- `cmd/ze/hub` reload - compiles, installs, takes back and accepts a forward permission.

### Every command that connects to a remote Ze

`gopls references` over the client's dial, probe and credential functions
(2026-12-27) gave the product callers below, and no other. Host key and login
are the same for all of them: strict for a tunnelled target, today's check for
a direct one, then the login of the credentials value.

| Command or caller | Function it calls | Target | Credentials | Tunnel | Changed |
|-------------------|-------------------|--------|-------------|--------|---------|
| `ze cli`, `ze cli -c`, `ze show ...` and the other direct verbs (`internal/component/cli/client/main.go`) | `LoadCredentialsWithFlags`, `LoadCredentialsForRemote`, `ExecCommand`, `ExecCommandStream`, `StreamPresentedCommand`, `ExecInteractiveCommand`, `RunInteractiveWithAI` | `--remote`, else the client's order | For that target, may ask | From the credentials value | Yes: a missing port stays missing; no DNS lookup, extra login, probe or fallback for a tunnelled target |
| `ze cli` after a failed command (`daemon_unanswered.go`) | `UnreachedWithoutCredentials`, `ProbeDaemon` | The same one | None | None: a tunnel error ended the command before this step | Yes |
| Tab completion (`internal/plugins/completion/peers.go`) | `LoadCredentialsNoPrompt`, `ExecCommandRaw` | The client's order | For that target, may not ask | From the credentials value, which forbids questions | No edit |
| `ze status` (`internal/plugins/signal`) | `DaemonAddress`, `ProbeDaemon` | `--host` and `--port`, else the client's order | None are read | Opened when the target has one; the host key check answers, with no login | Yes |
| `ze signal` (`internal/plugins/signal`) | `LoadCredentialsWithFlags`, `ExecCommand` | `--host` and `--port`, before any credential | For that target, may ask | From the credentials value; no probe | Yes: the host is no longer replaced after the credentials |
| `ze config edit` (`internal/component/config/cli/cmd_edit.go`, `runStoredEditor`) | `ReadCredentialsWithFlags`, its own probe, `RunInteractive`, `ExecCommand` | The client's order, from the store of the edited file's folder, and the `connect` block of that same folder | For that target, may ask | From the credentials value | Yes: probe and temporary daemon only for this computer's daemon; no host replaced for any other |
| `ze config edit -f` (`cmd_edit.go`, `runEditor`) | `ReadCredentialsWithFlags`, `ExecCommand` | The same | For that target, may ask | From the credentials value | No edit |
| `ze config archive` and the reload notice (`cmd_archive.go`, `reload_notify.go`) | `LoadCredentialsWithFlags`, `ExecCommand` | The client's order | For that target, may ask | From the credentials value | No edit |
| `ze config` commands sent to the daemon (`daemon_route.go`) | `ReachDaemon` with a user, `ExecCommandStream` | The client's order | For that target, may ask | From the credentials value; the probe step answers "not probed" and the walk goes on | No edit |
| Store commands sent to the daemon (`internal/component/config/storage/daemonroute`) | `DaemonAddressOf`, `ProbeDaemon`, `ReadCredentialsNoPrompt`, `ExecCommandStream` | The client's order, from the named store | For that target, may not ask | From the credentials value | Yes: credentials are read for the target found, not looked up a second time; "not probed" is not "no daemon listens" |
| `ze doctor` (`internal/component/doctor/local_route.go`) | `ReachDaemon` with no user, `ExecCommandRawContext` | The client's order | For that target, may not ask | From the credentials value, inside the caller's own limit | No edit |
| `ze fleet` commands (`internal/component/managed`, `cmd_fleet.go`, `cmd_divergence_show.go`) | `ReachDaemon` with no user, `ExecCommandRaw` | The client's order | For that target, may not ask | From the credentials value | No edit |
| A command no local handler has (`cmd/ze/internal/cmdutil/unheld.go`) | `ReachDaemon` with no user | The client's order | For that target, may not ask | From the credentials value. `ReachDaemon` itself handles "not probed": it goes on to the credentials, and the command's own login then answers or fails | No edit |
| BGP plugin session (`internal/component/bgp/cli/cmd_plugin.go`) | `LoadCredentialsWithFlags`, `OpenProtocolSession` | The client's order | For that target, may ask | From the credentials value, held for the session | No edit |
| L2TP show (`internal/component/l2tp/cli/show.go`) | `LoadCredentialsWithFlags`, `ExecCommand` | The client's order | For that target, may ask | From the credentials value | No edit |
| Assistant context (`internal/plugins/skills/agent_context.go`) | `DaemonAddress`, its own TCP connect | The client's order | None are read | None opened: it says "not checked: reached through tunnel hub" | Yes: `ProbeDaemon` in place of its own connect |
| `appliance config-push` (`internal/appliance/cmd_config_push.go`) | Its own `NewClientConn` | The device's `ssh-target`, else its `address` and `ssh.port`, by the same comparison | Agent keys only, for the target's user with `ssh-target`, else for `credentials.username` | From the shared connection point | Yes: the shared client, with its agent login, its host key check, and its upload limit as a context. Its "check the device" fix names the target: `ze cli --remote edge-01 -c "show config running"`. |
| `cmd/ze/internal/ssh/client` | Passes the same functions on | - | - | - | No edit |
| `appliance push` (`internal/appliance/cmd_push.go`) | HTTPS to the device's web port | - | - | Not an SSH command connection; see Known Limitations | No |

These commands read or write the saved default and open no connection:

| Command | Where | What it does with the saved default | Changed |
|---------|-------|-------------------------------------|---------|
| `ze connect add`, `default`, `remove`, `list` | `internal/plugins/connect/main.go` | Writes it, clears it, shows it | Yes: AC-44 to AC-46 |
| `ze init` | `internal/plugins/init/automatic.go`, `validateStoreCredentials` | Checks it | Yes, the check only: AC-54 |
| `ze data backup`, and `ze data restore <artifact> config`, when a daemon holds the store | `internal/component/config/storage/cli/cmd_backup.go`, `daemonAddress`, which `cmd_restore.go` calls too | Prints it in a hint | Yes, the hint only: AC-54 |

### What each value given for a host leads to

Every command of the table above that takes a host, and every one that takes
the saved default, follows this table. "Own computer" means `localhost`, a
loopback or unspecified address, or an address of an interface of this
computer.

| Value given | Target with a tunnel | Target with no tunnel | Not in the file | Folder holds no `ze.conf` | File unreadable, a check in `connect` fails, or the named file or folder is missing |
|-------------|----------------------|-----------------------|-----------------|---------------------------|------------------------------------------------------------------------------------|
| A name, typed or in `ze.ssh.host` | Its tunnel (AC-1, AC-10) | Direct (AC-7) | A DNS name: refused when it resolves to a tunnelled target's address, else direct (AC-50) | A DNS name, direct, as today | Refused, no lookup (AC-11, AC-41) |
| An address, typed or in `ze.ssh.host` | Refused, with the name (AC-10) | Direct | Direct, as today | Direct, as today | Refused (AC-11, AC-41) |
| Own computer: `localhost`, a loopback or unspecified address | Cannot be a target (AC-32) | Cannot be a target (AC-32) | Direct | Direct | Direct (AC-11) |
| Own computer: an address of one of its interfaces | A target can have the same address: refused, with the name (AC-10) | Direct, and reaches this computer | Direct | Direct | Direct (AC-11) |
| A saved name | Its tunnel (AC-10) | Direct (AC-45) | Refused (AC-40) | Refused (AC-40) | Refused (AC-11, AC-41) |
| A saved host and port | Refused, by name or address (AC-10, AC-36) | By name refused (AC-36), by address direct | As the same value typed, with its stored login | As the same value typed | Refused, unless own computer (AC-11) |
| Nothing given and nothing saved | - | - | `127.0.0.1:2222` | `127.0.0.1:2222` | `127.0.0.1:2222` (AC-11) |
| A device's `ssh-target` | Its tunnel (AC-42) | Direct (AC-42) | Refused (AC-42) | Refused (AC-42) | Refused (AC-42) |
| A device's `address`, no `ssh-target` | Refused, with `ssh-target` as the fix (AC-43) | Direct | Direct; a DNS name as in the first row (AC-43) | Direct, as today | Refused, unless own computer (AC-43) |

No cell connects directly to a tunnelled target, and in no cell does a machine
receive a login that was stored or configured for another one (AC-33). This
holds for an interface address that is also a target's: a direct connection to
it stays inside this computer, and the target's name goes through its tunnel.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | To prove: the source test of AC-22 |
| No unintended coupling (components stay isolated) | No | To prove: the shared part imports no technology |
| No duplicated functionality (extends existing, does not recreate) | No | To prove: one `NewClientConn` caller remains |
| Zero-copy preserved where applicable (refs, not copies) | No | Not a packet path; bytes are copied once in each direction by the forward |
| Registration over hardcoding, outbound | No | To prove: AC-26 adds a technology from a test only |
| Registration over hardcoding, inbound | No | To prove: a search for the names `ssh`, `wireguard` and `ipsec` in the shared part finds none |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Ze's YANG loader accepts a `choice` whose cases another module adds by `augment` | `choice` is used in `ze-static-conf.yang` and `ze-container-conf.yang`; an augmented case was not found | Use plain containers and a registered check that exactly one is present | Package 1, first schema test | unvalidated |
| A-2 | The hub's SSH server takes a second channel handler with no change to the vendored code | `vendor/charm.land/ssh/server.go`: `ChannelHandlers` is a public field "allow overriding the built-in session handlers or provide extensions" | Patch is not allowed; stop and ask | Package 9a, `TestSessionChannelStaysBesideForward` | unvalidated |
| A-3 | A fixture can create three network namespaces under the test runner's Linux option | `internal/test/fixture` creates namespaces today | Run the test in the QEMU lab | Package 13a, `cli-tunnel-ssh-only-the-command.ci` | unvalidated |
| A-4 | The management step of a reload can install a forward permission and take it back, as it does for SSH source lists | `cmd/ze/hub/main_reload.go`: `mgmtHook` returns an undo, and the source lists are compiled before anything is applied. The SSH server does not read its settings again by itself. | Install it at acceptance only, and keep the old one until then | Package 11, `TestForwardPermissionFollowsCommit` | unvalidated |
| A-5 | The operator's computer has a `ze.conf` that the lookup finds | Ruling of 2026-12-24 for name servers | A saved name is refused, and a typed name that does not resolve is refused; both messages print the file or the places searched (error table) | Package 2a, `TestSavedNameNeverBecomesADNSName` | unvalidated |
| A-6 | One entry in the claims list satisfies the claims test and the doctor check of unread blocks | `internal/component/config/claims/allowlist.json` holds blocks that no plugin reads, each with a reason and an owner; the page `yang-config-design.md` describes both readers | Claim the block with `RegisterDaemonConfigSubtree` from the shared part | Package 1, the claims tests | unvalidated |
| A-7 | The generated table of gated words lists `ssh` under `connect tunnel` when the SSH technology's module adds it | `feature-gates.md`, "Refusing a root whose plugin is compiled out": the table comes from every shipped module's `augment`, with `choice` and `case` left out | Extend the generator to the new package | Package 8b, `TestUnbuiltTechnologyIsRefused` in a build without the gate | unvalidated |
| A-8 | Closing the gateway's TCP connection ends every wait of a channel opened through it | `internal/component/ssh/subsystem.go` closes the transport before the channel for this reason | The technology's connection gets its own closing signal | Package 8a, `TestSilentFarEndIsBounded` | unvalidated |
| A-9 | A build with `ze_core ze_setup ze_connect_ssh` links the SSH tunnel and nothing that fails on the build machine | The shared client is not gated, and the technology imports only it and the vendored SSH library | Link the technology from the `ze_setup` part instead | Package 7, `./le build host-driver`, then the config-push test | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The hub forwards to itself and gives a remote user local rights | A forward to an own, loopback or unspecified address connects | Refused at commit, at each open whatever the list says, and once more on the real ends of the connection before the first byte; AC-19 |
| R-2 | A new caller connects without the shared part | The source test goes red | AC-22 |
| R-3 | Refused logins through one hub count against the hub's address on the target, and can block every operator behind that hub | Login limit on the target names the hub | Documented. The target's own login limit stays as it is, and the hub's audit names the user. |
| R-4 | A broken `connect` block, or a configuration folder that the account cannot read, now stops remote commands that worked. An account on a router whose `/etc/ze` belongs to the `ze` user meets this with no tunnel configured at all. | Error names the file and line, or the folder | Fail closed is the rule; commands to this computer's daemon still work, and errors in other blocks do not count. The account uses a folder of its own with `--config-dir` or `ZE_CONFIG_DIR`, and an empty one is enough (AC-53). The guide states this. |
| R-5 | A target's `allow-from` does not list the hub | "is up, and ... refused the connection" | The guide names it |
| R-6 | A script types the address of a router that later gets a tunnel | The refusal names the target | The fix is the same command with the name |
| R-7 | A script relies on `ze signal --host` sending the default target's login | The error names the missing user | `--user`, `ze.ssh.username`, or a stored login for that host |
| R-8 | Hub forwarding, and every package after it, waits for the RFC scope record of C-4, which only Thomas can make | `./le rfc check` refuses the landing | Ask for the record while packages 1 to 8b are built: none of them waits for it |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Remote commands fail, or a hub forwards to an address it should not. No routing session is involved. |
| How is it reverted? | One revert for each package. A hub configuration that holds `forward` needs that block removed first. |
| Who else touches this path? | `spec-ssh-server-hardening.md`, `spec-connection-management-command.md`, `spec-ssh-fido2-keys.md`, `spec-fleet-9-device-command-relay` (closed) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze cli --remote edge-01 -c "show version"` | → | Shared connection point, SSH technology, hub forward handler | `test/plugin/cli-tunnel-ssh-command.ci` |
| `connect` block in `ze.conf` | → | Shared part's target lookup | `TestConfiguredTargetSelectsItsTunnel` |
| `environment ssh forward` commit | → | Reload of `cmd/ze/hub`, then the forward handler | `test/plugin/ssh-forward-permission.ci`, `TestForwardPermissionFollowsCommit` |
| `ze status --host edge-01`, `ze signal reload --host edge-01` | → | Target lookup, credentials, shared connection point | `test/plugin/cli-tunnel-ssh-status-signal.ci` |
| Every remote command | → | Shared connection point | `TestRemoteCommandsUseTheSharedConnection` |
| `ze connect default edge-01`, then a command with no host | → | Target lookup by saved name | `test/plugin/cli-tunnel-ssh-saved-target.ci` |
| `ze-host appliance config-push lab-1`, with `ssh-target` | → | Target lookup, shared connection point | `test/appliance/appliance-config-push-target.ci`, `TestConfigPushThroughItsTarget` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `ze cli --remote edge-01 -c "show version"`, with the target behind the hub | Prints the same answer, in the same format and with the same exit code, as the command typed on `edge-01` | The password prompts on standard error, because login is per hop |
| AC-2 | While that command runs, another process of the same user on the same computer connects to `10.0.0.7:2222` | The other process gets the same result as before the command started (no route, or a timeout), and the hub's audit shows exactly one forward | An address that the computer can already reach by itself stays reachable by itself; the tunnel did not add it |
| AC-3 | Interfaces, routes, DNS settings and listening ports read before, during and after a command | The three readings are equal | One outgoing TCP connection to the gateway, which is the tunnel, and Ze's own DNS query for the gateway's name |
| AC-4 | The gateway opens channels toward the computer, or sends requests for them, while a command runs | Each is answered with a refusal, and the command still prints its answer | The target may use the assistant channel that the operator enabled with today's flags: it belongs to the command's own session |
| AC-5 | A `-c` command answers, fails, or is stopped with Ctrl-C or a kill | The gateway records the end of the forward within one second of the process's end, and the computer's process list and temporary files are as before the command | The transcript file, when the operator enabled transcripts |
| AC-6 | An interactive session, and a monitor of ten minutes with regular output | Each holds one tunnel from start to end and works as without a tunnel | The servers' idle limits still end a silent session, as they do today |
| AC-7 | A target that names no tunnel, and a host that is not configured | Connects directly, with today's messages, probe and fallback | All of today's behavior, because nothing was asked to change there |
| AC-8 | Two tunnels are configured and the target names the second | Only the second tunnel's gateway receives a connection, and the command answers | None: configuration alone decides |
| AC-9 | The named tunnel fails at each stage of the error table, while the target is reachable directly and a second tunnel works | The command prints that row's message and exits with status 1, and listeners on the target and on the second gateway count zero connections | None: a fallback would send the command where the configuration did not say |
| AC-10 | The target is given as `edge-01` and as the saved default `edge-01`; then as `10.0.0.7`, `10.0.0.7:2222`, `10.0.0.7:22` and `[::ffff:10.0.0.7]:2222`, by `--remote`, by `--host`, by the variables and as a saved default | The first two go through tunnel `hub` and answer. Each of the others prints that this is the address of `edge-01`, with the command that uses the name as the fix, exits with status 1, and listeners on `edge-01` and on the gateway count zero connections | None: a DNS name for the same address is refused too (AC-50) |
| AC-11 | `ze.conf`, or the store that holds it, exists and cannot be opened; its `connect` block does not parse; one check in the block fails, for another target than the one of the command. The command goes to a name, to a remote address, to a saved name, and to this computer's daemon at a loopback address, at `0.0.0.0` and at an address of one of its own interfaces | The first three print the file, the line or permission, and the fix, exit with status 1, look up no name, and open no connection. The others answer over a direct connection. | An existing folder with no `ze.conf` means that no tunnel is configured. A file whose error is in another block works as if it had none, because the `connect` block is complete. |
| AC-12 | The host key of the gateway, then of the target, is unknown, then changed; repeated with `ze.ssh.insecure` set | The command prints the hop, the address and the `known_hosts` file, and exits with status 1 before that hop receives a password | None: there is no option that accepts any key on these hops. A target or gateway at a loopback address does not exist (AC-32). |
| AC-13 | Different users and passwords on the two hops | Each hop receives its own user and secret and accepts the login; the test servers record that they were offered nothing else | An agent offers its public keys to the gateway until one is accepted, as SSH does |
| AC-14 | A user whose profile denies a command runs it on the target through the tunnel | The target denies it and audits it with that user's name, as for a direct login | The audit's remote address is the gateway's, because the connection comes from there |
| AC-15 | A Ze hub with no `forward` entry receives a forward request | Answers with a refusal, writes an audit record, and the same login then runs a command | None |
| AC-16 | A hub with `forward edge-01` for `operator`; requests come from another user, for another port, for another address, and for a name | `operator` to `10.0.0.7:2222` connects; each of the others gets a refusal and an audit record | An address that a listed prefix or group holds, because the hub's operator wrote it |
| AC-17 | A forward opens, closes, and is refused | The hub's audit holds one record for each, with user, remote address, forward name or requested address, and for a close the duration and byte counts | The bytes are not recorded: they are encrypted, and the target audits the command. A refused forward past 20 in a minute is only counted (AC-49). |
| AC-18 | One user opens more forwards than `max-connections-per-user`, over two logins and two `forward` entries; several users together open more than `max-connections`; a silent forward; one older than `max-time`; the last two again with `ze.ssh.idle-timeout` at 0 | The hub refuses each extra one, and closes the others at their limit, each with its audit record. With the idle timeout at 0 the silent forward stays open until `max-time`. | Forwards inside the limits keep running, and another user can still open one when only the first user's limit is reached |
| AC-19 | (a) A single `forward` address that is loopback, unspecified, multicast, link-local, broadcast or one of the hub's own, and a loopback `source-address`. (b) A `forward` for `0.0.0.0/0` and `::/0`, port 2222, the port of the hub's own SSH server; opens to `0.0.0.0`, `0.0.0.1`, `127.0.0.1`, `127.0.0.2`, `169.254.0.1`, `224.0.0.1`, `255.255.255.255`, `::`, `::1`, `fe80::1`, `ff02::1`, `::ffff:0.0.0.0`, `::ffff:127.0.0.1`, and each address of an interface of the hub, in the default and in a named network instance, IPv4, IPv6 and IPv4-in-IPv6. (c) An address that becomes the hub's own after the commit, and one that becomes it between the check and the connect | The commit of (a) answers with a refusal, the reason and the fix. Each open of (b) and (c) answers with reason code 1 and an audit record that names the reason. The hub's own SSH server counts zero logins from a forward, and in (c) zero bytes pass. | The commit of (b) is accepted, and an open to a router outside the hub connects, because the hub's operator wrote the whole range |
| AC-20 | A commit removes the `forward`, its user, one address from its list, an address from a policy group it names, or the local account itself, while a forward is open; then a commit that would do so and fails at a later step | The hub closes that forward within one second of the commit's acceptance and audits the reason, and a new open is refused. After the failed commit the forward is still open and a new open works. | Other forwards, and the user's own sessions, continue |
| AC-21 | Each condition of the error table | Standard error holds that row's problem, reason and fix, with the fix last | None |
| AC-22 | A product source file outside the shared client opens an SSH connection, or a caller connects to the saved target itself | The source test fails and names the file | Test and developer tools under `internal/test` and `internal/le`, and the editor's loopback daemon |
| AC-23 | Tab completion, `ze doctor`, a `ze fleet` command and a store command against a tunnelled target when a password would be needed, for the target and then for the gateway only | None asks a question, and the gateway counts zero connections. Completion returns an empty candidate list within its time limit, and the terminal shows the typed line as it was. The others print the error and its fix. | Completion lists candidates when the agent and `ze.ssh.password` answer both hops |
| AC-24 | Two commands start at once through the same tunnel | Both answer, each over its own gateway login | None |
| AC-25 | A build without the SSH tunnel reads a `ze.conf` that has one | A command to that target prints the "built without the ssh tunnel" message with its fix and exits with status 1; a command to a target with no tunnel answers, given by an address and by a DNS name that the file's name server resolves | Targets with no tunnel, because they need nothing the build lacks |
| AC-26 | A test registers a technology that the product does not know | A target that names it connects through it, with the shared part, the commands and the shared schema unedited | None |
| AC-27 | `ze connect list`; a session transcript; a debug log; a support bundle, all after a tunnelled command | They show the tunnel's name, technology, gateway and user; a search of them for the password and the key finds nothing | The gateway's address and user are not secrets |
| AC-28 | `ze doctor` on a computer whose tunnel has no agent, or no known host key; on a hub whose `forward` address is now its own | Reports the code of each problem with its fix | A gateway that is down is not reported: doctor opens no tunnel |
| AC-29 | A `forward` with neither or both of `source-address` and `source-listener`; then `listener` where the SSH server has zero, or two or more, listeners on a stated address of a family that the forward's literal addresses use; then an open to a group member of a family with no such listener | The commit is refused in the first two cases, and names `source-listener`, `auto` or an address as the fix. The open is refused and audited in the third. | A forward with one form, and one matching listener for each family it reaches, commits and connects |
| AC-30 | A tunnel of a kind that does not encrypt: `gre`, `l2tp`, `ipip`, `vxlan` | The configuration is refused with "does not encrypt or authenticate; a command tunnel must do both", and the names of the registered technologies as the fix. The shared part owns this list of refused words, which is the only list of kinds it holds. | None: such a kind has no registration, so nothing can carry a command over it |
| AC-31 | A gateway that goes silent after the TCP connect, one that goes silent after its login, and a target that goes silent after the tunnel is up; each from a command whose caller sets no limit, and from one whose caller sets a shorter one; and a direct target that goes silent | The command ends at the step's limit, or at the caller's when that is shorter, prints that row of the error table, and exits with status 1. The message says "did not", never "refused the login". The connections are closed. | An end that answers slowly, inside the limit, still logs in |
| AC-32 | A target or gateway at `127.0.0.1`, `::1`, `::ffff:127.0.0.1`, `0.0.0.0`, `::` or `localhost`; a target named `127.0.0.1` or `localhost`; a gateway name that resolves to a loopback address | The configuration answers each of the first two groups with a refusal and its fix, in the editor and when the client reads the file. The third prints its row of the error table and exits with status 1 before a connection opens. | A command to `127.0.0.1` still answers from this computer's own daemon, because no target can take that address |
| AC-33 | A default target with a stored user and hash; then `ze signal reload --host`, `ze cli --remote` and the variables name another machine, configured and not configured | A machine with its own stored login receives that login and answers. One with none receives the user and password the operator gave. With no user from any source the command prints the three ways to give one and exits before a connection. The other machine never receives the default target's stored user or hash. | `ze.ssh.password` goes to the one target of the command, because the operator set it for that command |
| AC-34 | A tunnelled target, with `--user`, `ze.ssh.username` and the target's `user` all set, then without the first, then without the second; and `ze.ssh.password` set | The target receives the option's user, then the variable's, then the configured one, and logs it in, with no stored login anywhere. The gateway receives the tunnel's `user` in every case, and never the value of `ze.ssh.password`. | None: the order is the same for every command that logs in |
| AC-35 | `ze status --host edge-01` with: the target up; the target down; something else on the target's port; the gateway down; the target's key unknown | It prints "running" and exits 0 in the first case only. In each other case it prints that row of the error table and exits 1. The target receives no user name and no password. | A direct target is probed as today, with today's messages and codes |
| AC-36 | `edge-01:2222`, `--host edge-01 --port 22`, both variables with a name and a port, and `--port 22` when the saved default is a name | Each prints "edge-01 has its port in ze.conf, so a port cannot be given", with the command without the port as the fix, and exits before a connection | A port with an address works as today |
| AC-37 | A login whose check result the server cannot find asks for a forward | The hub answers with a refusal and writes an audit record | The login's own sessions behave as today, because their rule is not changed here |
| AC-38 | `ze config edit` when the saved default is a tunnelled target, a remote direct target that is down, and this computer's daemon that is down | The first opens the editor through the tunnel. The second prints a connection error. The third starts a temporary daemon on a loopback address and opens the editor on it, as today. The first two start no daemon here. | None: a daemon on this computer cannot stand in for another machine |
| AC-39 | `ze start` and `ze doctor` with a `connect` block in the configuration | The daemon starts and answers commands, and the doctor's report is the same as without the block | The tunnel findings of AC-28, which are about the computer that uses the tunnel |
| AC-40 | The saved default is `edge-01`, and the file has no such target; then the folder holds no `ze.conf`; then `--config-file` names another file without it. A name server answers `edge-01` with the address of a listener, and `ZE_SSH_PASSWORD` is set. Run for each command of the command table that takes the saved default | Each prints that row of the error table, with the target, the file or the places searched, and the fix, and exits with that command's status for a failed connection. The name server counts zero queries for `edge-01`, and the listener zero connections. | None: a name saved for a tunnelled machine must never lead elsewhere |
| AC-41 | `--config-file`, `ZE_CONFIG_FILE`, `--config-dir` and `ZE_CONFIG_DIR` each name a path that does not exist; the command goes to a name, to a remote address, to a saved name, and to this computer's daemon | The first three print "does not exist" with the path and the option or variable that gave it, exit with status 1, look up no name, and open no connection. The last one answers. | A named folder that exists and holds no configuration means that no tunnel is configured |
| AC-42 | `ze-host appliance config-push lab-1` with `ssh-target` set to a target with a tunnel, to one with no tunnel, and to a name that is not in the file; `device.address` and `ssh.port` point at a second listener; then `--all` with one device that has only `ssh-target`; then `--dry-run` | The first two deliver the configuration to the target's address and port, with the target's user, through its tunnel when it has one, and the second listener counts zero connections. The third prints that row of the error table and exits with status 1. `--all` includes the device. `--dry-run` prints the configuration and opens no connection. | `appliance push` still sends the image to `device.address`, because that is the HTTPS address |
| AC-43 | config-push with no `ssh-target`, and a `device.address` that is a tunnelled target's address, or a DNS name that resolves to it; then an unreadable `ze.conf`; then an address that is no target's; then a device with neither key | The first two print that row of the error table with `ssh-target` as the fix, exit with status 1, and open no connection. The third is refused as AC-11 says. The fourth connects directly, as today. The fifth names both keys. | Today's direct push, for a device that no tunnel reaches |
| AC-44 | `ze connect add edge-01`, `ze connect add edge-01 --port 22` and `ze connect add 10.0.0.7`, with `edge-01` a tunnelled target; then `ze connect add 192.0.2.9` | The first three print the refusal with `ze connect default edge-01` as the fix, ask for no password, exit with status 1, and leave the store as it was. The last stores its login as today. | With an unreadable `ze.conf` `add` is refused too, because Ze cannot tell what the name is |
| AC-45 | `ze connect default edge-01` with a configured target; the same with `--port 22`; with a word that is neither a target nor a host with a stored login; then `ze connect list`; then a command with no host | The first stores the name with no port and exits with status 0. The second and the third are refused, and the third names the file that was read. The list marks `edge-01` as the default and shows its tunnel. The command reaches `edge-01`. | A host with a stored login is saved with its port, as today |
| AC-46 | `ze connect remove edge-01` with the default stored as that name: the target configured, the target no longer configured, `ze.conf` unreadable; then the same command again; then with a stored login for a host `edge-01` as well | Each of the first three clears the default, says so, and exits with status 0; a command with no host then goes to `127.0.0.1:2222`. The repeated one says that nothing is stored under that name and exits with status 1. The last clears both. | A default stored for another name stays |
| AC-47 | A client opens a forward for each row of "Reason codes a refused forward sends", and then a channel of a type that no server knows | The hub answers with that row's code: 1 for each case of the first row, 2 for the second, 4 for each limit, and 3 for the unknown type. Against a test server that sends 1, 2, 3, 4 and 9, Ze's client prints that row's message. The server's own text appears in no output. | None |
| AC-48 | Through a forward, the client ends its direction after sending data, and the target then answers with 1 MiB and closes; the user closes the session channel while a forward is open | The target receives every byte and then the end of data, and the client receives all of the answer and then the end. The forward stays open after the session has ended. | An error on either side ends both directions at once |
| AC-49 | One user repeats a refused forward 200 times in a minute, while logins are refused too; then someone changes the configuration | The audit log holds 20 refused forwards of that minute, and the newest one says that 180 more were counted. The refused logins keep their own 20 and their own count. The record of the change is in the log. | Successful opens and closes are each recorded; `forward-limit` bounds how many can be open |
| AC-50 | `ze cli --remote router1.example.net`, `ze signal reload --host`, `ze status --host`, and a direct target with that name as its address: the name resolves to `10.0.0.7`; to `192.0.2.9` and `10.0.0.7`; to `::ffff:10.0.0.7`; then to `192.0.2.9` alone. The same for the name of a gateway | Each of the first three prints that row of the error table with `edge-01`, exits as for a failed connection, and opens no connection, also not to `192.0.2.9`. The last connects. Each command sends one query for each address family and no second one. | None: the answer that was compared is the one that is dialled |
| AC-51 | `ze config edit` with no path adds a target, and the next command uses it by name; the same after `--config-dir`; then `ze config edit <other folder>/ze.conf`, with a tunnelled saved default in that other folder; then `ze config edit lab.conf` in the default folder, with a tunnelled saved default; then `ze config edit` with no path and `--config-file` naming a file by its full path in another folder, to add a target there | The command after the edit reaches the new target. After the last edit the named file itself holds the new target, no other file was made or changed, and a command with the same `--config-file` reaches that target. The editor in the other folder connects through the tunnel of that folder's file. The editor on `lab.conf` connects through the tunnel that the default `ze.conf` names. | A `connect` block in `lab.conf` is used by a command with `--config-file lab.conf` only |
| AC-52 | A `forward` whose `address` names a group filled from `url`, `dns`, `country`, `dynamic` or `external`; then one with `cidr`; then one with `cidr` and `invert yes` | The commit, a reload and `ze config validate` refuse the first five, and name the group, the list and the fix. The fix proposes only a literal prefix or a `cidr` group, because the forward accepts no other. The last two commit and permit what the group holds, except the hub itself. | None |
| AC-53 | An account that cannot read `/etc/ze` runs a command to a remote address; then the printed fix, with a folder of its own that is empty; then with one whose `ze.conf` holds a tunnel | The first prints that row of the error table with the `--config-dir` command, and exits with status 1. The second connects directly, as today. The third uses the tunnel. | A command to this computer's daemon answers in each case |
| AC-54 | `ze init --automatic` on a store whose saved default is `edge-01`; `ze data backup`, and `ze data restore <artifact> config`, while a daemon holds a store with that default | The first checks the store and accepts it, with no word of creating it again. The second and the third print the same hint: that the saved default is target `edge-01`, and not an address of the daemon. | A value that is empty or has two `/` is still malformed |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs one command on a router behind the hub | `ze cli` → shared connection point → SSH technology → hub forward → router's SSH server | `test/plugin/cli-tunnel-ssh-command.ci` |
| 2 | Opens an interactive session on that router and leaves it | Same, held by the session | `test/plugin/cli-tunnel-ssh-interactive.ci` |
| 3 | Uses a company OpenSSH server as the gateway | Same, with another server | `test/interop/scenarios/cli-tunnel-openssh` |
| 4 | Permits one operator to reach one router on the hub | Commit → forward handler → audit | `test/plugin/ssh-forward-permission.ci` |
| 5 | Pushes a configuration to an appliance behind the hub, whose device entry has `ssh-target` | `ze-host appliance config-push` → target lookup → shared connection point → SSH technology → hub forward → the appliance | `test/appliance/appliance-config-push-target.ci` |
| 6 | Saves `edge-01` as the default target, then runs commands with no host | `ze connect default` → stored name → target lookup → its tunnel | `test/plugin/cli-tunnel-ssh-saved-target.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestConfiguredTargetSelectsItsTunnel` | AC-8, AC-10 | |
| `TestTargetWithoutTunnelConnectsDirectly` | AC-7 | |
| `TestNamedTunnelFailureIsFinal` | AC-9, one case for each error row | |
| `TestUnreadableConfigStopsRemoteCommand` | AC-11 | |
| `TestTunnelHopsCheckHostKeysStrictly` | AC-12 | |
| `TestEachHopGetsOnlyItsOwnSecret` | AC-13 | |
| `TestGatewayCannotOpenTowardTheComputer` | AC-4 | |
| `TestTunnelClosesWithItsConnection` | AC-5 | |
| `TestOneCommandOpensOneTunnel` | AC-1, no `show version` login | |
| `TestRemoteCommandsUseTheSharedConnection` | AC-22 | |
| `TestCompletionNeverPromptsForATunnel` | AC-23 | |
| `TestTwoCommandsShareNoTunnelState` | AC-24 | |
| `TestUnbuiltTechnologyIsRefused` | AC-25 | |
| `TestTechnologyRegistersWithoutSharedChange` | AC-26 | |
| `TestTunnelErrorsNameHopAndFix` | AC-21 | |
| `TestTunnelSecretsStayOutOfOutput` | AC-27 | |
| `TestForwardRefusedWhenNotConfigured` | AC-15 | |
| `TestForwardMatchesUserAddressAndPort` | AC-16 | |
| `TestForwardIsAudited` | AC-17 | |
| `TestForwardLimits` | AC-18 | |
| `TestForwardRefusesOwnAddresses` | AC-19 | |
| `TestForwardPermissionFollowsCommit` | AC-20. One case holds the connect of a permitted open, accepts a commit that removes the permission, then lets the connect finish: the open is refused with code 1 and audited, and zero bytes pass. | |
| `TestForwardStatesExactlyOneSource` | AC-29 | |
| `TestUnencryptedTunnelKindIsRefused` | AC-30, package 1 | |
| `TestForwardNeverReachesTheHub` | AC-19 (b) and (c), both families, with `0.0.0.0/0` and `::/0` listed and the hub's own SSH server counting logins | |
| `TestSavedNameNeverBecomesADNSName` | AC-40, one case for each caller that takes the saved default | |
| `TestNamedFileMissingStopsRemoteCommand` | AC-41 | |
| `TestConfigPushThroughItsTarget` | AC-42 | |
| `TestConfigPushRefusesATunnelledAddress` | AC-43 | |
| `TestConnectAddRefusesATarget` | AC-44 | |
| `TestConnectDefaultTakesATargetName` | AC-45 | |
| `TestConnectRemoveClearsATargetName` | AC-46 | |
| `TestRFC4254OpenFailureReasonCodes` | AC-47, tagged for RFC 4254 sections 5.1 and 7.2 | |
| `TestTunnelMessageFollowsTheReasonCode` | AC-47, the client's side | |
| `TestRFC4254ForwardPassesEOF` | AC-48, tagged for section 5.3 | |
| `TestRFC4254ForwardOutlivesTheSession` | AC-48, tagged for section 7.2 | |
| `TestRefusedForwardsAreBounded` | AC-49 | |
| `TestNameOfATunnelledTargetIsRefused` | AC-50 | |
| `TestOneMachineHasOneWay` | The configuration refuses a direct target or a gateway at a tunnelled target's address | |
| `TestEditorAndClientReadTheSameFile` | AC-51 | |
| `TestForwardRefusesChangingGroups` | AC-52 | |
| `TestOwnFolderFixesAnUnreadableOne` | AC-53 | |
| `TestStoreReadersAcceptATargetName` | AC-54 | |
| `TestEveryHostValueFollowsTheTable` | One case for each cell of "What each value given for a host leads to" | |
| `TestConnectDoctorReportsTunnelProblems` | AC-28 | |
| `TestSilentFarEndIsBounded` | AC-31, one case for each silent end, each with and without a limit of the caller. The connection under the login refuses deadlines, as an SSH channel does. | |
| `TestTunnelledAddressIsRefusedByName` | AC-10, every spelling and every source of the address | |
| `TestTargetAndGatewayAreNeverThisComputer` | AC-32 | |
| `TestCredentialsBelongToTheirTarget` | AC-33, one case for each caller of the table that reads credentials | |
| `TestSignalHostGetsItsOwnCredentials` | AC-33, red today | |
| `TestTargetUserPrecedence` | AC-34 | |
| `TestStatusThroughTunnelNeedsTheHostKey` | AC-35 | |
| `TestPortWithTargetNameIsRefused` | AC-36 | |
| `TestNoPromptReachesTheTunnel` | AC-23, one case for each no-prompt caller | |
| `TestForwardNeedsTheLoginsOwnCheck` | AC-37 | |
| `TestForwardOwnAddressesInEveryInstance` | AC-19, named instances and the IPv4-in-IPv6 form; a configured instance whose VRF device is absent, or is not Ze's own, refuses the open; an instance with no address does not | |
| `TestForwardPermissionReturnsWhenTheCommitFails` | AC-20, the failed commit | |
| `TestEditorStartsDaemonOnlyForThisComputer` | AC-38 | |
| `TestSessionChannelStaysBesideForward` | The session handler still answers when the forward handler is installed | |
| `TestConfigSchemaRootsClaimed`, `TestClaimAllowlistReasons` (exist) | AC-39, the claims entry | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `port` (tunnel, target, forward) | 1-65535 | 65535 | 0 | 65536 |
| `max-connections-per-user` | 1-64, default 8 | 64 | 0 | 65 |
| `max-connections` (whole hub) | 1-1024, default 64 | 1024 | 0 | 1025 |
| `max-time` (seconds) | 60-604800, default 43200 | 604800 | 59 | 604801 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cli-tunnel-ssh-command` | `test/plugin/cli-tunnel-ssh-command.ci` | One command through the hub, from a computer whose own daemon runs on the same `ze.conf`, answers a local command, and has the same `ze doctor` report as without the `connect` block; AC-1, AC-5, AC-14, AC-39 | |
| `cli-tunnel-ssh-only-the-command` | `test/plugin/cli-tunnel-ssh-only-the-command.ci` | Three network namespaces (computer, hub, router), no route from computer to router. A second process tries the router's address while the command runs; the computer's state is read three times. AC-2, AC-3 | |
| `cli-tunnel-ssh-interactive` | `test/plugin/cli-tunnel-ssh-interactive.ci` | Interactive session and monitor; AC-6 | |
| `cli-tunnel-ssh-no-fallback` | `test/plugin/cli-tunnel-ssh-no-fallback.ci` | Router reachable directly, gateway stopped; AC-9 | |
| `ssh-forward-permission` | `test/plugin/ssh-forward-permission.ci` | Commit, use, refuse, remove; AC-15 to AC-20 | |
| `cli-tunnel-ssh-status-signal` | `test/plugin/cli-tunnel-ssh-status-signal.ci` | `ze status` and `ze signal reload` through the hub, with the target up and then down; AC-35, AC-33 | |
| `connect-block-refusals` | `test/parse/connect-block-refusals.ci` | Refused `connect` blocks: loopback, a name that is an address, a kind that does not encrypt, a missing or an extra `source-address`; AC-30, AC-32 | |
| `ssh-forward-own-address` | `test/parse/ssh-forward-own-address.ci` | Refused commit, for an own address and for a group filled from a URL; AC-19, AC-52 | |
| `ssh-forward-never-the-hub` | `test/plugin/ssh-forward-never-the-hub.ci` | A hub that lists `0.0.0.0/0` and `::/0`; a permitted user tries the hub's own SSH port in every form; AC-19 | |
| `cli-tunnel-ssh-saved-target` | `test/plugin/cli-tunnel-ssh-saved-target.ci` | `ze connect default`, a command with no host, the target removed from the file, `ze connect remove`; AC-40, AC-45, AC-46 | |
| `appliance-config-push-target` | `test/appliance/appliance-config-push-target.ci` | config-push with and without `ssh-target`; AC-42, AC-43 | |

The test of AC-2 must be able to fail. Its control run opens a system port
forward to the router, and the second process must then reach it.

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `cli-tunnel-openssh` | `test/interop/scenarios/` | OpenSSH server as gateway; OpenSSH client with `-J` to a Ze hub | Both directions use the standard request | |

## Subsystems changed
- `internal/component/cli/sshclient` - the target lookup, the credential order, the shared connection point, strict host key check, agent login, tunnel errors; new packages below it for the shared part and for the SSH technology
- `internal/component/cli/client` - no extra login, no lookup, no probe and no fallback for a tunnelled target
- `internal/component/ssh` - the `forward` schema, handler, limits, audit, and the installation of a new permission
- `cmd/ze/hub` - a commit gives the SSH server its new forward permission, and takes it back when the commit fails
- `internal/component/config` - reads the `connect` block alone, and keeps the name of a tunnel technology this build lacks
- `internal/component/config/claims` - records that no daemon consumer reads `connect`
- `internal/component/config/infra` - extracts the hub's forward settings
- `internal/component/policy` - the fix in the refusal of a `dynamic` or `external` group names only the groups that the leaf accepts
- `internal/component/config/cli` - `ze config edit` starts its temporary daemon only for a target on this computer
- `internal/component/config/storage/daemonroute` - finds the target first, then the credentials
- `internal/component/config/storage/cli` - the hint that names the daemon holding the store accepts a saved target name
- `internal/le/build/compile` - `ze-host` is built with the SSH tunnel, so `appliance config-push` can use one
- `internal/component/resolve/cli` - gives the local `ze.conf` it already finds to the shared part, with its path, or the reason when it cannot
- `internal/core/audit` - three forward actions; refused forwards are bounded as refused logins are
- `internal/plugins/connect` - `add` refuses a configured name; `default` accepts one; `remove` clears it; `list` shows it with its tunnel
- `internal/plugins/init` - its check of stored credentials accepts a saved target name
- `internal/plugins/signal` - target before credentials; `ze status` asks through the tunnel
- `internal/plugins/skills` - uses the shared probe
- `internal/appliance` - config-push connects through the shared client; a device may name its target
- `pkg/zefs` - the description of the key `meta/ssh/default` names both forms of its value; no symbol changes
- `standards/rfc/short` - the summary of RFC 4254

The gate line goes in `feature-gates.txt`, and the generators write the import
files that follow from it. `internal/plugins/completion`,
`internal/component/doctor`, `internal/component/managed`,
`internal/component/l2tp/cli`, `internal/component/bgp/cli` and
`cmd/ze/internal/cmdutil` need no edit: the credentials value they pass on
carries the target and the no-prompt policy.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `connect` in the shared package; its `ssh` case in the SSH technology's package; `forward` in `internal/component/ssh/yang/` |
| YANG validation constraints | Yes | Port ranges, address types, mandatory leaves, `min-elements 1` on `user` and `address`, one technology for each tunnel |
| YANG custom validators | Yes | Own, loopback, unspecified, multicast, link-local and broadcast address in a hub forward; loopback `source-address` of a hub forward; no direct target and no gateway at a tunnelled target's address; tunnelled target's address is a literal; target equal to its own gateway; no target or gateway at a loopback or unspecified address or `localhost`; a target's name is not an address and not `localhost`; `source-address` on a target required with no tunnel and refused with one; exactly one of `source-address` and `source-listener` on a hub forward. The client runs the same checks when it reads the `connect` block. |
| CLI commands/flags | Yes | `--remote` and `--host` accept a target's name. No new flag. |
| CLI grammar (keyword before value) | N-A | No new command |
| Editor autocomplete | Yes | `tunnel` under `target` completes from the configured tunnels; `address` under `forward` completes policy groups through the shared type |
| Functional test for new RPC/API | Yes | The table above |
| Pipe completeness | N-A | Output of the remote command is unchanged |
| Env var registration | No | No new variable; see "Gateway password" under Decisions |
| Doctor check for runtime dependencies | Yes | Agent socket and `known_hosts`, in the shared part's package |
| Doctor code per problem class | Yes | `connect-tunnel-agent-missing`, `connect-tunnel-host-key-unknown`, `ssh-forward-own-address` |
| Prometheus counters/metrics | Yes | Hub: `ze_ssh_forwards_active`, and `ze_ssh_forwards_total` with label `result` (opened, refused, failed, limited) |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | New `features/remote-command-tunnel.md`; `features/fleet-management.md` links to it |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`ze cli --remote`, `ze connect`) |
| 4 | API/RPC added/changed? | No | No RPC |
| 5 | Plugin added/changed? | No | No plugin added |
| 6 | Has a user guide page? | Yes | New `docs/guide/remote-command-tunnel.md`; `docs/guide/operations.md` links to it beside the `ssh -N -L` example |
| 7 | Wire format changed? | Yes | `docs/architecture/zefs-format.md` (the second form of `meta/ssh/default`) and `docs/guide/appliance.md` (`device.ssh-target`). The SSH request itself is the standard one. |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | New `standards/rfc/short/rfc4254.md`, with its extraction record `standards/rfc/extraction/rfc4254.json` and the pages that `./le rfc update` writes; see "RFC Documentation" and package 12 |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, for the fixture |
| 11 | Adds, completes or removes something a comparison lists? | No | `website/compare/nos.md` and `docs/comparison.md` have no SSH or jump-host row |
| 12 | Internal architecture changed? | Yes | `docs/architecture/appliance/remote-operations.md` (config-push finds its device through a target), `docs/architecture/zefs-format.md` (both forms of `meta/ssh/default`), `docs/architecture/core-design.md` (the audit bound of refused forwards), `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` (forwarding never ends on the hub; a stored hash goes only to the machine it was stored for), `docs/architecture/resolve.md` (second use of the local lookup), `docs/architecture/hub-architecture.md` (the forward permission at reload), `docs/architecture/behavior/signals.md` ("Daemon Liveness" and "`ze signal` CLI": the target is found before the login), `docs/architecture/config/syntax.md` (the `connect` block among the blocks read alone), `docs/architecture/plugin/feature-gates.md` (the two readers that keep a missing feature's word), `docs/architecture/config/environment.md` (order of the user name) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec plan/post-release/features/spec-cli-command-tunnel-1-ssh.md` at implementation, when the files are known |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/command-reference.md` and `docs/guide/operations.md` examples of `--remote` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/remote-command-tunnel.md` (new), `features/fleet-management.md` | Missing feature | Package 14a |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/remote-command-tunnel.md` (new), `docs/guide/operations.md`, `docs/guide/command-reference.md`, `docs/guide/configuration.md`, `docs/guide/appliance.md` (`ssh-target` in the device entry and in config-push), `docs/guide/audit.md` (the forward records and their bound) | Missing configuration and commands; which login `ze signal --host` sends; the folder of an account that cannot read `/etc/ze` | Package 14a |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/fleet-management/` | Could name the new way to reach a router | Package 14a |
| Comparison | none: searched `docs/comparison.md` and `website/compare/nos.md` for `ssh`, `jump`, `remote cli` | Nothing | - |
| Wiki | `cli.md`, `cli-tour.md`, `fleet.md` | Follow the guide pages | wiki sync |

## Design presentation

### What changes

The operator writes a tunnel and a target once in their own `ze.conf`. After
that, `ze cli --remote edge-01 -c "show version"` works from any network that
reaches the hub. Ze logs in to the hub, opens one connection to `edge-01`
through that login, runs the command, and closes both. No port opens on the
computer, no route changes, and no other program can use the tunnel. The hub
permits this only for the users and addresses its configuration names.

```
 operator's computer                hub                      edge-01
+---------------------+     +------------------+      +-----------------+
| ze cli --remote     |     | SSH login        |      |                 |
|   edge-01 -c "..."  |     | host key checked |      | SSH login       |
|                     |     | user permitted   |      | host key checked|
|  one connection ====|=====|==================|======|=> command runs  |
|  inside the process |     | sees ciphertext  |      | audit as today  |
+---------------------+     +------------------+      +-----------------+
 other programs: no way in   nothing opens back
```

### Before and after

1. **A router behind the hub.** Before: `ze cli --remote 10.0.0.7:2222 -c "show version"` times out, and the operator opens `ssh -N -L` in a second terminal, a port that any program on the computer can use. After: `ze cli --remote edge-01 -c "show version"` prints the answer.
2. **The hub is down.** After: "tunnel hub: hub.example.net:2222 did not answer in 10s", with the fix, and status 1. Ze does not try the router directly.
3. **A hub with no forwards.** Before and after: a forward request is refused. After, it is also in the audit log.
4. **A broken `connect` block in `ze.conf`.** After: a remote command stops and names the line, because Ze cannot tell whether the target needs a tunnel. A command to this computer's own daemon still runs.
5. **The router's address typed.** After: `ze cli --remote 10.0.0.7 -c "show version"` answers "10.0.0.7 is the address of target edge-01, which is reached through tunnel hub", and the fix is the command with `edge-01`.
6. **`ze signal reload --host 10.0.0.9`.** Before: Ze sends 10.0.0.9 the user and the stored hash of the default target. After: it sends what belongs to 10.0.0.9, or asks.
7. **A permission removed on the hub.** After: the commit closes that user's open forwards within one second.
8. **A hub that permits a whole range.** After: `address [ 0.0.0.0/0 ]` lets the named user reach other machines and never the hub itself, in whatever form its address is written.
9. **A saved target that is gone from `ze.conf`.** After: "the saved default is target edge-01, and /etc/ze/ze.conf has no such target", with the fix. Ze does not look for a machine of that name.
10. **`ze-host appliance config-push lab-1` for a device behind the hub.** Before: no way through. After: `"ssh-target": "edge-01"` in the device entry sends it through that target's tunnel.
11. **An account that cannot read `/etc/ze`.** Before: `ze cli --remote 192.0.2.9` connects. After: it is refused until the account names a folder of its own, because Ze cannot see whether that address needs a tunnel.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Declare tunnels in the `ze connect` store | Settings in the store are not readable or reviewable as text. Each technology would need its own flags on `ze connect add`. A change is refused while a daemon holds the store. |
| Put the block under `environment` | The decision of 2026-12-24 keeps `environment` for settings that are only about the environment |
| A separate file in the operator's home, as the assistant has | A second place for client settings. The ruling of 2026-12-24 put the local CLI's name servers in the standard `ze.conf`. |
| Read `~/.ssh/config` for the jump host | Its rules can run programs, forward ports and accept any host key. Ze would have to refuse most of it. |
| Open a local port and connect to it | Every program on the computer could use it: refused by words 5 |
| Run the system's `ssh -J` as the login | Not on every computer, reads the operator's own settings, and Ze could not check its host key rule |
| Use the vendored forward handler on the hub | No source address, no limits, no audit |
| Keep one tunnel up between commands | Needs a background process and a way in for later commands. Words 3 ask for a tunnel only while the command runs. The umbrella compares the computer's own WireGuard. |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where the operator declares tunnels and targets | (a) recommended: a `connect` block in the computer's `ze.conf`, one place, readable, the same grammar for every technology; (b) the `ze connect` store, with commands to fill it | |
| C-2 | How Ze logs in to the gateway | (a) recommended: the configuration names `agent` or `password`, and Ze stores neither; (b) also a private key file, which Ze would then have to protect and unlock | |
| C-3 | Longest life of one forward on a hub | (a) recommended: 12 hours by default, 7 days at most; (b) no limit except the idle limit | |

**C-4 is a step, not a choice: only Thomas can do it.** The hub forwards, and
RFC 4254, the SSH connection protocol, defines the request it answers. A
repository rule asks for Thomas's own record that an RFC is in Ze's scope,
before its summary page or code tagged with it can land. The record puts RFC
4254 in the profile `management`, for this use only. He types one line in his
own terminal:

```
./le rfc scope stem rfc4254 profile management use "serves SSH direct-tcpip channel opens on the hub's SSH server and opens them as a client" words "<your decision>"
```

The approval of this design does not wait for it, and neither do packages 1 to
8b: their code carries no tag of the RFC until package 12 adds it. Packages 9a, 9b, 10, 11 and 12 do, and so do 13a, 13b, 14a and 14b, which
come after package 11.

## Implementation Steps

Each package fits one agent of at most about 60 tool calls. Two packages with
one number are two agents, one after the other.

Every commit compiles in every package and carries no red test. A package that
changes an exported function moves all its callers, or keeps the old function
until a later package moves the last one. A test lands with the package that
turns it green.

- **Package 1: the configuration.** The `connect` schema and its checks, the refused words, the claims entry, and reading the block alone.
   - Depends on: nothing
   - Files: a new package below `internal/component/cli/sshclient`, `internal/component/config`, `internal/component/config/claims`
   - Tests: `TestTargetAndGatewayAreNeverThisComputer`, `TestUnencryptedTunnelKindIsRefused`, `TestOneMachineHasOneWay`, `TestConfigSchemaRootsClaimed`, `TestClaimAllowlistReasons`, `connect-block-refusals.ci`
   - Verify: a file with an error in another block still gives its `connect` block
- **Package 2a: file and target.** The local lookup with its path and its reason, the choice of the folder, and the target lookup for each value of the host table.
   - Depends on: package 1
   - Files: `internal/component/resolve/cli/offline_dns.go`, `internal/component/cli/sshclient/client.go`
   - Tests: `TestConfiguredTargetSelectsItsTunnel`, `TestTunnelledAddressIsRefusedByName`, `TestUnreadableConfigStopsRemoteCommand`, `TestNamedFileMissingStopsRemoteCommand`, `TestSavedNameNeverBecomesADNSName`, `TestOwnFolderFixesAnUnreadableOne`, `TestPortWithTargetNameIsRefused`
   - Verify: `DaemonAddress` and `DaemonAddressOf` keep their signatures beside the new target lookup, so `internal/plugins/signal`, `daemonroute` and `internal/plugins/skills` compile with no edit. The name servers of the local `ze.conf` are chosen as before. Until package 8b links a technology, a command to a target with a tunnel is refused, never connected directly.
- **Package 2b: credentials.** The order of the user and the password, for the target found and no other, and the no-prompt policy.
   - Depends on: package 2a
   - Files: `internal/component/cli/sshclient/client.go`
   - Tests: `TestCredentialsBelongToTheirTarget`, `TestTargetUserPrecedence`. Packages 4 and 5 add the cases of the callers they change to the first one, and to `TestSavedNameNeverBecomesADNSName`.
   - Verify: a host with a stored login still receives that login
- **Package 3: the connection point.** The registration, `dialDaemonContext` and `ProbeDaemon` over one connection point, the comparison of looked-up addresses, and the limit of each step. `reach.go` moves to the new target lookup.
   - Depends on: package 2b
   - Files: `internal/component/cli/sshclient/answer.go`, `client.go`, `reach.go`
   - Tests: `TestTargetWithoutTunnelConnectsDirectly`, `TestTechnologyRegistersWithoutSharedChange`, `TestNameOfATunnelledTargetIsRefused`, `TestEveryHostValueFollowsTheTable` (package 7 adds the two device rows), `TestSilentFarEndIsBounded` for the target. `TestRemoteCommandsUseTheSharedConnection` is not in this package: it would be red for the callers that packages 5 and 7 move, so it lands with package 7.
   - Verify: a technology registered by a test, whose connection refuses deadlines, carries a login
- **Package 4: `ze cli`, status and signal.** Their rows of the command table, and tab completion.
   - Depends on: package 3
   - Files: `internal/component/cli/client`, `internal/plugins/signal`
   - Tests: `TestSignalHostGetsItsOwnCredentials`, `TestStatusThroughTunnelNeedsTheHostKey`, `TestNamedTunnelFailureIsFinal`, `TestOneCommandOpensOneTunnel`, `TestCompletionNeverPromptsForATunnel`
   - Verify: the present tests of `client`, `signal` and `completion` stay green
- **Package 5: editor, store route and assistant context.** Their rows of the command table, and `ze config edit` with `--config-file` and no path, which opens the named file. It moves the last callers of `DaemonAddress` and `DaemonAddressOf`, and deletes both.
   - Depends on: package 4, which moves the caller in `internal/plugins/signal`
   - Files: `internal/component/config/cli/cmd_edit.go`, `internal/component/config/storage/daemonroute`, `internal/plugins/skills/agent_context.go`, `internal/component/cli/sshclient/client.go` and `standalone_credentials_test.go` beside it, whose test then calls the new lookup
   - Tests: `TestEditorStartsDaemonOnlyForThisComputer`, `TestEditorAndClientReadTheSameFile` (its `--config-file` case is red today), `TestNoPromptReachesTheTunnel`
   - Verify: the present tests of `config/cli`, `daemonroute` and `skills` stay green
- **Package 6: `ze connect` and the other readers of the saved default.**
   - Depends on: package 2a
   - Files: `internal/plugins/connect/main.go`, `internal/plugins/init/automatic.go`, `internal/component/config/storage/cli/cmd_backup.go`, `pkg/zefs/keys.go`
   - Tests: `TestConnectAddRefusesATarget`, `TestConnectDefaultTakesATargetName`, `TestConnectRemoveClearsATargetName`, `TestStoreReadersAcceptATargetName`
   - Verify: `add`, `list`, `remove` and `default` for a host with a port answer as before
- **Package 7: config-push.** The key `ssh-target`, the shared client with the agent login, `--all`, the batch file, the build tag of `ze-host`, and the source test of AC-22.
   - Depends on: packages 5 and 8b
   - Files: `internal/appliance/config.go`, `cmd_config_push.go`, `cmd_push.go`, `cmd_init.go`, `internal/le/build/compile/build.go`, and `parity_test.go` beside it, which holds the tags of `ze-host` as a literal
   - Tests: `TestConfigPushThroughItsTarget`, `TestConfigPushRefusesATunnelledAddress`, `appliance-config-push-target.ci`, and `TestRemoteCommandsUseTheSharedConnection`, which is green once this package has moved the last outside caller
   - Verify: the present config-push tests stay green for a device with no `ssh-target`
- **Package 8a: the SSH tunnel.** Gateway login, strict host keys, forward open, closing.
   - Depends on: package 3
   - Files: a new package below `internal/component/cli/sshclient`
   - Tests: `TestTunnelHopsCheckHostKeysStrictly`, `TestEachHopGetsOnlyItsOwnSecret`, `TestGatewayCannotOpenTowardTheComputer`, `TestTunnelClosesWithItsConnection`, `TestSilentFarEndIsBounded` for the gateway, `TestTwoCommandsShareNoTunnelState`, and the cases of a gateway's name in `TestTargetAndGatewayAreNeverThisComputer` (it resolves to this computer) and `TestNameOfATunnelledTargetIsRefused`
   - Verify: works against a library SSH server and against OpenSSH
- **Package 8b: messages, gate and conformance.** The message for each error row and reason code, the shared conformance tests, the word of a missing technology in both readers, and the gate line that links the SSH tunnel into `ze`.
   - Depends on: package 8a
   - Files: the package of 8a, the shared part's package, `internal/component/config`, `internal/component/resolve/cli/offline_dns.go`, `feature-gates.txt`
   - Tests: `TestTunnelErrorsNameHopAndFix`, `TestTunnelMessageFollowsTheReasonCode`, `TestTunnelSecretsStayOutOfOutput`, `TestUnbuiltTechnologyIsRefused`, the conformance tests
   - Verify: a build without the gate answers a command to a target with no tunnel
- **Package 9a: who may open a forward on the hub.** Schema, checks at commit, both channel handlers, the hub's steps 1 to 6 without the counting, the reason codes. The server gets its permission at start.
   - Depends on: the record of C-4
   - Files: `internal/component/ssh`, `internal/component/config/infra`, `internal/component/policy/address_group.go`, `test/parse/firewall-dynamic-group.ci` (it expects the old fix text on the SSH server's `allow-from`, which refuses `dns`, `url` and `country` groups too)
   - Tests: `TestForwardRefusedWhenNotConfigured`, `TestForwardMatchesUserAddressAndPort`, `TestForwardRefusesOwnAddresses`, `TestForwardOwnAddressesInEveryInstance`, `TestForwardStatesExactlyOneSource`, `TestForwardNeedsTheLoginsOwnCheck`, `TestForwardRefusesChangingGroups`, `TestSessionChannelStaysBesideForward`, `TestRFC4254OpenFailureReasonCodes`. Package 9b adds the cases where a permitted open is accepted. Package 10 adds the case of code 4 and the audit record of each refusal.
   - Verify: with no `forward` entry, the server's answer to every other request is unchanged
- **Package 9b: what passes through a forward.** The check of the real ends before the first byte, the relay, the end of data in each direction, independence of the user's sessions: the hub's steps 7 to 9 without the audit and the limits.
   - Depends on: package 9a
   - Files: `internal/component/ssh`, `test/parse`, `test/plugin`
   - Tests: `TestForwardNeverReachesTheHub`, the accepted opens of `TestForwardMatchesUserAddressAndPort`, `TestRFC4254ForwardPassesEOF`, `TestRFC4254ForwardOutlivesTheSession`, `ssh-forward-own-address.ci`, `ssh-forward-never-the-hub.ci`
   - Verify: the comment on `isLocalTransport` states how a forward stays outside it
- **Package 10: limits, audit and metrics of the hub's forwards.**
    - Depends on: package 9b
    - Files: `internal/component/ssh`, `internal/core/audit`
    - Tests: `TestForwardLimits`, `TestForwardIsAudited`, `TestRefusedForwardsAreBounded`, the code 4 case of `TestRFC4254OpenFailureReasonCodes`, the audit records in the tests of package 9a
    - Verify: the present tests of refused logins stay green. Packages 9a, 9b and 10 land in one commit, so no forward is ever unchecked, unbounded or unaudited.
- **Package 11: a commit changes the permission.** Extraction, comparison of compiled permissions, installation, undo and acceptance in `cmd/ze/hub`, the closing of forwards in the SSH server, and the second reading of the permission in the hub's step 8.
    - Depends on: package 10
    - Files: `cmd/ze/hub/main_reload.go`, `cmd/ze/hub/listener_migrate.go`, `internal/component/ssh`
    - Tests: `TestForwardPermissionFollowsCommit`, `TestForwardPermissionReturnsWhenTheCommitFails`, `ssh-forward-permission.ci`
    - Verify: a commit that changes only an address group closes the forward it no longer permits
- **Package 12: the summary of RFC 4254.** Written through the `ze-rfc` skill, for the sections of "RFC Documentation", with the quotes above the code and the tags on the tests of packages 8a, 8b, 9a, 9b and 10.
    - Depends on: the record of C-4, packages 8b and 10
    - Files: `standards/rfc/short/rfc4254.md`, `standards/rfc/extraction/rfc4254.json`, and comments and tags only in the files of packages 8a to 10
    - Tests: the `TestRFC4254...` tests and `TestGatewayCannotOpenTowardTheComputer`, each shown to fail without its behavior
    - Verify: `./le rfc check`
- **Package 13a: end to end, one command.** The three-namespace fixture and the tests that a command goes through the tunnel, alone, and nowhere else.
    - Depends on: packages 4, 8b and 11
    - Files: `internal/test/fixture`, `test/plugin`
    - Tests: `cli-tunnel-ssh-command.ci`, `cli-tunnel-ssh-only-the-command.ci`, `cli-tunnel-ssh-no-fallback.ci`
    - Verify: AC-2's control run reaches the router, and the real run does not
- **Package 13b: end to end, the other uses.**
    - Depends on: packages 5, 6 and 13a
    - Files: `test/plugin`, `test/interop/scenarios/cli-tunnel-openssh`
    - Tests: `cli-tunnel-ssh-interactive.ci`, `cli-tunnel-ssh-status-signal.ci`, `cli-tunnel-ssh-saved-target.ci`, the interop scenario
    - Verify: the scenario passes with OpenSSH as the gateway, and with OpenSSH as the client
- **Package 14a: doctor checks and the operator's pages.**
    - Depends on: packages 7 and 13b
    - Files: the shared part's package, `internal/component/ssh`, and the pages of the table "Public Pages"
    - Tests: `TestConnectDoctorReportsTunnelProblems`
    - Verify: each example of the new guide page is accepted by `ze config validate`
- **Package 14b: the architecture pages.** Rows 2, 7, 10, 12 and 14 of the documentation table, except the guide pages that package 14a writes.
    - Depends on: package 14a
    - Files: the pages those rows name
    - Tests: none, prose only
    - Verify: each page that the command of row 16 lists was read again and agrees with the code

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every row of the command table was run against a tunnelled target |
| Correctness | No path from a tunnel error to a direct connect, a DNS lookup of the target, a probe or an offline answer |
| Naming | `connect`, `tunnel`, `target` and `forward` read the same in the YANG, errors, doctor codes and pages |
| Data flow | The shared part imports no technology and names none |
| Operator errors and doctor codes | Every row of the error table is an `opererr` error with its fix last |
| Rule: `ai/rules/config.md` | Each `source-address` is stated, none defaulted |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Shared part and SSH technology | `./le go symbols list path` on the new packages |
| One product caller of `NewClientConn` | `TestRemoteCommandsUseTheSharedConnection` |
| Hub forwarding | `test/plugin/ssh-forward-permission.ci` |
| Only the command enters the tunnel | `test/plugin/cli-tunnel-ssh-only-the-command.ci` and its control run |
| Pages | `features/remote-command-tunnel.md` and `docs/guide/remote-command-tunnel.md` exist |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Forward requests hold a name and two ports from the network: parse the address strictly, refuse a name, bound the length |
| Local rights | No forward reaches the hub itself: not by an unspecified, loopback or own address, in no form and in no network instance, and not by a change between the check and the connect. `isLocalTransport` is false for the near end of every forward. |
| Names | No saved name is looked up. A looked-up name is compared and dialled from one answer. |
| Host keys | Neither exemption of `hostKeyCallback` is reachable from a tunnelled dial |
| Secrets | Passwords are in no flag, log, transcript, error or bundle; the agent is not forwarded |
| Exhaustion | Forward count, connect time, idle time and life are bounded before the connect |
| Authorization | The user comes from the completed login, never from the request |
| Panic boundary | A fault in one forward ends that forward only |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the package that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Read the source under Current Behavior again |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to its package |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata, Current Behavior, Data Flow, census and Design documents complete
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a basis and a validation method

### Goal Gates (MUST pass)
- [ ] AC-1..AC-54 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete, no case deferred
- [ ] The scoped package tests, `./le test functional plugin` and `./le test functional parse` for the named `.ci` files, and the interop scenario pass in the main checkout, run by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), reachable from `ze cli --remote`
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop test with OpenSSH in both directions

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean

## Design Insights
- The tunnel is tied to the connection it carries, not to the command. No caller can then forget to close it, and no caller has to know that it exists.
- A forward from the hub to itself would undo the local-only rule of the stored hash. The comment on `isLocalTransport` states that Ze's server cannot be used this way; packages 9a and 9b keep that true, and 9b updates the comment.
- A host replaced after the credentials were read is how one machine's login reaches another. The credentials value therefore holds its target, and the connection goes to that target only.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One connection point below the SSH handshake | A tunnel argument on each command | A new command gets the tunnel without knowing it |
| A target is chosen by name only, and its address is refused | Match by address also; connect to the address directly | A tunnel the operator did not name must not open, and typing the address must not go around it |
| Target first, then its credentials | Credentials first, then the host | No login can reach a machine it was not stored or typed for |
| A context closes the connection at each step's limit | A deadline on the connection | An SSH channel refuses deadlines |
| Hub permits by user, address list and port | Any address for a permitted user | A stolen login reaches only the machines named |
| Own forward handler | The vendored one | Source address, limits, audit |
| Compile a permission before the commit applies, close forwards after it is accepted | Read the configuration at each open | A failed commit must close nothing, and a removed user must not keep a forward |
| Refuse when `ze.conf` cannot be read | Connect directly | Fail closed |
| A saved name is a configured target or an error | Look the name up in DNS when the file does not have it | The name was saved for a machine behind a tunnel. DNS could lead the command, and its password, to another machine. |
| One name lookup: every answer is compared, and the same answers are dialled | Compare first, then let the dialler look the name up again | A second lookup can give another answer than the one that was checked |
| The hub refuses itself at each open, and checks the real ends of the connection before the first byte | Check the address list at commit only | A listed range can hold the hub, an unspecified address leads to it, and an address can become the hub's own later |
| `ssh-target` in the device entry of an appliance | Match `device.address` with a target; put a tunnel's name in the device entry | The operator names the target, as for every other command, and `device.address` stays the HTTPS address |
| One reason code for each refusal of a forward | Send code 1 for all; let the client read the server's text | The client can tell the operator what to fix without printing text that a hostile gateway chooses |
| Keep the word of a missing technology in the client's reader | Keep its settings in every build and refuse their use | The decision of 2026-10-12: a feature's settings do not exist in a build without it |

## Known Limitations
- Two sites that use the same private address and port cannot both be targets of one `ze.conf`. `known_hosts` could not tell the two machines apart.
- `appliance push` sends an image over HTTPS to the web port. It is not a command connection and does not use the tunnel.
- The hub opens forwards from its default network instance.
- An OpenSSH gateway applies its own permissions. The guide shows how to limit an account to one address and port there; Ze cannot enforce it.
- A typed name that is not configured is a DNS name, as today. When the target was removed from `ze.conf`, or another file is read, Ze cannot know that the name once had a tunnel. The host key check of that machine still applies.
- A hub cannot see a target that sends the connection back to the hub, for example a router that forwards a port. The hub's services then see that router's address, never a local caller.
- The list of the hub's own addresses holds the addresses of its interfaces. An address that a Linux `local` route for a prefix (AnyIP) or a NAT rule on the hub leads to the hub itself is not in it. A `forward` that lists such an address can open a connection to a service of the hub. That connection arrives from an address that is not loopback (the hub's step 7), so it gains no local rights, and the service asks for its own login.

## RFC Documentation (Scope: protocol)

RFC 4254, text in `standards/rfc/full/rfc4254.txt`. The vendored library reads
and writes the messages. Ze's own handler decides the answers, so the summary
marks the implementation as shared by both. Each quoted sentence goes above the
code that follows it.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| 4254, 7.2, "The receiving side must decide whether to allow the forwarding." | No `forward` entry: every request is refused with code 1 | `environment ssh forward` permits named users, addresses and a port | `TestForwardRefusedWhenNotConfigured`, `TestRFC4254OpenFailureReasonCodes` | `TestForwardMatchesUserAddressAndPort` |
| 4254, 5.1, "then the 'reason code' MUST be 0x00000003" | A channel type that the server does not know is refused with code 3, by the library | none: no setting changes the known types | `TestRFC4254OpenFailureReasonCodes` | none |
| 4254, 5.1, "the client software should take the precautions discussed in [SSH-ARCH]" | Ze's client does not show the text of a gateway | none | `TestTunnelMessageFollowsTheReasonCode` | none |
| 4254, 5.3, "It is RECOMMENDED that all data sent before this message be delivered to the actual destination, if possible." | The end of data in one direction is passed on after the data, and the other direction continues | `max-time` and a removed permission end both directions | `TestRFC4254ForwardPassesEOF` | `TestForwardLimits`, `TestForwardPermissionFollowsCommit` |
| 4254, 7.2, "Forwarded TCP/IP channels are independent of any sessions" | A forward stays open when the user's session ends | the limits above | `TestRFC4254ForwardOutlivesTheSession` | `TestForwardLimits` |
| 4254, 7.2, "The 'host to connect' may be either a domain name or a numeric IP address." | Ze's client sends an address. A Ze hub refuses a name, by the decision that 7.2 gives it, because a name could change its address after the check | none | `TestRFC4254OpenFailureReasonCodes` | none |
| 4254, 7.2, "Implementations MUST reject these messages unless they have previously requested a remote TCP/IP port forwarding with the given port number." and "Client implementations SHOULD reject direct TCP/IP open requests for security reasons." | Ze's client asks for no remote forwarding, and rejects every channel that a gateway opens | none on a tunnel | `TestGatewayCannotOpenTowardTheComputer` | none |
