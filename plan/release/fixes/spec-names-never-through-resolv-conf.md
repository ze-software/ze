# Spec: names-never-through-resolv-conf

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Ze must never use `resolv.conf`, by the ruling of 2026-12-14. Today most names that Ze resolves go through that file, so a server the operator never named to Ze can choose the RADIUS server or the VPN peer |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-outbound-source-address-explicit.md`, then `plan/release/fixes/spec-no-built-in-servers.md`, then this spec. The first gives the shared dialer a source, adds the shared UDP helper, and makes each `system name-server` an entry with a source address. The second makes `ze resolve irr` and `ze resolve peeringdb` refuse without a server, and this spec writes the final text of both refusals (section 4). Neither changes a name lookup. This spec owns every one, and until it lands the dialer looks names up as today |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-23 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A RADIUS server is written as `radius.example.net`. Ze has its own DNS client,
and `system name-server` tells it which servers to ask. Ze does not use them
here. It asks Go's default resolver, which reads the host's `/etc/resolv.conf`
and asks the servers written there. The same happens for IPsec peers, probes,
downloads, `ze doctor` and most other names.

After this work every name that Ze resolves goes through one lookup. The lookup
asks Ze's own DNS client and nothing else. With no DNS server, the name is
refused and the message says what to type. A check on the source refuses a new
caller that goes around the lookup.

Thomas's words, from `plan/records/ruling-appliance-no-resolv-conf.md`:

| # | Words | How received |
|---|-------|--------------|
| 1 | "we should NEVER use resolv.conf" | voice-transcribed, 2026-12-14 |
| 2 | "it was part of the design, you can write it for other program to use but ze itself must not use it" | voice-transcribed, 2026-12-14 |

Everything else in this spec is an agent's design. The agent reads "never" as
covering the commands an operator runs on their own computer, such as
`ze cli --host router1`.

## Required Reading

### Architecture Docs

- [ ] `plan/records/ruling-appliance-no-resolv-conf.md` - the ruling and its five consequences
  → Decision: Ze never reads or uses `resolv.conf`, on any platform. It may write one for other programs.
  → Constraint: with no server Ze fails closed. An offline command takes its server from an option.
- [ ] `docs/architecture/resolve.md` - the hub's DNS client, the server selection, the ruling as a decision row
  → Constraint: one resolver and one cache for the hub. A plugin asks the hub.
- [ ] `docs/features/dns-resolver.md` - where the router's servers come from, and the offline commands
- [ ] `docs/architecture/config/yang-config-design.md` - no built-in server, the source address of each server
  → Constraint: Ze offers no DNS server of its own when none is configured.
- [ ] `docs/architecture/module-tiers.md` - what `internal/core` may import
  → Constraint: a core package holds the registration, and the component that owns the client registers into it.
- [ ] `docs/architecture/container/network.md` - what a container inherits
- [ ] `docs/architecture/fleet-config.md` - the first start of a managed device, the freeze of its configuration while it follows a hub, and the hold after it leaves
- [ ] `docs/architecture/exabgp-bridge.md` - what each value of ExaBGP's `log.destination` means, by version ("Facts")
  → Constraint: only a value that begins with `host:` names a syslog server.
  → Constraint: ExaBGP removes the quotes round every value, and `log.enable` false turns its log off.
- [ ] `docs/architecture/config/environment.md` - Go's syslog client ("Facts"), and how a configured value becomes a variable
- [ ] `docs/architecture/hub-architecture.md` - the start order
- [ ] `ai/doors/system.md` - the contracts every change meets
- [ ] `ai/rules/planning.md`, `ai/rules/spec-no-code.md`, `ai/rules/writing.md` - how this spec is written
- [ ] `plan/release/fixes/spec-outbound-source-address-explicit.md` - the parent
  → Constraint: a name server with no source address is not asked. A server written as a name is dialed only at addresses of its source's family.
- [ ] `plan/release/fixes/spec-no-built-in-servers.md` - the sibling: which servers a `ze resolve` command may contact. It leaves the names to this spec

### Key insights

- Go's resolver opens `/etc/resolv.conf` even when it is given a function that dials another server. A custom Go resolver therefore cannot satisfy the ruling. Read in Go's source, with the lines in `docs/architecture/resolve.md`, "Facts".
- On macOS Go asks the system's resolver and never calls such a function, unless the resolver is told to prefer Go's own code.
- A Go dialer that is given a name and no resolver uses the default one. So does every HTTP client on the default transport.
- Vendored code asks for names too. Three packages build a resolver of their own, which a change of Go's default resolver does not reach. A shipped command reaches one of them: the filter of `show capture interface`. Others ask Go's default resolver, and `ze appliance build` reaches one of those: gokrazy's packer looks up the name of the build machine.
- A listener given a name asks Go's default resolver as well: `ze update serve --listen`, `update serve start listen`, and `localhost` for the profiling server.
- While a device follows a hub, its store refuses every configuration change an operator makes on it. A fix that is only a `set` line cannot be typed there.
- The hub already answers names for plugins, through one registration. It is the mechanism to extend.
- Two of the project's own labs depend on the defect. The IPsec lab and the home lab mount a `resolv.conf` into Ze's container, because Go's resolver reads it (`docs/architecture/testing/interop.md`).

## Current Behavior (MANDATORY)

**Source files read:**

- [ ] `internal/core/network/network.go` - `RealDialer` builds a Go dialer with no resolver, so a name goes to Go's default one
- [ ] `internal/core/probe/icmp.go` - `ResolveTarget`: ping, traceroute and the probe rounds ask Go's default resolver
- [ ] `internal/core/fetch/fetch.go`, `internal/core/fetch/tftp.go` - downloads use the default transport; TFTP resolves the server with Go
- [ ] `internal/core/diagnostic/doctor_probe.go` - `DoctorTCPReachable`, `DoctorHTTPReachable`: a plain dialer and the default transport
- [ ] `internal/core/slogutil/syslog.go`, `internal/core/crashlog/crashlog.go` - Go's syslog dial with the text of the `destination` leaf
- [ ] `internal/core/dnssource/follow.go` - `Follower`: how a consumer follows the servers the router uses
- [ ] `internal/core/certpath/connection.go` - `EnforceDefaultTransport`: changes Go's default transport once, at the start of a program
- [ ] `internal/component/radius/client_write.go` - `resolveRequestAddress`: a server written as a name asks Go's resolver
- [ ] `internal/component/ike/engine/respond_names.go`, `internal/component/ike/engine/cycle_addr.go` - `lookupNameFn` and `resolveRemoteFn`: the same for the peers Ze answers and the peers it calls
- [ ] `internal/component/ike/engine/certurl.go`, `internal/component/ike/engine/postauth_revocation.go` - `certURLClient` and `ocspClient` have a transport of their own. The first refuses a denied address when it connects
- [ ] `internal/component/l2tp/plugins/authradius/register.go` - `lookupIPAddr`, `resolveCoAHost`: the addresses allowed to send CoA requests, with a budget of 750 ms
- [ ] `internal/component/command/pipe_resolve.go` - `ReverseLookup` falls back to Go's resolver when none is set
- [ ] `internal/component/resolve/cmd/show_dns.go` - `dnsLookupStdlib`: the same fallback for `show dns lookup`
- [ ] `internal/component/resolve/dns/resolver.go` - `Resolver`: with no server it answers "no DNS server configured"
- [ ] `internal/component/resolve/cli/local_servers.go` - `localServers`: an offline `ze resolve` uses the option it was given and no other server
- [ ] `internal/component/config/system/doctor.go` - `dnsServerResponds`: a Go resolver aimed at one server, which still opens the file
- [ ] `internal/component/config/system/resolv.go` - `Resolvers`: the servers the router uses, configured or learned, and their publication
- [ ] `internal/component/config/archive/archive.go`, `internal/component/mcp/as_metadata.go`, `internal/mrt/reader.go` - HTTP clients that dial the name of a URL
- [ ] `internal/component/config/cli/cmd_edit.go`, `internal/component/cli/sshclient/answer.go`, `internal/component/cli/sshclient/ai_relay.go` - an operator's command connects to `--host`
- [ ] `internal/component/tacacs/client.go`, `internal/component/managed/client.go` - give a name to `RealDialer`
- [ ] `internal/component/support/collect_linux.go` - `collectDNSInfo` copies the host's `resolv.conf` into the support archive
- [ ] `internal/component/hub/yang/ze-hub-conf.yang` - `environment log destination`: free text, default `stdout`
- [ ] `internal/plugins/addressgroup/fetch.go` - already resolves through the hub and dials the address. The pattern to generalize
- [ ] `internal/plugins/container/network/resolver.go` - `readHostResolvers`: a container inherits the servers of the host's file
- [ ] `internal/plugins/container/registry/client.go` - an HTTP client with its own transport
- [ ] `internal/plugins/diag/cmd/tcp_check.go`, `internal/plugins/ntp/query.go` - plain Go dialers given a name
- [ ] `internal/plugins/diag/cmd/capture_interface_linux.go` - `compileBPF` gives the text of the filter to a vendored package, which looks up a host name with a resolver of its own. It asks the host's DNS server, and a name that does not resolve is refused with "unknown host"
- [ ] `internal/exabgp/migration/env.go` - `ParseExaBGPEnv` keeps the quotes and the comment of a value, and `MapEnvToZe` writes ExaBGP's `log.destination` unchanged, with no `log backend`. `log.enable` becomes a comment that says it is not supported
- [ ] `internal/core/slogutil/slogutil.go` - `applyLogConfigTo` sets a log key, in Ze's own environment, only while it is unset. A logger keeps the handler that `createHandler` built for it
- [ ] `internal/component/cli/model_commands_commit.go`, `internal/component/web/editor_commit_window.go` - the answer of a commit is built after the reload, and `AppendCommitWarnings` adds each warning to it
- [ ] `internal/plugins/rsvpte/register.go` - `installLocked` and `routerIDDoctorFindings` report a router-id that needs a restart, in the log and in `ze show doctor`
- [ ] `internal/component/config/register_syslog_zone.go` - already checks the `destination` leaf, for the zone of an IPv6 address
- [ ] `cmd/ze/hub/service_web.go` - `runWebOnly` calls `newResolvers` with no server
- [ ] `internal/plugins/skills/agent_context.go`, `internal/core/vrfnet/vrfnet.go` - two more plain Go dialers. The second has no caller in a shipped program
- [ ] `internal/plugins/flowexport/sender.go` - takes addresses only, so nothing changes
- [ ] `internal/plugins/init/main.go` - `ze init --managed` stores the hub as `host:port` and checks nothing else about it
- [ ] `cmd/ze/ze_core_start.go` - `cmdStartManaged` calls `fetchInitialConfig` before it runs the hub
- [ ] `cmd/ze/hub/main.go`, `cmd/ze/hub/main_system.go` - `newResolvers` and `registerPluginDNSResolver` run before the plugins start
- [ ] `pkg/plugin/rpc/bridge.go`, `pkg/plugin/sdk/sdk_engine.go`, `pkg/plugin/sdk/sdk.go` - `RegisterDNSResolver`, `ResolveDNS`, and the dial of a forked plugin to the hub
- [ ] `cmd/ze/pprof.go` - `isLocalhostPprof` accepts 127.0.0.1, ::1 and `localhost`, and Go's HTTP server then listens on that text
- [ ] `internal/plugins/update-cmd/cmd/serve.go`, `internal/plugins/update-cmd/cmd/serve_daemon.go` - `validateUpdateServeListen` checks the form `host:port` and the port. A name is accepted, and the listener looks it up
- [ ] `internal/appliance/gok_execute.go` - `ExecuteGok` runs gokrazy's packer inside `ze appliance build`. The packer looks up the machine's own name, and warns that DNS may be broken when that fails
- [ ] `internal/component/config/storage/freeze.go` - `ErrConfigFrozen` refuses an operator's change on a device that follows a hub, with the fix `request fleet disable`. `OwnConfigFrozen` says whether that holds
- [ ] `internal/component/managed/cmd_fleet.go` - `request fleet disable` needs no hub. `request fleet enable` starts the hub client with no restart in a daemon that started managed
- [ ] `internal/le/arch/ifaceresolution/ifaceresolution.go` - a source check with an allow list, the shape to copy
- [ ] `.golangci.yml` - `forbidigo` is switched off under `cmd/`

**Behavior to preserve:**

- A server written as an address is reached with no lookup.
- `localhost` and the names of `/etc/hosts` resolve. That file contacts nobody.
- One resolver and one cache serve the hub and every plugin.
- Each caller keeps its deadline, its certificate checks, its source address and its network instance. `certURLClient` still refuses a denied address when it connects.
- `system dns resolv-conf-path` still writes a file for other programs.
- `./le` and the test harnesses keep using the developer machine's resolver (section 8).
- A capture filter still takes port names such as `bgp`, and hardware addresses. Neither is a DNS question.
- A device that follows a hub still refuses a local change, and one whose configuration differs from the hub's copy still holds. This spec adds no way past either.

**Behavior to change:** every row of "The complete list of places", in "The design", what `ze exabgp migrate --env` makes of `log.destination` and `log.enable`, and what Ze says when a changed log destination needs a restart (section 6). What that command makes of every other key stays as it is.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| DNS client of the hub | `cmd/ze/hub/main_system.go`, `newResolvers`; `internal/component/resolve/dns`, `Resolver` | Asks the configured or learned servers, and caches | Extends: it answers every name of the daemon |
| Registration for plugins | `pkg/plugin/rpc/bridge.go`, `RegisterDNSResolver`, `GetDNSResolver` | The hub registers its client, and the plugin server answers a plugin with it | Replaces: the registration moves to `internal/core/network`, so that the dialer reads it too. The old pair is deleted, and one registry stays |
| Lookup of a forked plugin | `pkg/plugin/sdk/sdk_engine.go`, `ResolveDNS` | Asks the hub | Extends: the SDK registers it as the lookup of the plugin's process |
| Shared dialer and UDP helper | `internal/core/network/network.go`, `RealDialer`; the parent spec, section 2 | Bind a source and a network instance | Extends: a name goes through the lookup first |
| Change of the default transport | `internal/core/certpath/connection.go`, `EnforceDefaultTransport` | One call at the start of `main` reaches every client on the default transport | Extends the idea: a second call beside it sets the dial function |
| Servers the router uses | `internal/core/dnssource/follow.go`, `Follower` | The DHCP server and the LAN resolver follow the selection | Uses it unchanged for the container network |
| Source check with reasons | `internal/le/arch/ifaceresolution` | Refuses a call pattern outside an allow list, and fails when it scans too few files | A new check copies the shape. The rule differs, so the code is not shared beyond the scan |
| `forbidigo` lint | `.golangci.yml` | Refuses named identifiers | Does not apply: it is off under `cmd/`, and it cannot refuse a dialer because it has no resolver |
| Check of the syslog destination | `internal/component/config/register_syslog_zone.go` | Refuses a zone that names no usable interface | Extends: the same check refuses a name |
| Report of a setting that needs a restart | `internal/plugins/rsvpte/register.go`, `installLocked`, `routerIDDoctorFindings` | A warning in the log with a code, both values and the fix, and a finding in `ze show doctor` | A new report copies the form for the log destination. The code is not shared: that one belongs to the plugin and reads its engine |
| Warnings of a commit | `internal/component/cli/model_commands_commit.go`, `AppendCommitWarnings` | Adds each warning to the answer, in the SSH editor and in the web interface | Extends: one function gives both the warning about the log destination |
| `--server`, `--name`, `--token` of a managed start | `cmd/ze/ze_core_dispatch.go`, `zeParseGlobalFlags` | Options before the command set a registered variable | Extends: `--dns-server` joins them |
| Freeze, hold and adoption of a managed device | `docs/architecture/fleet-config.md`, "The freeze"; `docs/guide/fleet-config.md`, "End the Hold" | Refuse a local change until the device leaves the fleet, and apply nothing from the hub while the two copies differ | Uses them unchanged: the fix that Ze prints on such a device goes through them |
| Patch of gokrazy's packer | `internal/le/vendorpatch/patches`, the packer patch | Makes the packer return its errors to Ze, and is applied to `vendor` | Extends: the same patch removes the packer's lookup of the machine's own name |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| standards/rfc/full/rfc5176.txt | 6.1.  Authorization Issues | l2tp/plugins/authradius | "A Dynamic Authorization Server MUST silently discard Disconnect-" | agrees | An address that no lookup gave is not a trusted source, so its packets are discarded |
| standards/rfc/full/rfc7950.txt | 7.6.1.  The leaf's Default Value | hub | "is the value that the server uses if the" | agrees | The default `stdout` of the syslog destination is removed, because Ze cannot use it as an address |
| docs/architecture/container/network.md | Config | container | "followed by non-loopback `nameserver` entries from `/etc/resolv.conf`" | departs | A container without its own servers gets those the router uses. The host's file is not read |
| docs/architecture/module-tiers.md | The three tiers | internal/core | "Invert upward dependencies through core-leaf registries" | agrees | `internal/core/network` holds the registration, and the hub registers its client |
| docs/architecture/fleet-config.md | Roles | init | "The hub address and the secret may be left empty" | agrees | Kept. A hub written as a name also needs a DNS server, and `ze init` asks for it |
| docs/architecture/fleet-config.md | The freeze | init | "While `meta/instance/managed` is `true`, the store refuses an operator's" | agrees | The correction of a managed device first leaves the fleet, commits, and then rejoins (section 5). Nothing is committed past the freeze |
| docs/architecture/testing/interop.md | The IPsec name server | ike/engine | "Ze asks this server and nothing else." | departs | The statement stays true, and its means changes: `system name-server` names the server, and the mounted file becomes a decoy |
| docs/architecture/resolve.md | Design decisions | resolve | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources (DHCPv4, DHCPv6, PPPoE IPCP, RA RDNSS) through the in-memory registry (or explicit `--server` / `--dns-server` for offline `ze resolve`). `system dns resolv-conf-path` exists solely as an opt-in output writer for other programs on non-appliance Linux hosts, defaults to empty (disabled), is compiled out on the appliance (`ze_appliance`), and startup preparation performs no file read or write." | departs | The ban on the file stands, and this spec makes the code obey it. The list of places a DNS server may come from grows by two: `--dns-server` for every command without a daemon, and the server that `ze init --managed` stores for the first start |
| docs/architecture/resolve.md | Facts | fact section 2 rests on | "Three vendored packages that Ze links build a `net.Resolver` of their own, which a replaced `net.DefaultResolver` does not cover. The packet filter compiler is reached, by `show capture interface` with a filter that names a host by its name. The gRPC resolver builds one only for a target that names its own DNS server, and otherwise uses `net.DefaultResolver`. The Google metadata client is reached only with Vertex AI credentials, which no caller in Ze configures. A fourth package, the MCP SDK, uses `net.DefaultResolver`." | agrees | The guard does not reach these three, so the source check lists each one, and Ze refuses a name in the capture filter before the first is called |
| docs/architecture/resolve.md | Facts | fact section 2 rests on | "Four more vendored packages that Ze links use `net.DefaultResolver`. gokrazy's packer is reached: `ze appliance build` runs it, and it looks up the name of the build machine. The AWS configuration loader looks up the host of a credential endpoint, which runs only with Bedrock credentials, and no caller in Ze configures them. The NTP library resolves its server only when the caller gives no dialer, and Ze gives one. The WireGuard control library parses the endpoint that a userspace device answers, which is an address and never a name." | agrees | The packer loses its lookup. The other three are exceptions of the source check, each with that reason |
| docs/architecture/resolve.md | Facts | fact section 2 rests on | "A listener that is given a name asks `net.DefaultResolver` for its address. This holds for `net.Listen`, for a `net.ListenConfig`, and for `ListenAndServe` and `ListenAndServeTLS` of Go's HTTP server, which call `net.Listen` with the text they were given." | agrees | The shared listener refuses a name, and the source check refuses a listener opened outside it |
| docs/architecture/resolve.md | Facts | fact section 1 rests on | "Go's reader of `/etc/hosts` is not exported. Only the resolver calls it, so no program can use it without the resolver that opens `/etc/resolv.conf`." | agrees | Ze reads `/etc/hosts` with its own code |
| docs/architecture/resolve.md | Facts | fact section 1 rests on | "Go's dial of a UDP address opens a socket and sends no packet. It answers no error when nothing at the address listens, so a caller learns nothing about the address from the dial." | agrees | A caller that sends UDP uses the first address, and IPv4 stands first |
| docs/architecture/resolve.md | Facts | fact risk R-5 rests on | "When a name has addresses of both families, Go's TCP dial tries the family of the first address, and after a short delay the other one in parallel. The first connection that opens is used." | agrees | Ze tries the addresses in order, and gives each a share of the deadline |
| docs/architecture/resolve.md | Facts | fact section 3 rests on | "The packet filter compiler refuses a host name that does not resolve with the text "unknown host". It takes a port name from the machine's own list, and reads a hardware address as text. Neither asks the network." | agrees | Ze refuses a host name before the compiler sees it. Port names and hardware addresses stay |
| docs/architecture/resolve.md | Facts | fact section 3 rests on | "gokrazy's packer looks up the name of the build machine for a warning only. It keeps the error and drops the addresses. After the build it prints that DNS may be broken when the lookup failed, and builds nothing from the answer." | agrees | The lookup and the warning can go without a change to the image |
| docs/architecture/resolve.md | Facts | fact section 2 rests on | "No shipped program links the MCP SDK, whose login code uses `net.DefaultResolver`. Outside the SDK itself, only `gopls` imports it, a development tool that `tools.go` keeps in `vendor`." | agrees | The SDK needs no exception, and the source check fails if a shipped program starts to link it |
| docs/architecture/resolve.md | Facts | fact the source check rests on | "The linter `forbidigo` compares its patterns with the text of names and of selectors such as `net.Dialer`. A struct value that leaves a field out has no such text, so it cannot refuse a dialer because it has no resolver." | agrees | A check of Ze's own is written |
| docs/architecture/appliance/gokrazy-build-pins.md | Facts | fact section 6 rests on | "The pinned runtime's `supervise` starts a program that ended as a new process, except after status 0 or status 125, which both stop it. It builds the environment from the one configured for the program, or from its own when none is configured, and adds `HOME`, and `PATH` and `USER` when they are not set. The first start also gets `GOKRAZY_FIRST_START`. Nothing that the ended process had set in its own environment reaches the new one." | agrees | `request restart` ends Ze with status 75, so on an appliance the new Ze reads the log settings from its configuration |
| docs/architecture/hub-architecture.md | Facts | fact section 6 rests on | "systemd starts a service again when its main process ends with a status listed in `RestartForceExitStatus`, whatever `Restart` says. It assembles the environment of each process it starts from its own configuration, the unit file, the files the unit names and PAM. What the ended process had set in its own environment is not one of these sources." | agrees | Ze's unit lists status 75, so the new Ze reads the log settings from its configuration, unless the unit sets the variable |
| docs/architecture/config/environment.md | Facts | fact section 6 rests on | "The syslog client of Go 1.27.5's standard library, `log/syslog`, takes no source address: `Dial` receives a network, a remote address, a priority and a tag, and the connection is opened with `net.Dial`, which lets the operating system choose the local address." | agrees | `net.Dial` also looks a name up with Go's resolver, so a syslog destination is an address |
| docs/architecture/exabgp-bridge.md | Facts | fact section 6 rests on | "Only `host:<location>` in ExaBGP's `log.destination` names a syslog server, and the help text of 4.2, 5.0 and 6.0 says so. 6.0 sends to it over UDP: it keeps a port written after the address, takes 514 without one, and needs brackets round an IPv6 address that has a port. With a location it cannot use, 6.0 warns and logs to stdout. 4.2 always sends to port 514 and reads all the text after `host:` as the host, so a written port breaks the address. 5.0 sends nothing: it writes to a file with the name `host:<location>`." | agrees | Only such a value becomes a syslog destination of Ze, and its port is kept, as in 6.0 |
| docs/architecture/exabgp-bridge.md | Facts | fact section 6 rests on | "The other values of ExaBGP's `log.destination`: `stdout`, the default, and `stderr` are streams, and `syslog` is the local syslog daemon. An address, a name or `localhost` without `host:` is a file of that name in 4.2, and a warning and then stdout in 5.0 and 6.0. An empty value is the local syslog daemon in 4.2, and a warning and then stdout in 5.0 and 6.0. `file:<path>`, and a value that begins with `/` or `~`, is the file at that path in 5.0 and 6.0. The letter case counts: `STDOUT` and `HOST:` are none of these." | agrees | The streams and `syslog` become the same `log backend`. An address, a name or `localhost` alone, and a file, get no backend and no destination. An empty value gets `backend stdout`, as in 6.0 |
| docs/architecture/exabgp-bridge.md | Facts | fact section 6 rests on | "ExaBGP reads its environment file with Python's configparser, and one rule holds for every key. The section is `[exabgp.<name>]`, where the letter case counts. In the key it does not. The first `=` or `:` ends the key. A line that begins with `#` or `;` is a comment. A line indented deeper than the key above it continues that key's value. From the value ExaBGP removes the space around it, then every `'` and `"` at either end. The files ExaBGP writes itself hold text in single quotes, and with the default settings the file that 6.0 writes holds `pid = ''`." | agrees | The quotes and the space are removed from `log.destination` and `log.enable`. The rest of the file is read as today, and the owned journal row records the difference |
| docs/architecture/exabgp-bridge.md | Facts | fact section 6 rests on | "A `#` after a value in ExaBGP's environment file starts a comment in 6.0 only, when a space stands before it. 6.0 cuts the value there before it removes the quotes, so it cuts inside quotes too. 4.2 and 5.0 on Python 3 keep the text as part of the value. A `;` after a value is part of it in all three on Python 3." | agrees | The two log values follow 6.0, as the table does |
| docs/architecture/exabgp-bridge.md | Facts | fact section 6 rests on | "ExaBGP 4.2 removes the space at both ends of the text after `host:` in `log.destination`, so `host: 192.0.2.1` and `host:192.0.2.1` name the same syslog server." | agrees | Ze removes that space too |
| docs/architecture/exabgp-bridge.md | Facts | fact section 6 rests on | "A key that ExaBGP's environment file does not hold keeps its default: `log.enable` is true, and `log.destination` is `stdout`. A key with nothing after the `=`, or with quotes alone, is an empty value and not the default. A boolean is true for `1`, `yes`, `on`, `enable` and `true`, in any letter case, and false for every other text, the empty one included." | agrees | An absent destination and an empty one have a row each, and `log.enable` is read this way |
| docs/architecture/exabgp-bridge.md | Facts | fact section 6 rests on | "Only `log.enable` turns ExaBGP's log off. With it false, 4.2 opens no destination, and still prints the lines of the sources that have no topic key to its standard output. 5.0 and 6.0 open it, 6.0 sends nothing its programs log, and 5.0 still sends the lines of the sources that have no topic key. `log.all`, `log.level` and the topic keys choose lines and never turn the whole log off, and `log.all` does not bring back a log that `log.enable` turned off." | agrees | With `log.enable` false the command writes no backend, destination or source, and a comment gives the reason. No other key has that effect |
| docs/features/dns-resolver.md | Design decisions | config/system | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources (DHCPv4, DHCPv6, PPPoE IPCP, RA RDNSS) through the in-memory registry (or explicit `--server` / `--dns-server` for offline `ze resolve`). `system dns resolv-conf-path` exists solely as an opt-in output writer for other programs on non-appliance Linux hosts, defaults to empty (disabled), is compiled out on the appliance (`ze_appliance`), and startup preparation performs no file read or write." | departs | The same row, and the same two additions |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Ze has no built-in server. It contacts no outside service" | agrees | With no DNS server the name is refused. No server is supplied |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Completion lists the well-known public DNS servers" | agrees | Not touched: `spec-no-built-in-servers.md` does it |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Every service that contacts a configured server states the source address of its packets" | agrees | The lookup changes the name into an address and keeps the source the caller gives |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The source address of the row above is set on each server, not once for the service" | agrees | DNS queries leave from the source of the `system name-server` entry |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Only the name of the peer is concerned here |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | One leaf changes, in one place |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed YANG has a new hash |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is committed |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The interactive CLI and config editor follow shell key conventions" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The settings a client gives feature X" | agrees | No feature gains a setting outside its owner |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "offers adoption when it opens" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The adoption offer is by identity (account and origin)" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Adopting requires the `config set` permission" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The config editor's session verbs are verb first" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The allow and deny source lists of a service are checked by the service itself" | agrees | The CoA list keeps its check. Only the lookup of its names changes |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "is Ze's one named list of addresses and prefixes" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "may stand alone in any address list and means nobody" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A deny, drop or reject rule whose own address list is the literal" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "is superseded where it refuses a blocking rule naming a group" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Every named definition a config references by `@name` lives under `policy`" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "An address group names each source of its members by the form of its entries" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A list may name a defined empty group alongside other members" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A nonempty group with no address of the table" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The longest matching prefix wins across service" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Equal-length matches on both service lists deny access" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A management access change that would lock out the committing session" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "An address group has at most one membership source among" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "accepts HTTP and HTTPS without a scheme warning" | agrees | The `url` download keeps its rule, and its name goes through the shared lookup |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Refuse inversion on an empty placeholder" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "address-pair-group <name>" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| docs/architecture/address-group-owner.md | Design decisions | addressgroup | "with an address group: a list fed by DNS names" | agrees | Such a group keeps asking the hub, with the time each answer stays valid |
| docs/architecture/address-group-owner.md | Design decisions | addressgroup | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | With no DNS server Ze starts, and each feature that needs a name reports it |
| docs/architecture/core-design.md | Design decisions | internal/core | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No essential service resolves a name to start |
| docs/architecture/core-design.md | Design decisions | internal/core | "ze keeps only the management plane running" | agrees | A failed lookup fails no plugin at boot |
| docs/architecture/core-design.md | Design decisions | internal/core | "Keep existing plugin failure handling" | agrees | Kept |
| docs/architecture/core-design.md | Design decisions | internal/core | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "are BGP engine steps compiled into" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "explicit next-hop sets" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Explicit next-hop addresses in" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Each plugin registers its own implied entry in" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "reaches the peers without the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "Login form + session cookie" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "Gate the JSON API under the same per-user authentication" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "Enforce each authenticated user's RBAC profile" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "A browser that presents no credential to the web UI" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "The shared-secret authentication mode" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "The looking glass is a public service" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | config/cli | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "a command path names the subject and stops" | agrees | No command path changes |
| docs/architecture/api/commands.md | Design decisions | command | "It may narrow that answer, extend it, transform it" | agrees | The `resolve` pipe still adds names to an answer, and is refused when it has no resolver |
| docs/architecture/api/commands.md | Design decisions | command | "reserve storage for its restart marker before it is needed" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "a record holding scalar keys beside a nested list renders" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "are retired into `show bgp`" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "are declarative through configuration editing" | agrees | The daemon's DNS servers stay in the configuration |
| docs/architecture/api/commands.md | Design decisions | command | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Each operational subject owns one rich, logically nested data tree" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "are standard pipe commands across subjects" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "fits the terminal horizontally" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Identity-keyed maps no longer exist in" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Carry both fields with distinct meanings on all five" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "declares one default selector: one of its" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "When the one word typed after a command names a view that command registers" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A word left over after a command's declared grammar" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Every command declares, for each of its" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "key has the BGP address family as its type" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | A name that worked through the host's file is refused with no transition |
| docs/architecture/api/commands.md | Design decisions | command | "A command may not register a view" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A configured object whose name is the word of a child command" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "is an IP form and only an IP form" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "The BGP peers are their own subject" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "answers the peer rows themselves, a list, not the overview record" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "the state cell of each peer of" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A transition row of" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key is added |
| docs/architecture/api/commands.md | Design decisions | command | "the default key is `name`" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "selects peers in remote AS 65001" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "selects a configured name only" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A named commit holds announcements through its own action" | agrees | Not touched |
| docs/architecture/aaa-tacacs.md | Design decisions | radius, tacacs/cli | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | A server whose name does not resolve is handled as an unreachable one, as today |
| docs/architecture/plugin/plugin-system.md | Design decisions | pkg/plugin | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A program in query mode registers no lookup, because it contacts nobody |
| docs/architecture/plugin/feature-gates.md | Design decisions | cmd/ze | "is a dependent gate of `ze_bgp`" | agrees | Not touched |
| docs/architecture/plugin/feature-gates.md | Design decisions | cmd/ze | "Every shipped optional feature is default-on and compile-out-able" | agrees | The lookup is no feature. A build without the hub's client refuses every name |
| docs/architecture/plugin/rib-storage-design.md | Design decisions | command | "The RIB owes no order between different prefixes it sends together" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start waits for DNS |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze | "Start eligible routing protocols in ascending order of configured" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze | "Start configured SSH without waiting for VPP firewall programming" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze | "Stagger eligible routing protocol starts by one second" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze | "Order BGP in the routing configuration apply sequence by" | agrees | Not touched |
| docs/features/interfaces.md | Design decisions | init, internal/core/network | "claims every discovered device by default" | agrees | Not touched |
| docs/features/interfaces.md | Design decisions | init, internal/core/network | "takes only an explicit answer" | agrees | Not touched: the DNS server is an option, and no prompt is added |
| docs/features/interfaces.md | Design decisions | init, internal/core/network | "are declarative through configuration" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "runs the first flip immediately, then coalesces bursts" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "A peer's link scope is published by the watch fan-out" | agrees | Not touched |
| docs/architecture/route-selection.md | Design decisions | internal/core/network | "The BGP RIB resolves next hops against directly connected networks" | agrees | Not touched |
| docs/architecture/update-building.md | Design decisions | internal/core/network | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Not touched |
| docs/architecture/update-building.md | Design decisions | internal/core/network | "A condition-flip rebuild of a direct row" | agrees | Not touched |
| docs/architecture/meta/role.md | Design decisions | plugin/server | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Not touched |
| docs/architecture/rib/unified-locrib.md | Design decisions | plugin/server | "external plugin which may need what the RIB need are out of scope ATM" | agrees | Not touched |
| docs/architecture/bgp/structural-forwarding.md | Design decisions | plugin/server | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Not touched |
| docs/architecture/testing/interop.md | Design decisions | internal/core/fetch | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No scenario needs another capability |
| docs/architecture/testing/interop.md | Design decisions | internal/core/fetch | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| docs/architecture/testing/interop.md | Design decisions | internal/core/fetch | "Repair the scoped VPN helper startup race in spec #4" | agrees | Not touched |
| docs/architecture/appliance/on-device-installer.md | Design decisions | cmd/ze-installer | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | Not touched |
| docs/architecture/appliance/on-device-installer.md | Design decisions | cmd/ze-installer | "The ext4 format of the persistent partition carries metadata checksums" | agrees | Not touched |
| docs/architecture/appliance/on-device-installer.md | Design decisions | cmd/ze-installer | "installs the A/B layout" | agrees | Not touched |
| docs/architecture/appliance/on-device-installer.md | Design decisions | cmd/ze-installer | "An installer never reformats the persistent partition without telling the operator first" | agrees | Not touched |
| docs/architecture/appliance/on-device-installer.md | Design decisions | cmd/ze-installer | "The ISO and PXE installers erase a disk that holds data other than a Ze install only when" | agrees | Not touched |
| docs/architecture/appliance/on-device-installer.md | Design decisions | cmd/ze-installer | "The partition table of an appliance disk is grown in an order" | agrees | Not touched |
| docs/architecture/appliance/on-device-installer.md | Design decisions | cmd/ze-installer | "is formatted at image build on the build host" | agrees | Not touched |
| docs/architecture/appliance/self-update.md | Design decisions | config/system | "The automatic update is for Linux only" | agrees | The update check resolves its server through the lookup |
| docs/architecture/appliance/docker-host.md | Design decisions | appliance | "The QEMU test guest carries Python and ExaBGP" | agrees | Not touched. The guest writes a `resolv.conf` for dockerd, another program |
| docs/architecture/vpp-host-tuning.md | Design decisions | appliance | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | Not touched |
| docs/architecture/config/system-update.md | Design decisions | config/system | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| docs/architecture/config/system-update.md | Design decisions | config/system | "is the build's number within its UTC day" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "The short form at the edge of the tree is a screen display only" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "A list the printer groups into one multi-entry block" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "A validation hint whose line is the line that opens a context" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "A deactivated list entry never shares its key with another entry of the same list" | agrees | A deactivated name server is not asked |
| docs/architecture/config/syntax.md | Design decisions | config/system | "refuses a config name the folder's store holds as a stored config" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | pkg/plugin | "Every engine operation names the message it carries" | agrees | The operation a forked plugin uses exists and does not change |
| docs/architecture/api/process-protocol.md | Design decisions | pkg/plugin | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | pkg/plugin | "a plugin that only an optional dependency edge loads" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | pkg/plugin | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| docs/architecture/cli/command-completion.md | Design decisions | command | "key that declares a value check completes its value from that declaration" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "modifies an existing config line" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "Everything on the bus is a participant named by its configuration path" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "list written on a participant replaces the destinations" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "list limits who may address a participant" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "A send and a receive allow-list of message names" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "compile into one filter per participant" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "The bus does not arbitrate between participants" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "One display shows every registered default beside what the operator wrote" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "An origin NLRI that carries an explicit `path-information`" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | config/cli | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | Not touched |
| docs/architecture/storage-backends.md | Design decisions | init | "Configuration restore uses the active saved filter records" | agrees | Not touched |
| docs/architecture/storage-backends.md | Design decisions | init | "During a live configuration restore, stage the selected configuration" | agrees | Not touched |
| docs/architecture/storage-backends.md | Design decisions | init | "Keep the BGP graceful-restart marker beside the database" | agrees | Not touched |
| docs/architecture/fleet-config.md | Design decisions | init | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Not touched |
| docs/architecture/fleet-config.md | Design decisions | init | "Allow first provisioning and later edits from the device" | agrees | Not touched |
| docs/architecture/cli/command-namespacing.md | Design decisions | command | "The token-position rule for operational commands stays unchanged" | agrees | The option stands before the command, as `--server` does |
| docs/architecture/cli/command-namespacing.md | Design decisions | command | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze | "The proposed alarm defaults apply together" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze | "Thomas chose the following rule for Resource high at reconnect" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze | "When a critical alarm becomes visible again" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze | "For Force complete on a staged rollout" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze | "Add the device Alarms tab" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze | "Do not build the fleet interface in ze by default" | agrees | Not touched |
| docs/architecture/fleet-alarms.md | Design decisions | cmd/ze | "After the configured offline grace period from declaration" | agrees | A device that cannot resolve its hub never connects, and this alarm reports it on the hub |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze | "The looking glass may serve plain HTTP" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze | "A certificate that cannot be presented never stops ze from starting" | agrees | A missing DNS server follows the same principle |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze | "In `open` mode the RFC 8522 API" | agrees | Not touched |
| docs/architecture/mcp/overview.md | Design decisions | command | "MCP gives no access to a caller that did not log in" | agrees | The authorization server's name goes through the lookup. A failed lookup refuses the login |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "answers a route refresh the way ExaBGP does" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "ExaBGP wrapper endpoints request `base64`" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "An install of Ze that is not a package lives under /usr/local" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "The launcher runs the latest installed version" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "Old versions are kept: installing a version removes no other" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "There is no install.sh" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "Ze does not require root to run" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "A first-release version directory holds ze alone" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | plugin/cli | "On vendor Linux kernels, the generated ze.service unit emits" | agrees | Not touched |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | ike/engine | "runs inside the daemon only, for now, and a process of its own" | agrees | The engine uses the daemon's lookup |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "Static policy groups hold values without per-entry expiry" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | ike/engine | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| docs/architecture/bgp/filter-irr.md | Design decisions | config/system | "A peer filtered by IRR does not start until its list is downloaded" | agrees | A list whose server does not resolve is a list not downloaded |
| docs/architecture/bgp/filter-irr.md | Design decisions | config/system | "Lists refresh at the configured interval" | agrees | A failed lookup is a failed refresh, and the stored list stays |
| docs/architecture/provisioning/image-server.md | Design decisions | cmd/ze | "An enabled image server names the interfaces it listens on" | agrees | Not touched |
| docs/architecture/le-tooling.md | Design decisions | internal/le | "Publish development documentation under `release/master/`" | agrees | Not touched |
| docs/architecture/le-tooling.md | Design decisions | internal/le | "Use the feature catalogue for discovery" | agrees | The pages below follow it |
| docs/architecture/le-tooling.md | Design decisions | internal/le | "Validate rendered examples using the checkout's daemon" | agrees | The changed examples pass the same validation |
| docs/architecture/le-tooling.md | Design decisions | internal/le | "For Codex CLI, use the in-process adapter and verified reads" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point

