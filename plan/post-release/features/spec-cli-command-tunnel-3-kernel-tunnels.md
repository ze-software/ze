# Spec: cli-command-tunnel-3 -- One command through a tunnel of the Linux kernel, IPsec first

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | Adds a new way to reach a machine. Every supported release feature works without it. |
| RFC gaps | - |
| Depends | `spec-cli-command-tunnel-1-ssh.md` (the shared part) |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

## Task

Some tunnels exist only in the Linux kernel. Ze must keep every other program
out of them. This spec works out one shared way to do that, a private network
namespace, and registers IPsec with IKEv2 as the first technology that uses it.

The words of Thomas, their readings and the security rules are in
`spec-cli-command-tunnel-0-umbrella.md`: "so ipsec, etc also options" and "need
to be secure tho". A tunnel that does not encrypt is refused alone. The place of
IPsec first is a building order, not a preference.

This is a skeleton. It holds the method, the facts found and what must be
proven before a design.

### What the operator would type and see

```
$ ze cli --remote edge-01 -c "show version"
password for operator@edge-01 (10.0.0.7:2222, through tunnel office):
ze 26.12.27 ...
```

On a computer that is not Linux:

```
error: tunnel office: an ipsec command tunnel needs Linux
  why: Ze keeps other programs out of it with a Linux network namespace, which this system does not have
  fix: name an ssh or wireguard tunnel for target edge-01 in ze.conf
```

Without the rights:

```
error: tunnel office: this account cannot create a network namespace
  why: only a private namespace keeps other programs out of an ipsec tunnel
  fix: run the command from an account with the rights CAP_SYS_ADMIN and CAP_NET_ADMIN, or name another tunnel
```

In both cases Ze sends nothing, and does not connect directly.

## The shared method

This is the proposed method. Nothing in it has been run yet.

1. Ze creates a private network namespace that has no name and no path on disk. It ends when the last process and socket that use it end, so a killed command leaves nothing.
2. The tunnel's inner side is in that namespace, with its address and its one route. The namespace has no other link, so nothing in it can reach the network except through the tunnel.
3. The tunnel's outer side, the packets on the real network, uses a socket or link that belongs to the normal namespace.
4. Ze opens the command's one TCP connection inside the private namespace and gives it to the shared part. No other program is in that namespace.
5. A firewall in the private namespace accepts only answers to that connection. The far end can then open nothing.

| Question | Answer |
|----------|--------|
| Rights | Creating a network namespace needs `CAP_SYS_ADMIN`, and the interfaces need `CAP_NET_ADMIN`. A user namespace can give both inside it on systems that allow ordinary users to create one; Ubuntu 23.10 and later restrict it by default. It gives no right over the normal namespace, where the outer side is. |
| Systems | Linux only. Ze refuses the target on others and says why. |
| Who can still enter | The computer's administrator, who can enter any namespace. The threat table of the umbrella states this. |
| VPP | Not used. VPP is a data plane of a router and not of an operator's computer. |

## Required Reading

- [ ] `spec-cli-command-tunnel-0-umbrella.md` - security rules, the list of tunnels
- [ ] `spec-cli-command-tunnel-1-ssh.md` - "What a technology provides to register"
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the decision that the engine runs in the daemon only
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - the engine's data plane and the kernel facts
- [ ] `docs/architecture/config/yang-config-design.md` - an IPsec peer that Ze connects to states `local-address`, an address or `auto`

## Current Behavior

**Source files read:**
- [ ] `internal/component/ike/engine/register.go` - `RunsInProcessOnly: true`: the show commands, the health check, the firewall registry and the event bus are in the daemon. `runEngine` takes a plugin connection and releases every policy and state it installed when it ends
- [ ] `internal/component/ike/dataplane/` - encryption is done by the Linux kernel (XFRM) or by VPP; files listed, not read whole
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - `list tunnel`, `list wireguard`, `list xfrm`
- [ ] `internal/test/userns/userns_linux.go` - runs a test in a user, network and mount namespace of its own with no privilege, and names the AppArmor setting that refuses it

**Facts found:**

| Fact | Consequence |
|------|-------------|
| The IKEv2 engine runs inside the daemon only, by a decision of Thomas of 2026-12-18 ("for now"). His reason: an engine in a separate process installs live tunnels that show, clear, the health check and redistribution do not see (`docs/architecture/ike/ipsec-7-ikev2-engine.md`). | Running it in the `ze cli` process needs a new decision from him. See C-1 and question 1. |
| Only test code was found that creates a network namespace | The method is new product code |
| When no XFRM policy matches a packet, a new namespace accepts it and it leaves unprotected (`ipsec-8-ikev2-child-xfrm.md`, fact of 2026-12-23) | The private namespace must block by default before the tunnel starts, and Ze must verify the protection before the first packet |
| GRE, IPIP, SIT, IP6TNL, VXLAN and L2TPv2 encrypt nothing | Refused alone by the configuration. Inside IPsec they need the check of the row above. |

**Behavior to preserve:** the daemon's IPsec, its state and its configuration; everything child 1 preserves.

## Data Flow

### Entry Point
- The shared part gives the technology the tunnel's configuration and the target's address and port.

