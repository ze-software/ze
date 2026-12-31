# Spec: cli-command-tunnel-0 -- One command through a tunnel (Umbrella)

| Field | Value |
|-------|-------|
| Status | skeleton |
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

This umbrella changes no code. It holds what binds every child: Thomas's words,
the security rules, and the list of tunnels. Its Status stays `skeleton`
because a design that changes no directory has no design documents to answer.
The design to judge and approve is in each child. Child 1 restates every rule
it needs and can be approved alone.

`./le spec design check` therefore answers three things for this file: no
"Design documents" section, no "Design presentation" section, and no judgment.
On 2026-12-27, 19 of the 24 other umbrella specs had neither section, and this
one follows them. The five that have both (`fault-investigation`, `fleet`,
`fleet-ui`, `onie` and `sla`) are at `ready`. This file owes no judgment of its
own while its children carry the designs.

## Task

An operator types a Ze command on their own computer. The command runs on a
machine of the fleet, through a tunnel that Ze opens for that command and
closes with it. Nothing else uses the tunnel. The operator's configuration
says which tunnel a target uses.

### What Thomas said (verbatim)

| # | Words |
|---|-------|
| 1 | "yes you are right thar rhe command tp request a command with fleet but we should be able to commect to the fleet machine ans run the command from a local machine. for example the local machind could have a wireguard conf with the fleet and bring it up on demand when in need to run a command" |
| 2 | Asked whether the tunnel ends on the hub (recommended), on each router, or both: "yes. ut only the command is going through whatever tunnel we create" |
| 3 | "and it is not always up only when running command" |
| 4 | "or at least it should be an option" |
| 5 | "and not route any traffic via the tunnel but thr command" |
| 6 | "ssh os fine as one of the tunneling tech" ("os" is "is") |
| 7 | "no order the config decide what should be used" |
| 8 | "if we can bring a tunnel we can use it from the commands" |
| 9 | "so ipsec, etc also options" |
| 10 | "need to be secure tho" (typed after he was told that GRE and similar tunnels encrypt nothing themselves) |

### Readings, not rulings

The main session read his words as follows. These are not his words, and he can
correct any of them.

| Words | Reading |
|-------|---------|
| 1, 2 | The hub is the first end point. The computer's side is the same when the end point is a router. WireGuard is his example, not a fixed choice. |
| 3, 4 | A saved target can open its tunnel for one command. He does not say that this is the only way he wants. No child builds a tunnel that stays up; see "A tunnel that is always up". |
| 5 | Hard requirement for every technology: only the command's own connection enters the tunnel, in both directions. |
| 6 | A tunnel is one small interface that gives the SSH client its connection. Each technology registers itself. |
| 7 | A target names one tunnel, or none. Ze has no default technology, chooses nothing, and falls back to nothing. |
| 8 | Any tunnel that Ze can bring up may be named, if it meets the rules below. Every Ze command that connects to a remote Ze uses the target's tunnel. |
| 9 | IPsec is wanted. The other tunnels of Ze are listed and judged below. |
| 10 | A tunnel qualifies only if it encrypts and authenticates both ends itself. |

## Children

The order is the order of building. It is not a preference.

| Child | Content | State |
|-------|---------|-------|
| `spec-cli-command-tunnel-1-ssh.md` | Configuration, the one connection point, registration, errors, the SSH technology, forwarding on the hub | Designed, complete, stands alone |
| `spec-cli-command-tunnel-2-wireguard.md` | WireGuard inside the ze process | Skeleton. Waits for a module decision by Thomas |
| `spec-cli-command-tunnel-3-kernel-tunnels.md` | Tunnels of the Linux kernel in a private network namespace, IPsec first | Skeleton. Waits for facts named there, and for Thomas: his decision of 2026-12-18 keeps the IPsec engine in the daemon only |

The shared contract is in child 1, "What a technology provides to register".

## The tunnels Ze can bring up

Read from the code on 2026-12-27. "Alone" means that only the command's
connection can enter.