- Any destination written as a name: in the configuration, in a URL, or typed on a command line.
- The DNS servers: `system name-server`, a server the router learned, or `--dns-server` for a command that runs with no daemon.

### Transformation Path

1. A program sets the guard first in its `main`, before any connection.
2. The program registers its lookup: the hub its DNS client, a forked plugin the hub's answer, an offline command a client for `--dns-server`.
3. A caller gives a destination to the shared dialer, the UDP helper, the HTTP transport, or the lookup itself.
4. An address passes unchanged. `localhost` and the names of `/etc/hosts` are answered from the machine.
5. Any other name goes to the registered lookup. The answer is a list of addresses, IPv4 before IPv6, or an error with a cause and a fix.
6. The dialer keeps the addresses of the family of the server's source address, or all of them when the source is `auto` or the caller has none. With none left it refuses and names the family. A TCP connection tries the rest in order within the caller's deadline. A UDP socket takes the first. The checks a caller placed on the connection see the address.
7. A listener does not follow this path. It takes an address or `localhost`, and refuses any other name.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Forked plugin to engine | The existing operation that resolves a name for a plugin | No |
| Core package to resolve component | The registration in `internal/core/network` | No |
| Store to the first start | A new key holds the DNS server that `ze init --managed` was given | No |

### Changed-Wire Census

