# Spec: cli-command-tunnel-2 -- One command through a WireGuard tunnel inside the ze process

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Adds a new way to reach a machine. Every supported release feature works without it. |
| RFC gaps | - |
| Depends | `spec-cli-command-tunnel-1-ssh.md` (the shared part) |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

## Task

Register WireGuard as a tunnel technology with the shared part that child 1
builds. Ze runs WireGuard and a small TCP/IP stack inside its own process. The
command's SSH connection is the only connection opened in that stack. The
computer gets no interface, no route and no DNS change, and needs no
administrator right.

The words of Thomas, their readings and the security rules are in
`spec-cli-command-tunnel-0-umbrella.md`. This spec obeys them. WireGuard was his
example: "for example the local machind could have a wireguard conf with the
fleet and bring it up on demand when in need to run a command". It is not
preferred over another technology: "no order the config decide what should be
used".

This is a skeleton. It holds the facts found and the choices open. The design
starts when Thomas has decided on the module.

### What the operator would type and see

```
$ ze cli --remote hub -c "show version"
password for operator@hub (10.99.0.1:2222, through tunnel fleet):
ze 26.12.27 ...
```

With the recommended form of C-2, the configuration on the computer is:

```
connect {
    tunnel fleet {
        wireguard {
            config-file /home/operator/.config/ze/fleet.conf;
            source-address auto;
        }
    }
    target hub {
        address 10.99.0.1;
        port 2222;
        user operator;
        tunnel fleet;
    }
}
```

## Required Reading

- [ ] `spec-cli-command-tunnel-0-umbrella.md` - security rules and threats
- [ ] `spec-cli-command-tunnel-1-ssh.md` - "What a technology provides to register", errors, configuration
- [ ] `docs/contributing/dependency-approval.md` - a new module is Thomas's decision
- [ ] `docs/architecture/config/yang-config-design.md` - WireGuard source lists are enforced by the firewall

## Current Behavior

**Source files read:**
- [ ] `go.mod` - `golang.zx2c4.com/wireguard` is present as an indirect module; `wgctrl` is direct
- [ ] `vendor/golang.zx2c4.com/wireguard` - only `ipc/namedpipe` and the licence (MIT text) are vendored
- [ ] The module's source in the Go module cache - `tun/netstack` (`CreateNetTUN`, `DialContextTCPAddrPort`), `device/noise-protocol.go` (`ConsumeMessageInitiation`)
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - `list wireguard` on the hub side; `private-key` is stored in the `$9$` form, which the module's own text calls "obfuscation and not encryption"

**Facts found:**

| Fact | Consequence |
|------|-------------|
| `CreateNetTUN` gives a TCP/IP stack in the process and a function that opens a TCP connection in it | No interface, route or administrator right |
| The stack answers local traffic itself and registers ICMP | It may answer a ping from the far end. Nothing reaches the computer. The design closes this or accepts it, with a test. |
| The far end drops a first message silently for a wrong key, an unknown or disabled peer, a wrong preshared key, or a clock set back | The computer sees only silence. One error must list these causes and name the command to run on the hub. |
| The device reports the time of the last handshake | Ze can tell "the tunnel never answered" from "the tunnel is up and the target refused" |
| Closing the device sends nothing | The hub keeps the session until it expires (180 seconds after the last key exchange). Only this outlives the command, and only on the hub. |
| The hub knows a peer by its key and moves it to the address of its last handshake | Two commands at once with one key, on one or two computers, take the session from each other |
| `allowed-ips` on the hub limits the source address of the peer, not what it reaches | "Only the hub's SSH port" needs a firewall rule on the hub |

**Behavior to preserve:** everything child 1 preserves; `interface wireguard` on the hub.

## Data Flow

### Entry Point
- The shared part gives this technology the tunnel's configuration and the target's address and port.

### Transformation Path
1. Ze reads the key, starts WireGuard on one UDP socket with the stated source address, and starts the in-process stack with the tunnel's address.
2. Ze opens one TCP connection to the target in that stack and gives it back.
3. Closing the connection stops the stack, the device and the socket.

The target's address is a literal, so no name is asked anywhere. The hub's end
point may be a name, resolved by Ze's configured servers.

### Boundaries Crossed

| Boundary | How |
|----------|-----|
| Computer to hub | WireGuard over one UDP socket |
| In-process stack to the command | One TCP connection, in memory |

### Integration Points
- The registration call of child 1
- `interface wireguard` on the hub, unchanged

### The hub's side

The hub needs no new code. Its configuration permits the SSH port and nothing
else. The interface part follows `test/parse/vyos-guide-example.ci`:

```
interface {
    wireguard wg0 {
        listen-port 51820;
        private-key "...";
        peer operator-laptop {
            public-key "...";
            allowed-ips [ 10.99.0.2/32 ];
        }
        unit 0 {
            ipv4 {
                address [ 10.99.0.1/24 ];
            }
        }
    }
}
```

A firewall `input` chain accepts TCP port 2222 from `wg0` and drops the rest
from `wg0`, and a `forward` chain drops all traffic from `wg0`. The design
writes and tests the exact text (`docs/guide/firewall.md` has the grammar). A
stolen tunnel key then reaches the hub's SSH port only, and still needs a login
there.

## Open design points, with the proposed answer