| Tunnel | Where in Ze | Encrypts and authenticates | For one command, alone | Needs on the computer | Result |
|--------|-------------|----------------------------|------------------------|-----------------------|--------|
| SSH | `internal/component/cli/sshclient` with the vendored `golang.org/x/crypto/ssh` | Yes | Yes: a channel inside the process | Nothing. Any system Ze runs on. | Qualifies: child 1 |
| WireGuard in the process | Module `golang.zx2c4.com/wireguard`, in `go.mod` as an indirect module. Its device and in-process network stack are not vendored. | Yes | Yes by design of the module: no interface and no route. To prove in child 2. | Nothing. Needs another module. | Qualifies when Thomas accepts the module: child 2 |
| WireGuard in the kernel | `list wireguard` in `internal/component/iface/yang/ze-iface-conf.yang` | Yes | Not without a private namespace | Linux and administrator rights | Child 3 method; useful only if child 2's module is refused |
| IPsec with IKEv2 | `internal/component/ike`. The engine runs only inside the daemon (`engine/register.go`, `RunsInProcessOnly`). Encryption is done by the Linux kernel or by VPP (`dataplane/`). | Yes | Not without a private namespace | Linux and administrator rights | Child 3 |
| L2TPv2 | `internal/component/l2tp`, kernel devices | No | Not without a private namespace | Linux and administrator rights | Refused alone. Inside IPsec: child 3, later |
| GRE, GRETAP, IP6GRE, IP6GRETAP | `list tunnel` in `ze-iface-conf.yang` | No | Not without a private namespace | Linux and administrator rights | As L2TPv2 |
| IPIP, SIT, IP6TNL, IPIP6 | `list tunnel` | No | Not without a private namespace | Linux and administrator rights | As L2TPv2 |
| VXLAN | `list tunnel` | No | Not without a private namespace | Linux and administrator rights | As L2TPv2 |
| PPPoE | `list pppoe-client` | No | Works on one Ethernet segment only | Linux and administrator rights | Not a way to reach a far machine |
| OpenVPN | Not built. `plan/post-release/features/spec-openvpn.md` | Not verified | Not verified | Not verified | When built, it registers if it passes the contract |

A target that names a tunnel which does not encrypt is refused by the
configuration: "tunnel hub: gre does not encrypt or authenticate; a command
tunnel must do both", with the names of the registered technologies that do as
the fix.