**Search evidence:** searched `cmd`, `internal` and `pkg` for `RegisterDNSResolver`, `GetDNSResolver`, `ResolveDNS`, `KeyManagedHub`, `ze.managed.server`, `collectDNSInfo`, `readHostResolvers` and `resolv.conf`. Positive control: `RegisterDNSResolver` was found at its writer, `cmd/ze/hub/main_system.go`, and its reader, `internal/component/plugin/server/dispatch_resolve.go`. No packet format changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| operation that resolves a name for a plugin | writer | `pkg/plugin/sdk/sdk_engine.go` (`ResolveDNS`) | Sends the name and the record type | Preserved. The SDK's registered lookup calls it |
| operation that resolves a name for a plugin | reader | `internal/component/plugin/server/dispatch_resolve.go` | Calls the registered client | Preserved. It reads the registration at its new home |
| store key of the first start's DNS server | writer | `internal/plugins/init/main.go` | New, beside `meta/managed/hub/address` | Added in `pkg/zefs/keys.go` |
| store key of the first start's DNS server | reader | `cmd/ze/ze_core_start.go` (`fetchInitialConfig`) | New | Added. An absent key means that no server was given |
| `system-dns` resolver snapshot | writer | `internal/component/config/system/resolv.go` (`Resolvers`) | Publishes the servers of the router | Preserved |
| `system-dns` resolver snapshot | reader | `internal/core/dnssource/follow.go` (`Follower`) | Used by the DHCP server and the LAN resolver | Preserved. The container network is a new user, in place of the host's file |
| DNS member of the support archive | writer | `internal/component/support/collect_linux.go` (`collectDNSInfo`) | Copies the host's file | Changes: the servers Ze uses, with where each came from |
| DNS member of the support archive | reader | A person. No reader in the repository | The search found the writer and its registration only | None needed |

### Integration Points

- `plan/release/fixes/spec-outbound-source-address-explicit.md` - the parent, which lands first. Its dialer and UDP helper take the source, and this spec adds the lookup to them. Its rule for a name server with no source address decides which servers the lookup may ask.
- `RealDialer` and the UDP helper - call the lookup before they connect.
- `EnforceDefaultTransport` - the guard is called on the line after it.
- `newResolvers` - its client is registered as the hub's lookup.
- `Follower` - gives the container network the servers the router uses.
- `plan/release/fixes/spec-no-built-in-servers.md` - lands second, and leaves every name to this spec. It makes `ze resolve irr` and `ze resolve peeringdb` refuse without a server, with a `fix:` line that has no `--dns-server`. This spec lands third. It writes the final text of both lines (section 4) and changes that spec's test `resolve-offline-needs-server` to expect them.
- `request fleet disable` and `request fleet enable` - used as they are, in the fix that a managed device prints (section 5).
- `plan/post-release/features/spec-doctor-coverage-5-appliance.md` - its AC-16 reports a host `resolv.conf` that cannot be read, through a reader that no longer exists. That criterion contradicts the ruling and is to be removed there.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Verified at implementation: the source check |
| No unintended coupling (components stay isolated) | No | `internal/core/network` names no component. The hub registers into it |
| No duplicated functionality (extends existing, does not recreate) | No | One registration, one DNS client, one cache. The private lookups of section 3 are deleted |
| Zero-copy preserved where applicable (refs, not copies) | No | No packet path changes |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | The lookup knows no feature |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name | No | `--dns-server` joins the global options, which `zeParseGlobalFlags`, the drop list of `ze_core_start_drop.go` and the usage text of `ze_core_usage.go` hold by design. The new check joins the verify stages in `internal/le/verify/engine/stages.go` |

## The design

### 1. One lookup

`internal/core/network` gets the only function in Ze that turns a name into
addresses. It answers in this order:

1. An address is returned as it is.
2. `localhost` and the names in `/etc/hosts` are answered from the machine. Ze
   reads that file with its own code, because Go's reader is part of the resolver
   that opens `resolv.conf`.