| Point | Proposed answer |
|-------|-----------------|
| Two commands at once with one key | A lock that the system releases when the process ends, held for each tunnel key. The second command waits a short time, then fails and names the first. On two computers no lock can help: each computer needs its own peer. |
| An interactive session holds the key | See C-3 |
| Keepalive | Sent only while the tunnel is up, when the configuration states it |
| Clock | WireGuard refuses a first message older than the last it saw from this peer. The error names a clock that was set back as a cause. |
| What is refused in a WireGuard file | `PreUp`, `PostUp`, `PreDown`, `PostDown` (they run programs), `SaveConfig`, `Table`, `DNS`, `FwMark`, more than one peer, and any word Ze does not know. `AllowedIPs` must hold the target; Ze reaches only the target whatever else it holds. Each refusal names the line. |
| Key protection | The file must be readable by its owner only, or Ze refuses it and gives the command to fix it. Ze never prints the key. |
| Errors | "tunnel fleet: no answer from hub.example.net:51820 in 5s", then the causes the computer cannot tell apart (address or port, wrong key on either side, peer disabled, clock set back), then the hub's command that shows the peer's last handshake |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze cli --remote hub -c "show version"`, target with a `wireguard` tunnel | → | The WireGuard technology | `test/plugin/cli-tunnel-wireguard-command.ci` |

## Acceptance Criteria

Child 1's shared conformance tests and the umbrella's AC-1 to AC-6 apply. These
are added:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | One command against a hub that uses the Linux kernel's WireGuard | Prints the target's answer | The hub's own session state, until it expires |
| AC-2 | Interfaces, routes, DNS settings and listening TCP ports read before, during and after, on Linux and macOS, as an ordinary user | The three readings are equal and the command answers | One UDP socket of the ze process, which is the tunnel |
| AC-3 | Wrong key, silent port, and a clock set back, each in turn | Each prints the "no answer" error with its list of causes | The computer cannot tell them apart; the hub can |
| AC-4 | The tunnel is up and the target's port is closed | Prints "is up, and 10.99.0.1:2222 refused the connection" | None |
| AC-5 | A WireGuard file with a `PostUp` line | Prints the line and the reason, exits with status 1, and the named program did not run | None |
| AC-6 | Two commands at once with one key on one computer | Both answer, one after the other | A longer wait for the second |
| AC-7 | A peer that the hub's firewall limits to the SSH port tries another port and another host | Both are dropped, and the SSH port answers | None |

## Subsystems changed
- `internal/component/cli/sshclient` - a new package below it for the WireGuard technology, behind its own gate

A new module also changes `go.mod` and `vendor/`, only after C-1.

## Implementation Steps
Written with the design, after C-1.

## 🧪 TDD Test Plan

### Unit Tests

The list includes the functional tests.

| Test | Validates |
|------|-----------|
| `TestWireGuardWrongPeerKeyStopsTheCommand` | Umbrella AC-1, AC-3 |
| `TestWireGuardKeyFileIsOwnerOnlyAndMasked` | Umbrella AC-3 |
| `TestWireGuardFailureIsFinal` | Umbrella AC-5 |
| `TestWireGuardFileRefusesWhatZeWillNotDo` | AC-5 |
| `TestWireGuardOneKeyOneCommand` | AC-6 |
| `test/plugin/cli-tunnel-wireguard-command.ci` | AC-1, AC-4, against the kernel's WireGuard |
| `test/plugin/cli-tunnel-wireguard-only-the-command.ci` | AC-2, umbrella AC-6 |
| `test/firewall/wireguard-command-peer.ci` | AC-7 |

## Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The in-process network stack | (a) recommended: allow the modules to be fetched for reading, then decide on the facts owed below; (b) no new module: WireGuard only on Linux, by child 3's method; (c) no WireGuard: the SSH tunnel of child 1 | |
| C-2 | How the operator gives the key and the peer | (a) recommended: name a standard WireGuard file, which is what he described ("could have a wireguard conf"); (b) write the peer and key in `ze.conf` with the grammar of `interface wireguard`; the key is then stored in the `$9$` form, which hides it but does not encrypt it | |
| C-3 | An interactive session holds the key of its tunnel | (a) recommended: a second command waits 5 seconds, then fails and names the session; (b) the operator configures one peer for each use | |

### Cost of the module in C-1 (a)

| Item | State |
|------|-------|
| `golang.zx2c4.com/wireguard` | In `go.mod`. Licence read from the vendored file: MIT text. Full source is 728 KB in the module cache. |
| `gvisor.dev/gvisor` | Needed by `tun/netstack` (version in that module's `go.mod`: v0.0.0-20250503011706-39ed1f5ac29c). Not in Ze's `go.mod` and not on this machine. Licence, size and binary cost: **not verified**. |
| `github.com/google/btree` v1.1.2 | Listed in the same `go.mod`. **Not verified**, for the same reason. |
| `golang.zx2c4.com/wintun` | Listed in the same `go.mod`. Not in Ze's `go.mod`. **Not verified**. |
| Binary size with and without | **Not verified**. To measure with two builds, one with the gate off. |

The whole feature is behind its own build gate, on by default, so a build can
leave it and the module out.

## Before this moves to design

1. Thomas allows the modules to be fetched for reading, so that the licences can be read from their files and the sizes measured.
2. Thomas decides C-1.
3. The design adds the remaining sections of `plan/templates/TEMPLATE.md`, with work packages of about 60 tool calls each.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] `./le test functional plugin` and `./le test functional firewall` for the named files pass in the main checkout, run by the main thread