### Transformation Path
1. The technology checks the system and the rights, and refuses before it changes anything.
2. It creates the private namespace and sets it to block unprotected packets.
3. IKEv2 runs with the peer. The peer is authenticated with the credential the configuration names.
4. Ze reads back that the protection is in place, opens the connection inside the namespace, and returns it.
5. Closing the connection sends the peer the IKEv2 delete, and the namespace ends with the process.

### Boundaries Crossed

| Boundary | How |
|----------|-----|
| Computer to peer | IKEv2 and ESP |
| Private to normal namespace | Open question 2 |

### Integration Points
- The registration call of child 1
- The IKEv2 engine, open question 1

## Subsystems changed
- `internal/component/cli/sshclient` - a new package below it for the private namespace and the IPsec technology, behind the present `ze_ike` gate
- `internal/component/ike/engine` - an owner other than the daemon, if C-1 and question 1 allow it

## Implementation Steps
Written with the design, after the open questions are answered.

## Open questions

| # | Question | How to answer it |
|---|----------|------------------|
| 1 | Can the IKEv2 engine run outside the daemon for one peer, without the daemon's registries? The goal is one engine. A second IKE client is not allowed. | Read the engine's use of the event bus, the firewall registry and the active table, and list what a one-peer owner must supply. Outcome (a): the engine takes an owner, the daemon or the command. Outcome (b): it cannot, and the spec says so and waits. |
| 2 | Can IKEv2 use a socket in the normal namespace while the kernel's IPsec state is in the private one, with UDP encapsulation on that same socket? | A test on the Ze runtime kernel in the QEMU lab. Not verified: no source read here states it. |
| 3 | If 2 is no: a pair of linked interfaces between the namespaces would need address translation or forwarding in the normal namespace. That changes the computer's routing and breaks the umbrella's rule 6. | Then IPsec does not qualify by this method, and the spec says so |
| 4 | Is a user namespace enough, so that no administrator right is needed? | The same test, as an ordinary user |
| 5 | How the operator configures the peer | Proposed: the grammar of `vpn ipsec` for one peer, reused through a shared grouping, inside `connect tunnel <name> ipsec` |
| 6 | Which of the other tunnels are wanted inside IPsec | See C-2 |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze cli --remote edge-01 -c "show version"`, target with an `ipsec` tunnel | → | The IPsec technology in a private namespace | `test/ipsec/cli-tunnel-ipsec-command.ci` |

## Acceptance Criteria

Child 1's shared conformance tests and the umbrella's AC-1 to AC-6 apply. These
are added:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | One command on Linux, against a strongSwan peer | Prints the target's answer; a capture on the outer network shows only IKE and ESP packets | None |
| AC-2 | IKEv2 succeeds and the kernel's protection is removed before the first packet, by a test hook | The command prints that the protection is missing and exits with status 1; the capture shows no unprotected packet | None |
| AC-3 | The normal namespace's interfaces, routes, IPsec state and DNS settings read before, during and after | The three readings are equal and the command answers | The outer socket of the ze process |
| AC-4 | The command is killed during IKEv2 and during the answer | Within one second the private namespace and its state are gone | The peer keeps its side until its own dead peer check ends it |
| AC-5 | A computer that is not Linux; an account without the rights | Prints the message shown above and exits with status 1; the target counts zero connections | None |
| AC-6 | A tunnel of kind GRE, L2TP, IPIP or VXLAN alone | The configuration is refused: the tunnel does not encrypt, with the names of those that do | None |

## 🧪 TDD Test Plan

### Unit Tests

The list includes the functional tests.

| Test | Validates |
|------|-----------|
| `TestIPsecUnauthenticatedPeerStopsTheCommand` | Umbrella AC-1 |
| `TestIPsecSecretsStayOutOfOutput` | Umbrella AC-3 |
| `TestNamespaceFailureIsFinal` | Umbrella AC-5, AC-5 |
| `TestUnencryptedTunnelIsRefusedByName` | AC-6 |
| `test/ipsec/cli-tunnel-ipsec-command.ci` | AC-1, AC-2 |
| `test/ipsec/cli-tunnel-ipsec-only-the-command.ci` | AC-3, AC-4, umbrella AC-6 |
| `test/ipsec/cli-tunnel-ipsec-far-side.ci` | Umbrella AC-4: the peer permits the target's SSH port only |

## Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | IPsec for one command would run the IKEv2 engine in the `ze cli` process. The decision of 2026-12-18 keeps the engine in the daemon only, for now. It also needs Linux, and probably administrator rights on the operator's computer | (a) recommended: permit it for a command tunnel alone, and build it after questions 1 and 2 are answered yes; the tunnel lives in a private namespace and ends with the command, so the reason of 2026-12-18 (tunnels that the daemon's commands do not see) does not reach the daemon's own network; (b) keep the decision as it is and leave IPsec out, since SSH and WireGuard need no rights | |
| C-2 | GRE, L2TP and the like inside IPsec | (a) recommended: do not build them; IPsec alone already carries the command, and the second tunnel adds nothing for one connection; (b) build them after IPsec | |

## Before this moves to design

1. Answer questions 1 to 4. Questions 2 and 4 need a run on Linux by the main thread.
2. Thomas decides C-1.
3. The design adds the remaining sections of `plan/templates/TEMPLATE.md`, with work packages of about 60 tool calls each.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] `./le test functional ipsec` for the named files passes in the main checkout, run by the main thread