3. Any other name goes to the DNS client that the program registered.

`localhost` is 127.0.0.1 and then ::1, also on a machine with no `/etc/hosts`.

The answer holds the IPv4 addresses first, then the IPv6 ones. A TCP connection
tries each in turn. Opening a UDP socket sends no packet, so Ze does not learn from
it that nothing answers at an IPv6 address. A caller that sends UDP
therefore uses the first address, and IPv4 is the one more likely to answer. The
order is the same for every caller. A source address of one family leaves only
the addresses of that family.

The name is asked exactly as written, so `radius1` must be written
`radius1.example.net`. The list of domains to add to a short name (`search`) is
in `resolv.conf`, and Ze does not read it. That no other list replaces it is an
agent's reading: the ruling does not speak of short names.

A name is refused when there is no DNS server that Ze may ask. The usual case is
that none is written and none is learned:

```text
error: radius.example.net does not resolve: no DNS server is configured or learned
  why: Ze asks only the DNS servers of its own configuration and those the network gave it
  fix: set system name-server 192.0.2.53 source-address auto
```

Four other cases have their own cause and fix. A written server is usable when it
states a source address:

| Case | Cause in the message | Fix in the message |
|------|----------------------|--------------------|
| No configured server states a source address, so the parent spec forbids asking them. `system dns-source` does not use the learned servers beside them, which is the default, or it does (as `received configured` with `first-usable`) and none is learned | "system name-server 192.0.2.53 states no source-address" | `set system name-server 192.0.2.53 source-address auto` |
| `system dns-source` uses learned servers only, none is learned, and a usable server is written | "system dns-source uses learned servers only, and none is learned" | `delete system dns-source` |
| The same, and no usable server is written | The same | `delete system dns-source`, and on the next line `set system name-server 192.0.2.53 source-address auto` |
| `system dns-source` uses configured servers only, and none is written | "system dns-source uses configured servers only, and none is configured" | `set system name-server 192.0.2.53 source-address auto` |

When a server is written without a source address, the message and the fix name
the first such server, because one corrected server is enough. When none is
written, the fix shows 192.0.2.53 as an example. A server that is asked and does
not answer is a different error, and it names the server.

These lines are typed in the configuration editor and committed. A device that
follows a hub refuses such a commit, so there the fix has more lines (section 5).

| Program | What it registers |
|---------|-------------------|
| The daemon | The hub's DNS client, with the configured or learned servers. It uses neither `--dns-server` nor `ze.dns.server`, and says so in one log line when one of them is set |
| The first start of a managed device | A client for the stored server or `--dns-server`, until the configuration is fetched (section 5) |
| `ze start --web-only` | A client for `--dns-server`. Without it, a refusal: this program runs no router configuration, so no other server is known |
| A plugin in its own process | The hub's answer, through the plugin SDK |
| A command with no daemon | A client for the server of `--dns-server`; without the option, a refusal |
| `ze doctor` with no daemon | A client for the `system name-server` entries of the configuration it checks. When none of them can be asked, a client for `--dns-server` |
| `ze-installer` | Nothing. Its servers are addresses, and a name is refused |
| `./le` and the tests | The machine's resolver (section 8) |

The program that registers a client also gives the lines of the fix. So
`internal/core/network` knows neither the configuration nor the fleet.

### 2. The lookup is reached without asking for it

A rule that each caller must remember is a rule that one caller forgets. Three
layers replace it.

1. **The shared ways to connect.** The shared dialer, the UDP helper and one
   constructor for HTTP transports call the lookup. Callers with a dialer of
   their own move to them. The shared listener takes an address, no host at all,
   or `localhost`, and refuses any other name. A listener opens an address of
   this machine, so a DNS server has no part in it.
2. **The guard.** Each program calls it first in `main`, beside the call that
   changes the default transport today. It gives the default transport Ze's dial
   function, so every plain HTTP client is covered at once. It also replaces Go's
   default resolver with one that sends nothing and always refuses. That resolver
   prefers Go's own code, because on macOS Go otherwise asks the system and never
   reaches the refusal. Code that nobody converted, and vendored code that uses
   Go's default resolver, then fails with an error that names the lookup, instead
   of asking a wrong server.
3. **The source check.** `./le arch name-resolution` reads every Go file of the
   shipped programs. It refuses Go's resolver and its lookup functions, a dialer
   or a transport without the shared dial function, Go's syslog dial, and any
   read of `/etc/resolv.conf`. It also refuses a call that opens a listener
   outside the shared one, because Go looks up a name there too. Go's function
   that turns a port name into a number is allowed: it asks no DNS server.
   In the vendored packages that the shipped programs link, the check refuses a
   resolver that a package builds for itself, and a call to Go's default
   resolver or its lookup functions. An exception names a file, a symbol and a
   reason. The check fails when it reads fewer files than expected, and when an
   exception is no longer needed. It runs with the other architecture checks.

The guard alone would not do, for two reasons. When it refuses a name, Go may
already have opened the file. And it does not reach a resolver that a vendored
package builds for itself. The source check covers both. In Ze's own code no
caller is left. About 30 of Ze's listeners keep their own call, because the
YANG type of the setting, or the parser of its variable, admits an address only.
Each is an exception with that reason. In vendored code each place is known and
has a reason. Read on 2026-12-22:

| Vendored package | How it asks | Does a shipped program reach it? | What this spec does |
|------------------|-------------|----------------------------------|---------------------|
| The packet filter compiler, `go-pcap` | A resolver of its own | Yes: `show capture interface eth0 host router1` | Ze refuses the name before the filter is compiled (section 3). An exception with that reason |
| gokrazy's packer | Go's default resolver | Yes: `ze appliance build` looks up the name of the build machine | The lookup and its warning are removed, in the patch Ze already carries for this package. No exception is left |
| The gRPC resolver | Go's default one, and one of its own when a target names a DNS server | No. Ze serves gRPC and opens no gRPC connection | An exception with that reason, for both |
| The Google metadata client | A resolver of its own | No. It runs only with Vertex AI credentials, and Ze gives its AI provider a base URL and a key | An exception with that reason |
| The AWS configuration loader | Go's default resolver | No. It runs only with Bedrock credentials, and Ze gives none | An exception with that reason |
| The NTP client library | Go's default resolver, when its caller gives no dialer | No. Ze gives it the shared dialer | An exception with that reason |
| The WireGuard control library | Go's address parser, for the text a userspace device answers | Yes, with an address and never a name | An exception with that reason |

The guard refuses any of these that starts to ask Go's default resolver. The Go
SDK for MCP calls Go's resolver as well, in its login code. No shipped program
links that code, only a development tool does, so it needs no exception: the
check fails if a shipped program starts to link it.

### 3. The complete list of places

From a search of the code on 2026-12-22, tests and `./le` left out.

| Place | What asks Go today | After |
|-------|--------------------|-------|
| RADIUS server | `radius/client_write.go`, `resolveRequestAddress` | The lookup |
| RADIUS CoA allow list | `authradius/register.go`, `lookupIPAddr` | The lookup, within its budget of 750 ms, repeated each minute (section 6) |
| IPsec peer Ze calls | `ike/engine/cycle_addr.go`, `resolveRemoteFn` | The lookup |
| IPsec peer Ze answers | `ike/engine/respond_names.go`, `lookupNameFn` | The lookup |
| IPsec message Ze sends when no lookup was kept | `ike/engine/sa.go`, `remoteUDPAddr`: falls back to the configured text | Takes an address only. The lookup of the cycle is the one source |
| Dial inside a network instance | `core/vrfnet/vrfnet.go`, `Dial`: no caller in a shipped program | Refuses a name, so a future caller resolves first |
| IPsec certificate URL and OCSP responder | `certURLClient`, `ocspClient` | The shared transport. The refusal of denied addresses stays |
| `ping`, `traceroute`, probe rounds | `core/probe/icmp.go`, `ResolveTarget` | The lookup |
| `tcp-check` | `diag/cmd/tcp_check.go` | The shared dialer |
| The filter of `show capture interface` | `diag/cmd/capture_interface_linux.go`, `compileBPF`, through the vendored filter compiler | Text below this table |
| `\| resolve` | `command/pipe_resolve.go`, `ReverseLookup` | The registered client. Refused without one |
| `show dns lookup` | `resolve/cmd/show_dns.go`, `dnsLookupStdlib` | The same. The function is deleted |
| `ze doctor`, DNS server probe | `config/system/doctor.go`, `dnsServerResponds` | A direct query with Ze's DNS client |
| `ze doctor`, TCP and HTTP probes | `core/diagnostic/doctor_probe.go` | The shared dialer and transport |
| `ze doctor`, NTP and managed hub | `ntp/doctor.go`, `managed/doctor.go` | The UDP helper, the shared dialer |
| NTP server | `ntp/query.go`, `queryWithin` | The UDP helper |
| TACACS+ server, and its probe command | `tacacs/client.go`, `tacacs/cli/main.go` | The shared dialer |
| Managed client to its hub | `managed/client.go`, `runConnection` | The shared dialer |
| Managed first start | `cmd/ze/ze_core_start.go`, `fetchInitialConfig` | Section 5 |
| RPKI cache, BMP collector, IRR whois server | `RealDialer` given a name | The shared dialer resolves |
| BGP, LDP | `RealDialer` given an address | No name. Nothing changes |
| Downloads: HTTP, HTTPS | `core/fetch/fetch.go` | The default transport, changed by the guard |
| Downloads: TFTP | `core/fetch/tftp.go`, `tftpGet` | The lookup |
| Configuration archive | `config/archive/archive.go`, `archiveClient` | The default transport |
| Update check | `config/system/update.go` | The default transport |
| MCP authorization metadata | `mcp/as_metadata.go`, `oauthHTTPClient` | The default transport |
| PeeringDB, RIR files, Flowtriq | `peeringdb/client.go`, `irr/rir.go`, `ddos/flowtriq/client.go` | The default transport or a copy of it |
| Address group `url` and `dns` | `addressgroup/fetch.go` | Already right. Its own dial code becomes the shared one |
| Container image registry | `container/registry/client.go`, `New` | The shared transport |
| Container without its own servers | `container/network/resolver.go`, `readHostResolvers` | Section 7 |
| Support archive | `support/collect_linux.go`, `collectDNSInfo` | Section 7 |
| Syslog destination, and the crash record | `slogutil/syslog.go`, `crashlog/crashlog.go`, `crashlog/stderr.go` | Section 6 |
| Plugin process to its hub | `pkg/plugin/sdk/sdk.go`, `dialAndAuth`; `plugin/cli/cli.go` | An address, `localhost`, or `--dns-server` |
| `ze cli --host`, `ze config edit` on another router | `sshclient/answer.go`, `config/cli/cmd_edit.go` | Section 4 |
| The test that a daemon answers, and `show agent context` from a shell | `sshclient/client.go`, `ProbeDaemon`; `skills/agent_context.go`, `systemContextRoutes` | The shared dialer, as section 4 |
| AI relay of the CLI | `sshclient/ai_relay.go` | A copy of the default transport |
| `ze install` and its downloads | `install/disk/network.go` | The default transport |
| MRT file from a URL | `mrt/reader.go`, `newDumpClient` | The shared transport |
| Appliance builder and pushes | `appliance/cache.go`, `cmd_kernel.go`, `kernelbuilder`, `cmd_push.go`, `cmd_config_push.go` | The shared dialer and transport, with `--dns-server` |
| `ze appliance build`, the name of the build machine | `appliance/gok_execute.go`, `ExecuteGok`: gokrazy's packer looks up that name to warn about the network, and builds nothing from the answer | The lookup and the warning are removed. Else the guard would refuse the name, and every build would print that DNS may be broken |
| The profiling server: `environment pprof` and `--pprof` | `cmd/ze/pprof.go`: 127.0.0.1, ::1 or `localhost` | The same three. `localhost` goes through the shared listener |
| The update server: `ze update serve --listen` and `update serve start listen` | `update-cmd/cmd/serve.go`, `serve_daemon.go`: any name | An address, no host as in `:8080`, or `localhost`. Any other name is refused. Text below this table |

These take an address or a local socket, so nothing changes: flow export, the LAN
DNS resolver's own servers, Ze's DNS client, AS112, the TFTP server, the IKE
transport, the control sockets of VPP, Docker and gokrazy, and the socket of an
SSH agent. The AI runner dials only through the AI relay above.

**The capture filter** takes an address and no name. Ze refuses a word that the
compiler would look up, before it compiles the filter. Port names and hardware
addresses are looked up on no network, so they stay. Today the compiler asks the
host's DNS server for the name, and answers "unknown host" when it does not
resolve.

```text
error: show capture interface: the filter names the host "router1"
  why: a capture filter compares addresses, and Ze looks up no name for it
  fix: show capture interface eth0 host 192.0.2.1
```

**A listener** opens an address of this machine, so a name adds nothing. The
line that Ze prints keeps the port the operator wrote. In the daemon the last
line is `update serve start listen 192.0.2.1:8080`.

```text
error: update serve cannot listen on the name "router1"
  why: a listener opens an address of this machine, and Ze looks up no name for it
  fix: ze update serve --listen 192.0.2.1:8080
```

### 4. A command on the operator's own computer

`ze cli --host router1` runs where no Ze configuration exists. The ruling covers
it, so the name is refused:

```text
error: router1 does not resolve: no DNS server was given
  why: Ze does not use the DNS servers of this computer (/etc/resolv.conf)
  fix: ze cli --host 192.0.2.1
   or: ze --dns-server 192.0.2.53 cli --host router1.example.net
```

`--dns-server` is one option for every command, written before the command, where
`--server` is today. It takes an address, with a port if needed. The variable
`ze.dns.server` does the same, so an engineer sets it once in their shell. A name
in `/etc/hosts` works with neither.

When a command is sent to a running daemon, the daemon resolves and the option
has no part in it.

**The options of `ze resolve`.** `ze resolve dns --server` and `ze resolve cymru
--dns-server` name a DNS server. Today they accept a name, which Go then looks up
through the host's file. They will require an address, like the global option.
When one of them is absent, the global option or `ze.dns.server` serves.

`ze resolve irr` and `ze resolve peeringdb` contact a server that usually has a
name, so they need a DNS server too. `spec-no-built-in-servers.md` lands before
this spec and makes them refuse when the server is not written, with a line that
names no DNS server. That line would stop working here. This spec therefore owns
its final text, and changes the test `resolve-offline-needs-server` with it. The
refusal then shows one line that works as typed:

| Command | `fix:` line |
|---------|-------------|
| `ze resolve irr as-set AS-EXAMPLE` | `ze --dns-server 192.0.2.53 resolve irr --server whois.radb.net as-set AS-EXAMPLE` |
| `ze resolve peeringdb as-set 65001` | `ze --dns-server 192.0.2.53 resolve peeringdb --url https://www.peeringdb.com as-set 65001` |

The line leaves `--dns-server` out when it was given or when `ze.dns.server` is
set. With the server written and no DNS server, the command prints the refusal
at the top of this section, with its own command in the fix. The line of `ze
resolve cymru` in the sibling spec holds a DNS server already, and does not
change.

### 5. The first start of a managed device

The device has no configuration, only a hub address. `ze start` fetches the
configuration before it runs the hub. No DHCP client of Ze runs yet, so no
learned server exists. The DNS server must be given earlier.

```text
$ ze init --managed --dns-server 192.0.2.53
```