An unencrypted tunnel inside IPsec qualifies only when Ze has verified that the
IPsec protection is in place before the first packet. This matters, because the
Linux kernel sends a packet unprotected when no IPsec policy matches it
(`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, the fact of 2026-12-23).

## Security

These rules bind every child. Each has an acceptance criterion and a test below.

### Rules

1. **Both ends are proven.** SSH host keys are checked at every hop, and no option accepts any key. A WireGuard peer key is configured. An IPsec peer is authenticated. An unknown or changed key stops the command.
2. **The tunnel adds to the target's own security and replaces none of it.** The SSH login, host key check, authorization and audit of the target stay complete inside the tunnel.
3. **Keys and passwords.** A key file or store that holds a tunnel key is readable by its owner only, or Ze refuses it. Ze masks keys and passwords on every display, log, transcript and support bundle. They are never on a command line. Ze clears its own copy after use where the library allows it, and writes it nowhere else. Ze finds the target first and its login second: what is stored for one target never goes to another, and what belongs to the target never goes to the gateway.
4. **The far side is closed by default, and never leads to itself.** Forwarding on the hub is off unless configured, is limited to named users and named targets, is authorized and audited each time, and is bounded in number and in time. A commit that removes a permission closes what it had permitted. The hub itself cannot be reached through a forward, whatever a list permits: an unspecified, loopback, multicast, link-local or broadcast address, and every address of the hub in every network instance, are refused at each open, in IPv4, in IPv6 and in the IPv4-in-IPv6 form, and the real ends of the connection are checked again before the first byte. No service of the hub ever takes a forwarded caller for a local one.
5. **Fail closed.** No fallback to another tunnel, no weaker algorithm, no direct connection. A target behind a tunnel is chosen by its name. Its address typed in place of the name is refused, and so is a DNS name that resolves to that address. A saved name is a configured target or an error, never a DNS name. When Ze cannot read which target needs a tunnel, or a file or folder that the operator named does not exist, only this computer's own daemon can be reached. An end that goes silent ends the command within a stated time.
6. **Only the command enters, and nothing comes back.** No other program can use the tunnel, and the far end reaches nothing on the computer.

The shared part keeps the rules on names, on an unreadable configuration, on
whose login goes where, and on a silent end. Child 1 proves them once for every
technology: its AC-10, AC-11, AC-31, AC-33, AC-34, AC-40, AC-41 and AC-50, with
`TestTunnelledAddressIsRefusedByName`, `TestUnreadableConfigStopsRemoteCommand`,
`TestSilentFarEndIsBounded`, `TestCredentialsBelongToTheirTarget`,
`TestTargetUserPrecedence`, `TestSavedNameNeverBecomesADNSName`,
`TestNamedFileMissingStopsRemoteCommand` and
`TestNameOfATunnelledTargetIsRefused`. Its AC-19, with
`TestForwardNeverReachesTheHub`, proves that a forward never reaches the hub,
and its AC-20 proves the commit that removes a permission on the hub. Each
technology also passes the shared conformance tests.

### Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | For each technology, the far end presents an unknown key, then a changed key | The command prints which end failed and the fix, exits with status 1, and sends no password to that end | None |
| AC-2 | A user whose profile denies a command runs it through each technology | The target denies it and audits it, as for a direct login | The audit shows the address the target sees |
| AC-3 | A key file that others can read; then a good one, with a search of every display, log, transcript and bundle after the command | The first is refused with the permission to set. The second works, and the search finds no key or password | The public key and the end point are shown; they are not secrets |
| AC-4 | A far side with nothing configured; then one permitted user and target; then too many, and too long; then, for a technology whose far side forwards (SSH), a forward asked to open the hub itself, by each form of its address, with a list that holds every address | The first is refused. The second connects. The third is refused or closed at its limit. The last is refused each time, and the hub's own services see no login from it. Each is in the audit log | None |
| AC-5 | The named tunnel fails at each stage, while a direct path and a second tunnel work | The command prints the tunnel's error and exits with status 1; the direct target and the second tunnel count zero connections | None |
| AC-6 | A second process on the computer, and the far end, try to enter during a command | The second process gets the result it had before the command. The far end's attempts are refused or dropped, and the command prints its answer | WireGuard's in-process stack may answer a ping with itself; nothing reaches the computer |

### Tests

| AC | SSH (child 1) | WireGuard (child 2) | Kernel tunnels (child 3) |
|----|---------------|---------------------|--------------------------|
| AC-1 | `TestTunnelHopsCheckHostKeysStrictly` | `TestWireGuardWrongPeerKeyStopsTheCommand` | `TestIPsecUnauthenticatedPeerStopsTheCommand` |
| AC-2 | `test/plugin/cli-tunnel-ssh-command.ci` | `test/plugin/cli-tunnel-wireguard-command.ci` | `test/ipsec/cli-tunnel-ipsec-command.ci` |
| AC-3 | `TestTunnelSecretsStayOutOfOutput` | `TestWireGuardKeyFileIsOwnerOnlyAndMasked` | `TestIPsecSecretsStayOutOfOutput` |
| AC-4 | `test/plugin/ssh-forward-permission.ci`, `TestForwardNeverReachesTheHub` | `test/firewall/wireguard-command-peer.ci` | `test/ipsec/cli-tunnel-ipsec-far-side.ci` |
| AC-5 | `test/plugin/cli-tunnel-ssh-no-fallback.ci`, `TestSavedNameNeverBecomesADNSName` | `TestWireGuardFailureIsFinal` | `TestNamespaceFailureIsFinal` |
| AC-6 | `test/plugin/cli-tunnel-ssh-only-the-command.ci` | `test/plugin/cli-tunnel-wireguard-only-the-command.ci` | `test/ipsec/cli-tunnel-ipsec-only-the-command.ci` |

### Threats

| Threat | What stops it | What does not |
|--------|---------------|---------------|
| Stolen laptop | The target still asks for its own login. SSH keys stay in the agent, which the operator can lock. The hub removes the user or the peer in one commit. | A key file on an unencrypted disk is readable by the thief. Ze protects it only from other users. A running session on an unlocked screen is open. |
| Stolen tunnel key | It reaches only what the far side permits: with SSH, the named addresses and ports; with WireGuard, the hub's SSH port when the hub's firewall says so. The target's login is still needed. | The thief can guess at the target's login, within its login limit. Ze cannot tell the thief from the owner. |
| Hostile network | Encryption and proof of both ends. A changed key stops the command. | It can block the tunnel, and it sees that a tunnel exists, when, and how much is sent. |
| Hostile hub | The inner SSH login is checked from the computer to the target, so the hub sees ciphertext and cannot pose as the target. It can open nothing toward the computer. | It sees the target's address, the times and the sizes, and can stop the command. When the command runs on the hub itself, the hub sees it. |
| Hostile user on the same computer | No listening port, no interface and no route to use. Files are owner only. | The computer's administrator can read the memory of any process. |

## A tunnel that is always up

An operator who wants one can use the computer's own WireGuard today, with no
change to Ze:

```
$ wg-quick up fleet
$ ze cli --remote 10.99.0.1 -c "show version"
$ wg-quick down fleet
```

This works for the command, but it does not meet Thomas's requirement and is
not offered as equal. It is the system's tunnel: it needs administrator rights,
it carries whatever the system routes into it, and any program on the computer
that talks to that address uses it.

No child designs a tunnel that Ze itself holds between commands. It would need
a background process, and a way in that other programs could try to use.

## Relation to the fleet command relay

The fleet command relay (`docs/architecture/fleet-config.md`, `docs/guide/fleet-config.md`; `spec-fleet-9-device-command-relay`, closed 2026-12-31) lets the hub run a command on a device
over the device's own session. These specs do not change it. The two answer
different needs:

| | Relay (fleet-9) | Tunnel (these specs) |
|---|---|---|
| Who logs in on the router | Nobody: the hub asks for the operator | The operator, with their own account |
| The router can be behind a firewall that blocks the hub's connections | Yes | No: the hub must reach the router's SSH port |
| Typed on the computer | `ze cli --remote hub -c 'request fleet command device edge-01 run "show version"'` | `ze cli --remote edge-01 -c "show version"` |

The first line works with or without a tunnel to the hub.

## Required Reading

- [ ] `ai/doors/system.md` - registration and compile-out rules that each technology follows
- [ ] `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` - why a far side must never connect to itself
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - facts on what the kernel sends unprotected

## Current Behavior

**Source files read:**
- [ ] `internal/component/cli/sshclient/answer.go` - every remote command opens one direct SSH connection; no tunnel exists
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - the interface tunnels of the list above; `gre`, `gretap`, `ipip` and `vxlan` can also run on VPP, which an operator's computer does not have
- [ ] `internal/component/ike/engine/register.go` - the IPsec engine runs in the daemon only
- [ ] `vendor/charm.land/ssh/server.go` - the hub's SSH server forwards nothing

**Behavior to preserve:** a target with no tunnel connects as today.

## Data Flow

### Entry Point
- A Ze command that names a remote target.

### Transformation Path
1. The shared connection point finds the tunnel that the target names and asks its technology for one connection.
2. The SSH login to the target runs inside that connection.
3. Closing the login closes the tunnel.

Child 1 holds the full path, the errors and the census of what changes on the
wire.

### Boundaries Crossed

| Boundary | How |
|----------|-----|
| Computer to far side | The technology's own encrypted protocol |
| Computer to target | SSH inside it, unchanged |

### Integration Points
- `internal/component/cli/sshclient` - the one connection point

## Subsystems changed
- `plan/post-release/features` - the three children. This umbrella owns the split; every product change belongs to a child.

## Implementation Steps
1. Child 1, after Thomas approves it.
2. Child 2 and child 3, in any order, each after its own design is approved.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze cli --remote edge-01 -c "show version"`, target with an `ssh` tunnel | → | Child 1 | `test/plugin/cli-tunnel-ssh-command.ci` |
| The same, with a `wireguard` tunnel | → | Child 2 | `test/plugin/cli-tunnel-wireguard-command.ci` |
| The same, with an `ipsec` tunnel | → | Child 3 | `test/ipsec/cli-tunnel-ipsec-command.ci` |

## 🧪 TDD Test Plan

The umbrella has no test of its own. The table under "Tests" gives the test of
each security rule in each child, and each child holds its full plan.

### Unit Tests

| Child | Where its unit tests are listed |
|-------|---------------------------------|
| 1 | `spec-cli-command-tunnel-1-ssh.md`, "Unit Tests" |
| 2 | `spec-cli-command-tunnel-2-wireguard.md`, "Unit Tests" |
| 3 | `spec-cli-command-tunnel-3-kernel-tunnels.md`, "Unit Tests" |

## Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Does Ze ever hold a tunnel open between commands? | (a) recommended: no; the computer's own WireGuard covers it, with the difference stated above; (b) yes, as a new spec | |

Child 1 has its own choices, C-1 to C-3 in that spec, and one step that only
Thomas can do, C-4. Child 2 has the module decision.

## Known Limitations

- `appliance push` sends an image over HTTPS and does not use these tunnels.
- Two sites with the same private addresses cannot both be targets in one configuration (child 1).

## Checklist

- [ ] Each child: Tests written
- [ ] Each child: Tests FAIL (paste output)
- [ ] Each child: Tests PASS (paste output)
- [ ] The tests of the table above pass in the main checkout, run by the main thread with `./le test functional plugin` and the suites each child names
- [ ] AC-1..AC-6 demonstrated for each technology that ships