`ze init --managed` stores the server beside the hub's address. When the hub is
written as a name and the option is missing, `ze init` refuses and shows both
ways out: write the hub's address, or add the option. `ze --server
hub.example.net:1791 start` needs `ze --dns-server` in the same way. The
appliance builder takes the same option and stores the same key.

The stored server is used only while the device has no configuration. After the
first fetch the device asks the servers of its own configuration, or those it
learned.

A device may have been provisioned before this work, with a hub written as a name
and no DNS server stored. Its first start is refused, and prints a line that
works without a new `ze init`:

```text
error: hub.example.net does not resolve: no DNS server was given
  why: this device has no configuration yet, so Ze knows no DNS server
  fix: ze --dns-server 192.0.2.53 start
```

When the hub came from `--server`, the line keeps that option.

**A device that follows a hub, and lacks a DNS server.** The fetched
configuration may name the hub by name and give no DNS server. The hub
connection then reports the error of section 1 and retries for as long as Ze
runs. It connects when a server is learned. When none is, the operator corrects
the device. While the device follows its hub, the store refuses every commit
typed on it (`docs/architecture/fleet-config.md`, "The freeze"). So on such a
device the error, the log line, `ze show doctor` and `doctor-dns-no-server` print
all the lines. They work in the order shown, typed at the operational prompt of
the device, where `ze cli` opens:

```text
error: hub.example.net does not resolve: no DNS server is configured or learned
  why: Ze asks only the DNS servers of its own configuration and those the network gave it. This device follows a hub, so it refuses a local change until it leaves the fleet
  fix: request fleet disable
       configure
       set system name-server 192.0.2.53 source-address auto
       commit now
       run request fleet enable
```

A session that opens in configuration mode (`environment ssh login-mode`) needs
`run ` before the first line, and does not need the second. The guide says so.

Some code shows a failure under a fix of its own, a refused reload for example.
That code takes the problem and the reason from the lookup's error, which is an
operator error with separate parts, and leaves its fix out whole. It does not cut
the finished text with `opererr.WithoutFixes`, because that function removes only
the first line of a fix and would leave the other four in the message. An error
that arrives as text from a forked plugin is first read back into its parts
(`opererr.FromRendered`). The two-line fixes of sections 1 and 6 follow the same
rule.

The third line is that of section 1, and is two lines where section 1 has two.
`request fleet disable` needs no hub, so it works while the hub cannot be
reached. After the last line the device connects without a restart. Its
configuration now differs from the hub's copy, so it applies nothing from the
hub and `ze show doctor` reports `doctor-managed-diverged`. The operator ends
that on the hub, by adopting the device's version:

```text
update fleet divergence name edge-01 adopt version <device-version>
```

`show fleet divergence | limit name edge-01` on the hub gives the version. Reverting
the device to the hub's copy would remove the correction.

The same lines are printed when another name fails on such a device, a RADIUS
server for example, because they work there too. While the hub connection works,
the better place is the device's configuration on the hub, which leaves no
difference to adopt. The guide says so.

### 6. Names that come before the DNS client

**A name server written as a name.** It cannot be looked up, so it is refused at
commit, in `--dns-server` and in the two options of `ze resolve`, with an address
as the fix. The parent spec makes the key of `system name-server` an address.

**A lookup before the client is ready.** The hub registers its client, with the
configured servers, before any plugin starts. A lookup made earlier fails at once
with the error of section 1. It does not wait. The features that connect again
after a failure (IPsec, managed client, RPKI, BMP, NTP) then succeed on a later
try. RADIUS looks the name up again on each request.

**The CoA list is the exception today.** Its names are looked up once, when the
configuration is applied. When none resolves, the CoA port stays closed until the
next commit. So while a RADIUS server is written as a name, the plugin repeats
the lookup each minute, and opens the port or updates the list when the answer
changes. After a failed lookup a server keeps the addresses of its last answer.
The list also gives each address the secret of its own server. Today a server
written as a name is checked against the secret of the first server.

**Logging.** Ze opens its log and its crash record before the hub runs. The
syslog destination therefore takes an address, `localhost` or a socket path, and
a name is refused at commit (choice C-1). By the parent spec, a destination that
is a host, `localhost` included, also needs a source address. So the fix gives
both lines when the block states no source, and the first alone when it does:

```text
error: environment log destination "logs.example.net:514" is a name
  why: Ze opens its log before it can ask a DNS server
  fix: set environment log destination 192.0.2.60:514
       set environment log source-address auto
```

At start such a line does not stop Ze: the log goes to standard error. A
corrected line reaches the log only when Ze starts again, so the line in the log
and `ze show doctor` say that, under the code `doctor-log-destination-name`:

```text
error: environment log destination "logs.example.net:514" is a name
  why: Ze opens its log before it can ask a DNS server. The log goes to standard error until an address is committed and Ze is restarted
  fix: configure
       set environment log destination 192.0.2.60:514
       set environment log source-address auto
       commit now
       run request restart
```

`ze doctor` with no daemon prints the `set` lines alone, because the next start
reads them. On a device that follows a hub, the two `set` lines stand in place of
the `set` line of section 5, and `run request restart` comes last.

The variable `ze.log.destination` holds the same value, and no commit judges it.
With a name in it, the log and the crash record go to standard error. One line
there names that variable, gives an address as the fix, and says to start Ze again
with it. It names `ze.log.source-address` too when that is not set. The leaf's
default, `stdout`, is no syslog address and is removed. It never reached the log,
because Ze passes on only the leaves that are written. With `log backend syslog`,
an absent leaf means the local syslog daemon, as the help text says. The local
daemon and a socket path need no source.

**A destination changed while Ze runs.** The running log keeps its destination, by
the parent spec ("Syslog has two clients, and both follow the rule"). A commit
sets a log key only while it is unset, and a log handler that exists keeps its
connection. Only handlers built, and plugins forked, after a first destination was
committed use it. So the whole log moves when Ze is started again.

Ze says so. Once a starting daemon has applied its configuration, it records where
its log goes: each stream of the `log backend`, the local syslog daemon, or an
address with its source. Then, and after each accepted reload, it compares that
with where the configuration sends the log. A name in the configuration has the
report above and not this one. When the two differ:

- The answer of the commit carries a warning, in the SSH editor and in the web interface. A later commit repeats it until Ze is restarted.
- The log gets one warning line for each new difference, under the code `doctor-log-destination-restart`. RSVP-TE reports a changed router-id in this form.
- `ze show doctor` shows the same finding. It is cleared when the two agree again, by a restart or by a commit that goes back.

All three have the same text: the running destination, the configured one, the fix
`run request restart`, and one sentence on the environment.

```text
Session committed: 1 change(s) applied (warning: doctor-log-destination-restart: the log still goes to 192.0.2.50:514 until Ze is restarted; the configuration says 192.0.2.60:514. fix: run request restart. If the environment that starts Ze sets ze.log.destination, it wins over the configuration, so remove it there) and reloaded
```

That sentence names the variable of the setting that differs: `ze.log.destination`,
`ze.log.backend` or `ze.log.source-address`. It is a condition because Ze cannot
tell who set the variable. Ze puts a configured value in its own environment under
the same name, and a self-update starts the new Ze with that environment.

So after a self-update the log keeps the destination of the old Ze, and the text is
right as printed: the log still goes there, and a restart moves it. `request
restart` ends the process, and systemd, gokrazy or the operator starts Ze again
without the values that the old Ze had put in its environment.

A log setting that the configuration does not hold, and did not hold when Ze
started, counts as unchanged. So a router whose log is set only by variables gets
no report.

REST, gRPC and gNMI answers have no place for a warning, so there the log line and
`ze show doctor` say it. An offline edit and `ze request config artifact session
commit` carry no warning either. Both change a stored configuration that the
running Ze has not loaded, so nothing differs yet.

Moving the running log was compared with this report, and the report is simpler.
To move the log, every handler and every logger derived from it would need a
level of indirection, and the crash record would need to dial again. The old
connection would have to close with no line lost, and a forked plugin would keep
its own destination all the same. The report compares two texts.

**A log setting that comes from ExaBGP.** `ze exabgp migrate --env` copies
ExaBGP's `log.destination` into the leaf today. ExaBGP's values are not all syslog
addresses, and Ze's log uses the leaf only with `backend syslog`, which the command
does not write. The parent spec keeps the copy, and adds `source-address auto` to
a host destination: any text except an empty one, one that begins with `/`, and
`stdout`, `stderr` and `syslog`. That rule holds until this spec lands. This
section replaces it, and says what each value means.

The versions of ExaBGP read the value differently
(`docs/architecture/exabgp-bridge.md`, "Facts"), and the file does not say which
version it was written for. The table follows ExaBGP 6.0, its main branch. There,
as in the help text of every version, only `host:` names a syslog server.

**How the two values are read.** ExaBGP writes its text values in quotes, and Ze's
reader keeps them today. So `destination = 'host:192.0.2.1'`, the usual form, would
be taken for a file. The command therefore reads the values of `log.destination`
and `log.enable` as ExaBGP 6.0 does:

| In the file | What Ze reads |
|-------------|---------------|
| `'host:192.0.2.1'`, `"stdout"`, `'false'` | The value without the quotes at both ends, and without the space around it |
| `'host:192.0.2.1' # collector` | A `#` after a space ends the value, before the quotes are removed. In 4.2 and 5.0 the comment was part of the value, which they could not use |
| `a#b`, and a `;` after a value | Part of the value |
| `destination =`, `destination = ''`, `destination = # none` | An empty value, which differs from a key that is not in the file |
| `enable = Yes` | True for `1`, `yes`, `on`, `enable` and `true` in any letter case, and false for all other text, the empty one included. A key that is not in the file is true |
| `destination = STDOUT` | The letter case of a destination counts, so this is not `stdout` |

Every other key is read and written as today. Some of those readings are wrong too,
and they are a defect of their own, recorded in "Owned journal rows". Correcting
them asks for a decision on each key. For example, ExaBGP itself writes `pid = ''`,
which Ze accepts today because its configuration reader removes the quotes. Without
them the command would write a `pid` with no value, which Ze refuses.

**A log that ExaBGP had turned off.** With `log.enable` false, ExaBGP's log was
off, whatever the destination is. Only the lines of a source that has no topic key
were still written, by 4.2 to its standard output and by 5.0 to the destination.
The command then writes no backend, no destination and no source, for every row of
the table below. A comment holds the old values of `log.enable` and
`log.destination`, and gives the reason. It also says that Ze logs to standard
error, and that `level disabled` silences it. The command judges the two keys after
it has read the whole file, so their order does not matter. No other key has this
effect: `log.all`, `log.level` and the topic keys choose which lines are written.
With `log.enable` true, the comment that the key is not supported stays as today.

| ExaBGP value | What the command writes |
|--------------|-------------------------|
| Not in the file | Nothing, and no comment. Ze logs to standard error, its default |
| `host:` and an address, as in `host:192.0.2.1` | `backend syslog`, `destination 192.0.2.1:514` and `source-address auto`. An IPv6 address is written in brackets |
| The same with a port, as in `host:192.0.2.1:1514` | The same, with that port. 6.0 sends to it. 4.2 always sends to port 514 and cannot use such a value |
| `host:localhost` | `backend syslog`, `destination localhost:514` and `source-address auto`. A port is kept |
| `host:` and a name, as in `host:logs.example.net` | No backend, no destination and no source. A comment holds the old value, says that the syslog server must be an address, and shows the three lines to write: `backend syslog`, `destination 192.0.2.60:514` and `source-address auto` |
| `syslog` | `backend syslog`, with no destination and no source: the local syslog daemon |
| `stdout` or `stderr` | `backend stdout` or `backend stderr`, with no destination and no source |
| Written but empty, as in `destination =` or `destination = ''` | `backend stdout`, with no destination and no source, because 6.0 and 5.0 warn and then log to stdout. A comment says that 4.2 used the local syslog daemon, and that `backend syslog` does the same |
| An address, a name or `localhost` without `host:`, a file (`file:<path>`, or a value that begins with `/` or `~`), `STDOUT` or `HOST:` in capitals, and anything else | No backend, no destination and no source. A comment holds the old value, says that it names no syslog server in ExaBGP and no log backend in Ze, and that the log goes to standard error |

A `host:` value with a port outside 1-65535, or with nothing after `host:`, falls
in the last row. Space between `host:` and the address is removed, as in 4.2. 5.0
has no remote syslog: it writes to a file whose name is the whole `host:` value.
Its help text promises a syslog server, so the command writes one for a file of
5.0 too, and Ze then contacts a server that ExaBGP 5.0 never contacted.

The parent spec's test `TestExaBGPDestinationStatesSource` holds one case for each
value, and expects a source for every host destination of the parent's rule. This
spec changes what it expects: a source is written only in the rows above that write
a host as the destination.

**`ze start` with no DNS server that Ze may ask.** Ze starts. Each feature that
needs a name logs the error of section 1 under its own code. In addition the
daemon raises one report, `doctor-dns-no-server`, with the cause and the fix of
section 1, or the fix of section 5 on a device that follows a hub. It lists the
names that wait, 16 at most. It is cleared when Ze has a server it may ask. A
learned server does not clear it while the configured ones state no source
address, unless `system dns-source` uses the learned ones too.

`ze doctor` with no daemon sees the configured servers and not the learned ones.
With none configured, a name is reported as "not checked, no DNS server in the
configuration", never as unreachable. With none that states a source address, it
is reported as not checked, with that cause.

### 7. The two readers of the file

**Containers.** A container without its own `name-server` gets the servers the
router uses, configured or learned. Loopback addresses are left out, as today.
A container that starts before a server is learned gets it when it starts again.
With no server the file is empty and `doctor-container-resolver-empty` says so.

**Support archive.** It no longer copies the host's file, because the ruling says
that Ze never reads it. The archive lists the servers Ze uses and where each came
from, which `show system dns` shows.

### 8. What is outside

| Thing | Why |
|-------|-----|
| `./le`, the developer's tool, and the test harnesses | An agent's reading: the ruling says "Ze itself", and a shipped `ze` links none of `internal/le`. They resolve names as `git` does on the same machine |
| Programs that Ze starts: `go`, `ssh`, `qemu`, dockerd | They are other programs, and they read what they want |
| Writing a `resolv.conf` (`resolv-conf-path`, the docker-host guest) | The ruling allows it: other programs read it |
| Which DNS servers completion offers | `spec-no-built-in-servers.md` |

## Risks & Assumptions

### Assumptions

| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A Go resolver with its own dial function still opens `/etc/resolv.conf` | Go source, `net/dnsclient_unix.go`, `getSystemDNSConfigNamed` | A smaller change would do | `TestGuardedProgramNeverOpensResolvConf` | unvalidated: read in the source, not run |
| A-2 | `internal/core/network` can hold the registration without an import cycle | It imports `internal/core/vrfnet` alone, and `pkg/plugin/rpc` already imports core packages | The registration needs a package of its own | The first build of phase 1 | unvalidated |
| A-3 | The vendored packages of section 2 are the only ones, among those the shipped programs link, that build a resolver or call Go's default one. Of these, a name reaches only the capture filter's and the packer's | A search of the whole of `vendor` for Go's resolver type and lookup functions, and of the shipped code for the callers of each hit | That package needs its own refusal before the call, or an exception with its reason | `TestNameResolutionReadsVendoredPackages` | unvalidated: read in the source, not run |
| A-4 | No configuration in the repository uses the default `stdout` of the syslog destination on purpose | The help text describes an address | The default stays, and the check accepts that one word | A search in phase 5 | unvalidated |
| A-5 | A server learned by DHCP arrives after the plugins start, so an early failure is normal and later repaired | `cmdStartManaged` and the hub's start order | A feature that does not retry would stay down | `names-with-learned-server` | unvalidated |
| A-6 | A daemon that started managed connects again after `request fleet enable`, with no restart and with the configuration committed in between | `internal/component/managed/cmd_fleet.go`, and the command's guide text | The printed fix ends with a restart of Ze | `managed-hub-name-corrected-on-device` | unvalidated: read in the source, not run |

### Risks

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A router names its RADIUS server or VPN peer and has DNS only in `resolv.conf`. After an upgrade the name fails | `doctor-dns-no-server`, and the error of section 1 | The release note says to write `system name-server` first. A server written as an address is not affected |
| R-2 | An engineer's laptop resolves `router1` through a VPN's DNS or a search list, and the command now fails | The error of section 4 | `ze.dns.server` set once in the shell, `/etc/hosts`, or the address |
| R-3 | A lab depends on the mounted file or on Docker's DNS server | The IPsec and home labs turn red in phase 3 | Their configurations name the server. The mounted file becomes the decoy of the test |
| R-4 | A test that expects "nothing received" passes because the recorder is dead | None | Each such test first sends the recorder one query that must arrive |
| R-5 | Trying addresses in order is slower than Go when the first family is unreachable | A connection near its deadline | Each address gets a share of the deadline, so one dead address never takes all of it |
| R-6 | The guard breaks `./le`, which is built from the same `main` | `./le` downloads fail | `./le` registers its own lookup before any connection. A test covers it |
| R-7 | A new version of a vendored package builds a resolver, calls Go's default one, or starts to reach a call it has | The source check fails on an unlisted call. A path newly reached is not seen by it, and the guard then refuses a name given to Go's default resolver | The reason of each exception states the condition, so the person who updates the package can judge it again |
| R-8 | A managed device is corrected on the device. The operator stops before the last line, so the device stays out of the fleet. Or somebody reverts the device to the hub's copy, which holds the fault | The hub lists the device as disconnected, or the hub connection reports the error of section 1 again | The fix ends with `run request fleet enable`. The guide says to adopt the device's version on the hub |
| R-9 | An operator starts the update server on the name of the machine, in a script | The command refuses at once, with the address form | The release note names the change. The default, `:8080`, is not affected |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A feature whose server is written as a name does not connect: logins by RADIUS, VPN tunnels, the hub connection. Addresses are not affected |
| How is it reverted? | A single revert. The new store key is ignored by an older version |
| Who else touches this path? | The parent spec, which lands first (the source in the dialer and the UDP helper, the source of each name server), `spec-no-built-in-servers.md`, which lands second (the refusals of `ze resolve`), `spec-ipsec-local-address-explicit.md`, `spec-standalone-pipe-enrichment-and-chaining.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ping radius.example.net` in the daemon | → | the lookup, the hub's client | `test/plugin/ping-name-uses-ze-resolver.ci` |
| A RADIUS login with a server written as a name | → | the lookup in the RADIUS client | `test/plugin/names-use-ze-resolver.ci` |
| A plugin in its own process that dials a name | → | the SDK's registered lookup | `test/plugin/names-from-forked-plugin.ci` |
| `ze cli --host router1` with no daemon | → | the offline lookup | `test/ui/cli-host-name-needs-dns-server.ci` |
| `ze init --managed --dns-server`, then `ze start` | → | the stored server, `fetchInitialConfig` | `test/managed/first-start-hub-by-name.ci` |
| `ze start` with a name server that states no source address | → | the refusal of the lookup, `doctor-dns-no-server` | `test/plugin/names-with-sourceless-servers.ci` |
| `ze resolve irr` with no server and no DNS server | → | the refusal, then the offline lookup | `test/ui/resolve-prints-dns-server.ci` |
| `show capture interface lo host router1` | → | the check of the filter | `test/plugin/capture-filter-host-name.ci` |
| `ze exabgp migrate --env` | → | `ParseExaBGPEnv`, `MapEnvToZe` | `test/parse/exabgp-migrate-log-destination.ci` |
| `commit now` with another syslog destination, over SSH | → | the comparison after the reload, the answer of the commit, the log line and the finding | `test/plugin/log-destination-needs-restart.ci` |
| The same commit in the web interface | → | the answer of the commit | `test/web/log-destination-needs-restart-web.wb` |
| `ze --dns-server <address> start --web-only` | → | the lookup of the web program | `test/ui/web-only-name-needs-dns-server.ci` |
| `request fleet disable`, a commit, then `request fleet enable` on a managed device | → | the fix lines of the refusal, the lookup of the hub client | `test/managed/managed-hub-name-corrected-on-device.ci` |
| `ze start` with `system dns-source` on learned servers and none learned | → | the choice of the fix | `test/plugin/names-with-dns-source-fix.ci` |
| A CoA request from the second of two servers written as names | → | the CoA list | `test/plugin/coa-secret-of-named-server.ci` |
| A connection to a name with addresses of both families | → | the shared dialer and the UDP helper | `test/plugin/dial-keeps-source-family.ci` |
| `ze update serve --listen router1:8080` | → | the shared listener | `test/ui/listener-refuses-name.ci` |
| `ze appliance build` | → | the patched packer | `test/appliance/appliance-build-no-dns-warning.ci` |
| A Go file that calls Go's resolver | → | `./le arch name-resolution` | `TestNameResolutionRefusesEachForm` |

## Acceptance Criteria

In every row that has it, "decoy" means: the host's `resolv.conf` names a DNS
server which records what it receives, and which also answers, with a wrong
address.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Decoy. `system name-server` names another server, with a source address that is not the one the system would choose. `ping`, `traceroute` and `tcp-check` are given a name | Each reaches the address Ze's server gave. Ze's server receives the question from that source address. The decoy receives nothing | None |
| AC-2 | Decoy, as AC-1. A RADIUS server, a CoA client, a TACACS+ server, an NTP server and a configuration archive are written as names | Each is reached, and the CoA client is accepted, at the address Ze's server gave. The decoy receives nothing | None |
| AC-3 | Decoy, in the IPsec lab. One peer Ze calls and one it answers are written as names | Both tunnels come up. The decoy receives nothing | None |
| AC-4 | Decoy, no server configured or learned, the services of AC-2 | Ze starts. Each service logs the error of section 1 with its fix. `doctor-dns-no-server` lists the names. The decoy receives nothing | A service written as an address still works: it needs no DNS |
| AC-5 | AC-4, then `system name-server` is committed | The names resolve with no restart, and the report is cleared. The CoA port opens within a minute | None |
| AC-6 | Decoy. No server written, one learned by DHCP | Names resolve through the learned server. The decoy receives nothing | Queries to the learned server: the network gave it |
| AC-7 | Decoy. A plugin in its own process downloads from a name | The download succeeds from the address the hub's client gave. The decoy receives nothing | None |
| AC-8 | Decoy. `ze cli --host router1.example.net` on a machine with no Ze configuration | The command prints the refusal of section 4, with the address form and the `--dns-server` form, and exits with status 1. The decoy receives nothing | A name in `/etc/hosts` works: that file contacts nobody |
| AC-9 | The same with `ze --dns-server <address>`, then with `ze.dns.server` set | The session opens at the address that server gave | None |
| AC-10 | Decoy. `dns.example.net` is given to `ze --dns-server`, to `system name-server` at commit, to `ze resolve dns --server` and to `ze resolve cymru --dns-server`. Then the last two run with an address in the global option and without their own | The four are refused, and each fix shows an address. The last two then ask the server of the global option. The decoy receives nothing | None |
| AC-11 | `ze init --managed` with a hub written as a name, without `--dns-server` | The command prints a refusal that shows both ways out, and stores nothing | A hub written as an address is accepted as today |
| AC-12 | Decoy. The same with `--dns-server`, then `ze start` | The device fetches its configuration from the hub. The decoy receives nothing | None |
| AC-13 | AC-12, and the fetched configuration names another DNS server. The hub connection is then cut | The device asks the configured server and connects again. The stored server receives no further query | None |
| AC-14 | A container with no `name-server`, a decoy on the host, one configured server; then none configured and one learned | The container's file lists the configured server, then the learned one. The decoy's address is not in it | None |
| AC-15 | The same with no server at all | The file is empty and `doctor-container-resolver-empty` is reported | None |
| AC-16 | `show dns lookup` and a pipe to `resolve` where no DNS client exists | Each prints a refusal with the reason and the fix | None |
| AC-17 | Decoy. `ze doctor` with no daemon and an archive URL, once with `system name-server` and once without | With the server, the archive server at the address that server gave records one HEAD request, and the report shows the archive as reached. Without it, the archive server records nothing, and the report shows the archive as "not checked, no DNS server in the configuration". The decoy receives nothing | The checks that need no name run in both cases |
| AC-18 | Decoy. `logs.example.net:514` as the syslog destination: at commit, in a file at start, and in `ze.log.destination` at start | The commit is refused. Its fix shows an address, and `source-address auto` when the block states no source. At start with the name, Ze runs and logs to standard error. For the file, the line on standard error and `ze show doctor` hold the text of section 6 under `doctor-log-destination-name`, down to `run request restart`. For the variable, one line on standard error names it, names `ze.log.source-address` when that is not set, and says to start Ze again. The decoy receives nothing | `localhost` with a source, a socket path and an empty value are accepted |
| AC-36 | A running Ze whose log goes to standard error. The printed lines of AC-18 are typed one by one, with the test's own collector. Then, on the restarted Ze, a second collector is committed; then the first one again; then the second again, and Ze is restarted. At last the same configuration is started with `ze.log.destination` set to the first collector in the environment that starts Ze, which is also what the new Ze finds after a self-update; then it is restarted without the variable | Each commit that changes the destination is accepted. Its answer, in the SSH editor and in the web interface, holds `doctor-log-destination-restart`, the running destination, the configured one, `run request restart` and the sentence on the environment of section 6. The log holds one line with the same text, and `ze show doctor` shows it as a finding. The commit that goes back to the running destination has no such warning, and the finding is cleared. After each restart the configured collector receives a log line and the finding is absent. With the variable, the first collector receives the log, and the log line and the finding say so with the same text from the start. Without it, the second collector receives the log and the finding is absent | Until the restart the log handlers that exist keep their destination, by the parent spec. REST, gRPC and gNMI answers carry no warning: they have no place for one |
| AC-19 | A support archive on a host whose `resolv.conf` holds a marker text | The archive lists Ze's servers and their origins. The marker is not in it | None |
| AC-20 | A new Go file that calls each refused form | `./le arch name-resolution` fails and names the file, the line and the shared function to use. The forms include a listener opened outside the shared one, and a vendored package that calls Go's default resolver | The listed exceptions, each with its reason |
| AC-21 | Code that nobody converted asks Go's default resolver in a running Ze | It gets an error that names the lookup. No DNS server is contacted | Go may open the file before it refuses. AC-20 leaves no such caller in Ze's own code, and lists each one in vendored code with its reason |
| AC-22 | A name with two addresses, the first of which does not answer | The connection succeeds at the second, within the caller's deadline | None |
| AC-23 | Two RADIUS servers written as names, each with its own secret. The second sends a CoA request signed with its secret | The request is accepted and answered. The same request signed with the first server's secret is discarded | None |
| AC-24 | A server written as a name that has an IPv4 and an IPv6 address: with an IPv4 `source-address`, then with `auto`. Then a name with an IPv6 address only and the IPv4 source | With the IPv4 source only the IPv4 address is tried. With `auto`, a TCP connection tries the IPv4 address first and the IPv6 one after it, and a UDP query goes to the IPv4 address. The last is refused, and the message names the source address and its family | None |
| AC-25 | Decoy, `ze start`. The only `system name-server` states no source address, one server is learned by DHCP, and `system dns-source` is not written. Then `set system name-server 192.0.2.53 source-address auto` is committed, with the test's own address | Ze starts. A name is refused with the cause "states no source-address" and that fix. `doctor-dns-no-server` shows the same and stays, although a server is learned. After the commit the names resolve and the report is cleared. Neither the learned server nor the decoy receives anything | With `mode merge` written, the learned server is asked: the operator wrote that |
| AC-26 | Decoy. `ze resolve irr as-set AS-EXAMPLE` and `ze resolve peeringdb as-set 65001`, each without its server; then with its server written as a name and no DNS server | Each first refusal prints the line of section 4, and each second one the refusal at the top of section 4. Each printed line works when it is typed with the test's own servers in it. With `ze.dns.server` set, the printed line has no `--dns-server`. The decoy receives nothing | None |
| AC-27 | Decoy. `show capture interface lo host router1`, then the same with an address, then `tcp port bgp` | The first is refused and shows the address form. The other two capture as today. The decoy receives nothing | Port names: the machine answers them |
| AC-28 | `ze exabgp migrate --env` with each value of the table in section 6 | The command writes what the table says, and `ze config validate` accepts each result. A syslog destination, with `source-address auto`, is written for `host:192.0.2.1`, `host:192.0.2.1:1514`, `host:[2001:db8::1]:1514` and `host:localhost`, with the port that was written or 514. None is written for `192.0.2.1`, `localhost`, `/var/log/exabgp.log`, `~/exabgp.log` or an empty value. The three lines that the comment shows for a name are accepted too, once they are written in the `log` block. Each value gives the same result bare, in single quotes, in double quotes, and with ` # note` after it. `destination =`, `destination = ''` and `destination = # note` give the empty row, and a file without the key gives nothing. With `enable = false`, `'no'` or an empty `enable`, before or after `host:192.0.2.1`, no backend, destination or source is written, and the comment holds both old values. `enable = 'yes'` writes the destination. A complete file as ExaBGP 6.0 writes it, with `pid = ''` in it, gives for every key but these two the same lines as before this work, and `ze config validate` accepts the whole result | The other keys keep the readings of today, wrong ones included: the owned journal row records them |
| AC-29 | Decoy. A command piped to `resolve` in the web interface of `ze start --web-only`, with `--dns-server` and without | With it, the names of that server are shown. Without it, the command is refused with the reason and the fix. The decoy receives nothing | None |
| AC-30 | `ze --dns-server <address>`, or `ze.dns.server`, given to a daemon that has a configuration | The daemon asks the servers of its configuration, that address receives nothing, and one log line says that the option or the variable is not used | None |
| AC-31 | A managed device whose fetched configuration names the hub by name and gives no DNS server, with none learned. First only the `set` line is committed on the device. Then the lines that Ze printed are typed in their order, with the test's own DNS server. Then the hub adopts the device's version | The hub connection keeps retrying, and the log and `doctor-dns-no-server` show the five lines of section 5. The first commit is refused by the freeze and changes nothing. After the last line the device connects with no restart, applies nothing from the hub, and reports `doctor-managed-diverged`. After the adoption the report is cleared and the name server is still in the configuration | None |
| AC-32 | Decoy, `ze start`. `system dns-source` uses learned servers only and none is learned: once with a usable server written, once with a server that states no source address, once with no server. In each case the printed fix is typed as shown, with the test's own DNS server, and committed | With the usable server the fix is `delete system dns-source` alone. In the other two it has the second line, which names the written server when there is one. After each commit the names resolve with no restart, and `doctor-dns-no-server` is cleared. The decoy receives nothing | None |
| AC-33 | Decoy. `ze update serve --listen`, `update serve start listen`, `environment pprof` and `--pprof`, each with `localhost`; then the two of `update serve` with `router1.example.net:8080` | With `localhost` each listens on 127.0.0.1. The name is refused with the address form of section 3, which works when it is typed with an address of the machine, and nothing listens before that. The decoy receives nothing | `:8080` still listens on every address |
| AC-34 | `ze appliance build` on a machine whose own name does not resolve, with the decoy | The image is built. The output holds no warning about DNS or the host name. The decoy receives no query for the name of the machine | None |
| AC-35 | Decoy. A device provisioned before this work: its store holds a hub written as a name and no DNS server. `ze start`, then the printed line with the test's own DNS server | The first start is refused with the text of section 5. The second fetches the configuration. The decoy receives nothing | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Writes a RADIUS server by name and one DNS server, and logs in | config -> RADIUS client -> lookup -> hub's DNS client -> RADIUS server | `names-use-ze-resolver` |
| 2 | Forgets the DNS server, reads the report, types the fix | failed lookup -> report -> commit -> lookup succeeds | `names-without-dns-server` |
| 3 | Connects from a laptop with `ze cli --host router1` | offline lookup -> refusal -> `--dns-server` -> session | `cli-host-name-needs-dns-server` |
| 4 | Provisions a branch router whose hub has a name | `ze init --managed` -> store -> first start -> fetch | `first-start-hub-by-name` |
| 5 | Starts a router after the upgrade with a name server that states no source address, and types the printed fix | refused lookup -> report -> commit -> lookup succeeds | `names-with-sourceless-servers` |
| 6 | Expands an AS-SET on a laptop and types the printed line | refusal -> `ze --dns-server` -> offline lookup -> IRR server | `resolve-prints-dns-server` |
| 7 | Moves from ExaBGP with a syslog server in its environment file | `ze exabgp migrate --env` -> configuration -> `ze config validate` | `exabgp-migrate-log-destination` |
| 8 | Corrects a managed device that cannot find its hub, with the lines it prints | refused lookup -> leave the fleet -> commit -> rejoin -> connect -> adopt on the hub | `managed-hub-name-corrected-on-device` |
| 9 | Restricts `system dns-source` to learned servers on a network that gives none, and types the printed fix | refused lookup -> report -> commit -> lookup succeeds | `names-with-dns-source-fix` |
| 10 | Upgrades a managed device that has not started yet, and types the printed line | first start -> refusal -> `ze --dns-server` -> fetch | `first-start-provisioned-without-dns-server` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLookupOrder` | Address, `localhost`, `/etc/hosts`, then the registered client; the name is asked as written; IPv4 addresses come before IPv6 ones; `localhost` needs no file | |
| `TestLookupWithoutClientRefuses` | The refusal, its cause and its fix, for a command, for each of the five cases of the daemon in section 1, and for the same cases on a device that follows a hub. The case of a written server without a source is also run with `system dns-source` on `received configured` and `first-usable`, and no server learned. A failure shown under another fix keeps no line of the lookup's fix, for a fix of one, two and five lines | |
| `TestDialKeepsTheSourcesFamily` | AC-24, and a UDP socket uses the first address | |
| `TestListenerTakesAddressOnly` | AC-33: the shared listener takes an address, no host and `localhost`, and refuses a name before it opens a socket | |
| `TestGokrazyPackerAsksNoName` | AC-34: the vendored packer holds the patch and no lookup | |
| `TestLookupEndsWithTheCallersDeadline` | A slow DNS server does not hold the caller longer than its deadline | |
| `TestDialTriesEachAddress` | AC-22, and the connection check of a caller sees the address | |
| `TestGuardedProgramNeverOpensResolvConf` | On Linux, in a mount namespace (`internal/test/userns`) with the decoy file: the shared dialer, a default HTTP client and a copied transport reach the right server, and the decoy receives nothing | |
| `TestGuardRefusesGoResolver` | AC-21. It needs no mount namespace, so it runs on macOS too, where Go otherwise asks the system | |
| `TestEveryProgramSetsTheGuard` | Each `main` that can connect calls the guard before anything else | |
| `TestLeKeepsTheMachinesResolver` | R-6 | |
| `TestNameResolutionRefusesEachForm` | AC-20, one refused example for each form, an unneeded exception, and too few files. The function that reads a port name is accepted | |
| `TestNameResolutionReadsVendoredPackages` | A-3: a linked vendored package that builds a resolver, or calls Go's default one, is refused without an exception. Each package of the table in section 2 that keeps such a call has its exception, and the packer needs none. A package that no shipped program links is not judged | |
| `TestCaptureFilterRefusesHostName` | AC-27, for each place of a filter where a host can stand, with port names, hardware addresses and prefixes accepted | |
| `TestEnvLogDestination` | AC-28, one case for each row of the table, one for each form that its last row names, and an IPv6 address with a port and without. Each row is run bare, quoted and with a comment after it, and the empty and the absent destination are separate cases. `log.enable` false stands before and after the destination. The present test of that name expects `destination syslog`, which is the defect, so it changes | |
| `TestExaBGPLogValuesReadAsExaBGP` | AC-28: each row of the table on how the two values are read | |
| `TestExaBGPEnvKeepsOtherKeys` | AC-28: a complete file as ExaBGP 6.0 writes it. The text for every key but `log.destination` and `log.enable` equals the text recorded from the command before this work | |
| `TestExaBGPDestinationStatesSource` | The parent spec's test, changed: a source is written only for a host, so none for `stdout`, `syslog`, an empty value, or a value without `host:` | |
| `TestLogDestinationRestartReport` | AC-36: the comparison for a changed, a first, a deleted and a restored destination, a changed source, a changed backend, and one log line for each new difference. The last sentence names the variable of the setting that differs. A start whose environment holds another destination than the configuration is reported, and one whose configuration holds no log setting is not. A program that is no daemon reports nothing | |
| `TestCommitAnswerNamesRestart` | AC-36: the warning in the answer of each commit form of the SSH editor and of the web interface, read after the reload. None when the two agree | |
| `TestDaemonIgnoresDNSServerOption` | AC-30: one log line, and no query to that address | |
| `TestSDKRegistersTheHubLookup` | A forked plugin asks the hub, and a plugin inside the daemon registers nothing | |
| `TestContainerInheritsRouterServers` | AC-14, AC-15 | |
| `TestSyslogDestinationIsAnAddress` | AC-18 | |
| `TestSupportArchiveListsZeServers` | AC-19 | |
| `TestCoAListRepeatsTheLookup` | A name that resolves later opens the port, a changed answer changes the list, a failed lookup changes nothing | |
| `TestCoASecretOfNamedServer` | AC-23 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| port of `--dns-server` | 1-65535 | 65535 | 0 | 65536 |
| names listed in `doctor-dns-no-server` | 0-16 | 16 | N/A | the 17th is counted and not listed |

### Functional Tests

A program under `internal/test/fixture` enters a mount namespace of its own,
places the decoy file over `/etc/resolv.conf`, checks that the decoy records a
query sent to it, and then starts `ze`. The tests marked "decoy" use it.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ping-name-uses-ze-resolver` | `test/plugin/` | AC-1, decoy | |
| `names-use-ze-resolver` | `test/plugin/` | AC-2, decoy | |
| `names-without-dns-server` | `test/plugin/` | AC-4, AC-5, decoy | |
| `names-with-learned-server` | `test/plugin/` | AC-6, decoy | |
| `names-with-dns-source-fix` | `test/plugin/` | AC-32, decoy | |
| `coa-secret-of-named-server` | `test/plugin/` | AC-23 | |
| `dial-keeps-source-family` | `test/plugin/` | AC-24: a TACACS+ server for TCP and an NTP server for UDP, each recording which address was tried | |
| `support-archive-lists-ze-servers` | `test/plugin/` | AC-19. The program places a file with the marker over `/etc/resolv.conf`, checks that it reads the marker there, and then asks for the archive | |
| `listener-refuses-name` | `test/ui/` | AC-33, decoy | |
| `appliance-build-no-dns-warning` | `test/appliance/` | AC-34, decoy. It needs a driver of the kind that `appliance-mpls-qemu` uses: the driver builds an image and keeps the output, and boots nothing. It runs on Linux only, and like the others there it skips with exit status 0 when a tool is missing. So a pass can be a skip, and `TestGokrazyPackerAsksNoName` with the source check carries the proof on every machine | |
| `first-start-provisioned-without-dns-server` | `test/managed/` | AC-35, decoy | |
| `names-from-forked-plugin` | `test/plugin/` | AC-7, decoy | |
| `resolve-pipe-without-client` | `test/plugin/` | AC-16 | |
| `cli-host-name-needs-dns-server` | `test/ui/` | AC-8, AC-9, decoy | |
| `names-with-sourceless-servers` | `test/plugin/` | AC-25, decoy | |
| `resolve-prints-dns-server` | `test/ui/` | AC-26, decoy | |
| `capture-filter-host-name` | `test/plugin/` | AC-27, decoy | |
| `web-only-name-needs-dns-server` | `test/ui/` | AC-29, decoy. It stands beside `web-only-interrupt-graceful`, because the web suite collects `.wb` files only and can neither pass `--dns-server` nor place the decoy | |
| `daemon-ignores-dns-server-option` | `test/plugin/` | AC-30 | |
| `managed-hub-name-corrected-on-device` | `test/managed/` | AC-31, with a hub and a device that are both `ze start` | |
| `dns-server-is-an-address` | `test/ui/` | AC-10, decoy | |
| `syslog-destination-is-an-address` | `test/parse/` | AC-18, the commit | |
| `start-with-syslog-name` | `test/plugin/` | AC-18, the start, from the file and from the variable, decoy, with the printed text | |
| `log-destination-needs-restart` | `test/plugin/` | AC-36, with two collectors: the printed lines typed over SSH, the answer, the log line, the finding, the commit that goes back, and the restart | |
| `log-destination-needs-restart-web` | `test/web/` | AC-36, the answer of a commit in the web interface | |
| `exabgp-migrate-log-destination` | `test/parse/` | AC-28, with `ze config validate` on each result and on that of the complete file | |
| `init-managed-name-needs-dns-server` | `test/managed/` | AC-11 | |
| `first-start-hub-by-name` | `test/managed/` | AC-12, AC-13, decoy | |
| `container-inherits-router-resolvers` | `test/container/` | AC-14, AC-15. The existing `container-resolver-list` is changed to expect no host server | |
| `doctor-names-not-checked` | `test/ui/` | AC-17, decoy. The archive server records each request it receives | |
| `resolve-offline-needs-server` | `test/ui/` | AC-26. The test of `spec-no-built-in-servers.md` is changed to expect the two lines of section 4 | |

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| the DNS scenarios of the IPsec lab | `internal/le/interoplab/ipsec` | strongSwan, dnsmasq | AC-3: `system name-server` names dnsmasq, the mounted file names the decoy | |
| `access-up` of the home lab | `internal/le/interoplab/topology` | strongSwan, Knot | The peer named `vpn.example.net` resolves through `system name-server`, with a decoy mounted | |

## Subsystems changed

- `internal/core/network` - the lookup, its registration, the dialer, the listener, the HTTP transport, and the guard
- `internal/core/vrfnet` - its dial refuses a name
- `internal/plugins/skills` - the dial of `show agent context`
- `internal/core/probe` - the names of `ping`, `traceroute` and the other probes
- `internal/core/fetch` - the server name of a TFTP download
- `internal/core/diagnostic` - the two reachability probes of `ze doctor`
- `internal/core/slogutil` - a syslog destination is an address, and the record of where the running log goes
- `internal/component/cli` - the answer of a commit says that the log needs a restart
- `internal/component/web` - the same answer in the web interface
- `internal/core/crashlog` - the same for the crash record
- `internal/component/hub` - the YANG leaf of the syslog destination
- `internal/component/radius` - RADIUS servers written as names
- `internal/component/ike/engine` - IPsec peers, certificate URLs and OCSP responders written as names
- `internal/component/l2tp/plugins/authradius` - the list of addresses allowed to send CoA requests
- `internal/component/command` - the `resolve` pipe
- `internal/component/resolve` - `show dns lookup`, the DNS client an offline command builds, and the options and refusals of `ze resolve`
- `internal/component/config/system` - the DNS probe of `ze doctor`
- `internal/component/config/cli` - the reachability probes of `ze config edit`
- `internal/component/cli/sshclient` - `ze cli --host`
- `internal/component/plugin/cli` - a plugin command that connects to a hub
- `internal/component/plugin/server` - reads the registration at its new home
- `internal/component/tacacs/cli` - the TACACS+ probe command
- `internal/component/support` - the support archive stops copying the host's file
- `internal/component/config` - the check of the syslog destination refuses a name
- `internal/exabgp/migration` - what the log destination of ExaBGP and `log.enable` become
- `internal/plugins/diag` - `tcp-check`, and the filter of `show capture interface`
- `internal/plugins/ntp` - the time queries and their doctor probe
- `internal/plugins/container/network` - the servers a container inherits
- `internal/plugins/container/registry` - image downloads
- `internal/plugins/addressgroup` - its own dial code becomes the shared one
- `internal/plugins/init` - `ze init --managed --dns-server`
- `internal/mrt` - downloads of MRT files
- `internal/plugins/update-cmd` - the listener of `ze update serve`
- `internal/appliance` - pushes to a device, the managed keys of an image, and a build that asks for no name
- `pkg/plugin/rpc` - the registration moves out
- `pkg/plugin/sdk` - a forked plugin registers its lookup
- `pkg/zefs` - the store key of the first start's DNS server
- `cmd/ze` - `--dns-server`, the guard, the first start, the lookup of the hub, the lines of the fix on a managed device, the report, and the listener of the profiling server
- `cmd/ze-installer` - the guard
- `internal/le/arch` - the source check
- `internal/le/vendorpatch` - the patch of gokrazy's packer

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | No new leaf. `environment log destination` loses its default and gains a check. The help of the `listen` argument of `update serve start` says that it takes an address |
| YANG validation constraints | Yes | The destination admits an address with an optional port, `localhost`, a socket path or nothing |
| YANG custom validators | Yes | None new: the check that `register_syslog_zone.go` registers for that leaf grows. A pattern cannot state the choice with a readable refusal |
| CLI commands/flags | Yes | `ze --dns-server`, and `--dns-server` of `ze init --managed` and of the appliance builder's managed option |
| CLI grammar (keyword before value) | Yes | The option precedes its value and the command |
| Editor autocomplete | N-A | No value set to offer |
| Functional test for new RPC/API | N-A | No new RPC |
| Pipe completeness | Yes | The `resolve` pipe refuses where it cannot answer |
| Env var registration | Yes | `ze.dns.server` |
| Doctor check for runtime dependencies | Yes | No new file, port or service. `/etc/hosts` may be absent |
| Doctor code per problem class | Yes | New: `doctor-dns-no-server`, `doctor-log-destination-name`, and `doctor-log-destination-restart`. A single name that does not resolve keeps the code of its service |
| Prometheus counters/metrics | N-A | The DNS client's counters cover the new queries |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP message changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/dns-resolver.md`, `features/containers.md`, `features/resolution-cli-and-pipes.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/config-reference.md`, `docs/guide/logging.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| 4 | API/RPC added/changed? | Yes | `internal/plugins/resolve-cmd/yang/ze-resolve-cmd.yang` says that a lookup falls back to the system resolver |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/fleet-config.md`, `self-update.md`, `containers.md`, `health-checks.md`, `appliance.md`, `operations.md`, `ipsec.md`, `radius.md`, `tacacs.md`, `production-diagnostics.md`, `environment-variables.md`; `docs/features/exabgp-compatibility.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/README.md`: a plugin that dials a name asks the hub |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, for the decoy; `docs/architecture/testing/interop.md`, for the two labs |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See Public Pages |
| 12 | Internal architecture changed? | Yes | `docs/architecture/resolve.md`, `container/network.md`, `fleet-config.md`, `module-tiers.md`, `doctor-and-health-checks.md`, `diagnostics/production-diagnostics.md`, `diagnostics/packet-capture.md`, `diagnostics/crash-capture.md`, `docs/features/dns-resolver.md`, and `appliance/builder.md`, which describes the packer patch that grows. `appliance/self-update.md` stays as it is: it describes `ze update serve` and says nothing of the address it listens on. The guide `self-update.md` (row 6) does |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every page above that writes a server as a name |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `dns-resolver.md`, `containers.md`, `resolution-cli-and-pipes.md` | They do not say that every name goes through Ze's DNS client | 6 |
| User documentation (`docs/guide/`, `docs/features/`) | `configuration.md`, `command-reference.md`, `command-catalogue.md`, `containers.md`, `fleet-config.md`, `self-update.md`, `health-checks.md`, `appliance.md`, `operations.md`, `logging.md`, `ipsec.md`, `radius.md`, `tacacs.md`, `production-diagnostics.md`, `environment-variables.md`, `docs/features/dns-resolver.md`, `docs/features/exabgp-compatibility.md` | The option and its variable, the first start and the correction of a managed device, the servers of a container, the syslog address, the restart that a changed log destination needs, what the ExaBGP log settings become, the address in a capture filter and in `--listen`, and the need for a name server beside a name | each phase, its own pages |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | searched at implementation for `--host` and for servers written as names | An example that needs a DNS server | 6 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: a search of `docs`, `features` and `website/features` for `resolv.conf` found no comparison page | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `dns.md`, `system.md`, `containers.md`, `command-reference.md`, `command-catalog.md` | The first two also show a default of `/tmp/resolv.conf` that no longer exists | wiki sync |

## Design presentation

### What changes

Ze asks its own DNS servers for every name, and never those of the host. A name
with no DNS server to ask is refused, and the message gives the line to type. On
an engineer's laptop a command takes an address or `--dns-server`. A managed
device whose hub has a name is given a DNS server at `ze init`. The update server
listens on an address, and no longer on a name. A commit that changes where the
log goes says that Ze must be restarted. A check on the source keeps new code on
the same path.

This spec lands third, after `spec-outbound-source-address-explicit.md` and
`spec-no-built-in-servers.md`.

### Before and after

1. A RADIUS server is `radius.example.net`, `system name-server` is 192.0.2.53, and the host's `resolv.conf` names 192.0.2.99. Before, Ze asks 192.0.2.99, and that server chooses who checks the passwords. After, Ze asks 192.0.2.53 and 192.0.2.99 receives nothing.
2. The same router with no `system name-server`. Before, the login works through 192.0.2.99. After, Ze starts, the login by RADIUS fails, and `ze doctor` shows `set system name-server 192.0.2.53 source-address auto`.
3. `ze cli --host router1` on a laptop. Before, the laptop's DNS is asked. After, the command is refused and shows `ze cli --host 192.0.2.1` and `ze --dns-server 192.0.2.53 cli --host router1.example.net`.
4. `ze init --managed` with the hub `hub.example.net:1791`. Before, it is accepted, and the first start asks the host's DNS. After, it needs `--dns-server 192.0.2.53`, or the hub's address.
5. A container with no `name-server` on a router that learned its DNS server by DHCP. Before, the container gets what the host's file holds. After, it gets the learned server.
6. `ze resolve irr --server whois.radb.net as-set AS-EXAMPLE` on a laptop. Before, the laptop's DNS is asked for `whois.radb.net`. After, the command is refused, and `ze --dns-server 192.0.2.53 resolve irr --server whois.radb.net as-set AS-EXAMPLE` works.
7. `ze exabgp migrate --env` with `destination = host:192.0.2.1`. Before, it writes `destination host:192.0.2.1`, which is no address, and no backend, so nothing goes to the collector. After, it writes `backend syslog`, `destination 192.0.2.1:514` and `source-address auto`, and the collector receives the log. ExaBGP 5.0 contacted nobody for such a value, and Ze will. With `enable = false` in the same file, Ze writes no destination and says why.
8. A managed device is given a configuration that names its hub `hub.example.net:1791` and has no DNS server. Before, the host's DNS is asked. After, the device cannot find its hub, and `ze show doctor` prints the lines to type: leave the fleet, set a name server, commit, rejoin. The device then connects, and the operator adopts its version on the hub.
9. `ze update serve --listen router1:8080`. Before, the host's DNS is asked for the address to listen on. After, the command is refused and shows `ze update serve --listen 192.0.2.1:8080`.
10. A commit moves the syslog destination from 192.0.2.50 to 192.0.2.60 on a running router. Before, the answer says that the commit was applied, and the log still goes to 192.0.2.50. After, the log still goes there, and the answer says so, shows `run request restart`, and says that a variable in the environment that starts Ze would win over the configuration.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Correct each place by itself | About 40 places today, and the next one is forgotten |
| Give Go's resolver a function that dials Ze's server | Go still opens `resolv.conf`, for its options and its server list |
| Only replace Go's default resolver | Go may open the file before it refuses, and a caller with its own resolver escapes |
| Only a source check | It finds a resolver in the source. It does not see which vendored code a name reaches when Ze runs, and the guard refuses that |
| `forbidigo` in place of a new check | It is off under `cmd/`, and it cannot refuse a dialer because it has no resolver |
| Leave commands on a laptop as they are, as `ssh router1` behaves | The ruling forbids reading the file anywhere in Ze |
| Use the Ze configuration of the laptop, if it has one, for `ze cli --host` | The same command would answer differently on two machines, with no visible reason |
| Wait at the first start for a DHCP client | None runs before the configuration is fetched |
| Let an early lookup wait for the DNS client | A start would hang on a name. A refusal and a retry are visible |
| A `search` list in Ze's configuration | Nobody asked for it, and a full name always works |
| Resolve the name in a capture filter through Ze's lookup | The filter is compiled once, so a name with a changed address would show nothing. An address says what is captured |
| Ask a learned server while the configured ones state no source address | The parent spec forbids it: the operator chose the configured servers |
| Let a device that follows a hub accept this one change | It would be a way past the freeze, and a hub push could overwrite it. Leaving the fleet and rejoining does the same with commands that exist |
| Keep the DNS server of `ze init --managed` for a device that has a configuration | The device would ask a server that its configuration does not show |
| Look up the name given to a listener | The answer would be an address of this machine, which the operator knows, and the listener would depend on a DNS server |
| Move the running log to a changed destination | Every handler would need a level of indirection, the crash record a second dial, and a forked plugin would still keep its own. A warning with the restart command is simpler |
| Leave the lookup in gokrazy's packer as an exception | The guard refuses it, so every `ze appliance build` would warn about a DNS fault that does not exist |

### Not changed, by an agent's reading

- `./le` keeps the resolver of the developer's machine. The ruling says "Ze itself", and a shipped `ze` links none of it.
- `/etc/hosts` is still read. The ruling concerns DNS servers, and that file contacts nobody.
- A short name is not completed from any list.

### Documents departed from

- `docs/architecture/resolve.md` and `docs/features/dns-resolver.md`, "Design decisions", the same row of 2026-12-14. The ban on `resolv.conf` stands. What changes is the list of places a DNS server may come from. The row allows the configuration, a learned server, and the options of offline `ze resolve`. Afterwards it also allows `--dns-server` or `ze.dns.server` for every command without a daemon, and the server that `ze init --managed` stores for the first start. Both are given by the operator. A new dated row follows only once Thomas approves this design.
- `docs/architecture/container/network.md`, "Config" and the Contribute row: the page says that a container inherits servers from the host's `/etc/resolv.conf`. Afterwards it inherits those the router uses.
- `docs/architecture/testing/interop.md`, "The IPsec name server", and the text on the home lab: the page says that a mounted `resolv.conf` tells Ze which server to ask. Afterwards the configuration does, and the mounted file is the decoy.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Ze opens its log before it has a DNS client. Example: `environment log destination logs.example.net:514`. Today that name works, but only because Go asks the servers in the host's `resolv.conf`, which your ruling forbids. Must the syslog server be written as an address? | (a) recommended: yes. A name is refused at commit, and log lines reach the collector from the moment the configuration is read. The cost: a collector that changes its address needs an edit on each router; (b) no: a name is accepted, and such a collector needs an edit only in the DNS. Ze logs to standard error until one of its own DNS servers resolves it, so the first lines of each start never reach the collector. In both options, the crash record goes to a collector only when `ze.log.destination` already holds its address as Ze starts. Ze reads that before any configuration, so at a normal start a destination written only in the configuration does not receive it | |

## Implementation Steps

Each phase converts its own configurations, tests and pages.

1. **Phase: Wiring (MANDATORY FIRST)** -- the lookup and its registration, the decoy, the source check with the present places as exceptions
   - Tests: the tests of the Wiring table, all red; `TestLookupOrder`, `TestLookupWithoutClientRefuses`
   - Verify: the decoy records a query for each place of AC-1 and AC-2. The check lists every place of section 3, which proves the list
2. **Phase: the shared ways to connect** -- dialer, UDP helper, listener with its two users, transport, the guard in each program, the patch of the packer, the SDK
   - Tests: AC-7, AC-21, AC-22, AC-24, AC-33, AC-34; `TestListenerTakesAddressOnly`, `TestGokrazyPackerAsksNoName`, `TestDialTriesEachAddress`, `TestDialKeepsTheSourcesFamily`, `TestLookupEndsWithTheCallersDeadline`, `TestGuardedProgramNeverOpensResolvConf`, `TestGuardRefusesGoResolver`, `TestEveryProgramSetsTheGuard`, `TestLeKeepsTheMachinesResolver`, `TestSDKRegistersTheHubLookup`, `names-from-forked-plugin`
   - Verify: every place that only dials a name is right, and its exception is deleted
3. **Phase: the callers with a lookup of their own** -- RADIUS, CoA, IPsec, probes, TFTP, NTP, the `resolve` pipe, `show dns lookup`, the capture filter, `ze doctor` with its report, and the two labs
   - Tests: AC-1 to AC-6, AC-16, AC-17, AC-23, AC-25, AC-27, AC-32, the interop scenarios
   - Verify: no exception is left for these files
4. **Phase: commands and the first start** -- `--dns-server`, `ze resolve`, `ze start --web-only`, `ze init --managed`, the store key, the appliance builder, the fix on a device that follows a hub
   - Tests: AC-8 to AC-13, AC-26, AC-29 to AC-31, AC-35
   - Verify: every message of sections 4 and 5, typed as shown, works
5. **Phase: the readers of the file, and logging** -- containers, support archive, syslog destination, the report that it needs a restart, the ExaBGP migration of it
   - Tests: AC-14, AC-15, AC-18, AC-19, AC-28, AC-36
   - Verify: a search of the shipped code for `resolv.conf` finds only the writers
6. **Phase: the check is closed** -- the last exceptions are judged, and the remaining pages follow
   - Tests: AC-20, `TestNameResolutionReadsVendoredPackages`
   - Verify: each remaining exception has a reason that is not "to be converted"

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every row of section 3 is converted, or names the exception that covers it |
| Correctness | The deadline of a caller includes the lookup. The checks on a connection see the address |
| Naming | `--dns-server` and `ze.dns.server` |
| Data flow | One registration. No second cache |
| Operator errors and doctor codes | Every refusal gives a line that works when typed |
| Rule: `ai/rules/plugins.md` | The SDK stays generic, and the lookup names no plugin |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| No use of Go's resolver in a shipped program | `./le arch name-resolution` |
| No query to the host's server | the decoy tests |
| The old registration is gone | search for `RegisterDNSResolver` in `pkg/plugin/rpc` |
| Pages corrected | search `docs`, `features` and `../wiki` for `resolv.conf` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Who chooses the server | The host's DNS server can no longer choose the RADIUS server, the VPN peer or the hub |
| Fail open | A failed lookup never widens the CoA allow list, and never accepts a peer |
| Denied addresses | The refusal of `certURLClient` still judges the address that is dialed, not the name |
| Input validation | `--dns-server` admits an address and a port only |
| Information leak | The support archive holds no text of the host's file |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior |
| Lint failure | Fix inline |
| Functional test fails | Check the AC |
| Audit finds a missing AC | Back to the relevant phase |
| 3 fix attempts failed | Stop, report, ask |

## Design Insights

- The ruling was obeyed where servers are selected and missed where connections are made. The word `resolv.conf` is absent from the code that breaks the rule, so a search for it finds nothing.
- Two labs worked around the defect and wrote down why. A test setup that has to change the host to make Ze behave is a defect report.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/parser-refuses-a-form-its-producer-emits.md` | 2026-12-23 | `ParseExaBGPEnv`, `MapEnvToZe`: the keys of ExaBGP's env file other than the two log values. This spec records it and does not correct it. The row is listed here only until the spec that will correct it exists, and then moves there |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The registration moves to `internal/core/network` | The dialer reads the one in `pkg/plugin/rpc` | That package imports the logging package, and the parent spec makes logging use the UDP helper. The import would close a circle |
| `/etc/hosts` is still read | Ze's DNS client alone | It contacts nobody, and the ruling concerns DNS servers. This is an agent's reading |
| One option before the command | An option on each command that takes a host | One place to learn, and `--server` is there already |
| The stored DNS server serves the first start only | Keep it as a permanent fallback | The configuration would no longer say which servers the device asks |
| An offline name with no server is "not checked" | Report it as unreachable | The offline command cannot see learned servers |

## Known Limitations

- A short name that relied on a `search` list must be written in full.
- Names are resolved in the main network instance, also for a server reached through another one, as for the names of today's plugins.
- A name that only a VPN client or the operating system's own directory knows does not resolve. The commands take the address or that network's DNS server.
- When the guard refuses unconverted code, Go may have opened the file first. No query is sent.
- A capture filter takes no host name, a listener takes none but `localhost`, and the syslog destination takes none but `localhost` (choice C-1).
- A changed log destination reaches the whole log only after a restart. The answer of a commit says so over SSH and in the web interface. For REST, gRPC and gNMI, the log and `ze show doctor` say it.
- When a log setting is deleted from the configuration and Ze then updates itself before a restart, the report ends although the log keeps its old destination. The new Ze finds that destination in its environment alone, as on a router whose log is set by variables. A restart corrects the log.
- `ze exabgp migrate --env` reads the values of `log.destination` and `log.enable` as ExaBGP does, and not every form of the key. `enable: false`, a key in another letter case and a value continued on the next line are still not read, for these two keys as for all others. The journal row records this, and what the command misreads in the values of the other keys.
- A managed device that is corrected on the device applies nothing from its hub until the hub adopts its version.

## Review Gate

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-36 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, `./le test functional` for `parse`, `plugin`, `ui`, `web`, `managed`, `appliance` and `container` with the tests named above, and the two labs. No agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for the two labs

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)
