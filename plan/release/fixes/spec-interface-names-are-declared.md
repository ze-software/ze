# Spec: interface-names-are-declared

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | It changes configuration that people will have written, and until it is done a protocol can run on the wrong port after a restart. Before the first release the old form can go without a migration |
| RFC gaps | - |
| Depends | plan/release/fixes/spec-iface-apply-on-device-appear.md, plan/release/fixes/spec-firewall-follows-the-interface-name.md, plan/release/fixes/spec-iface-resolution-across-the-plugin-boundary.md |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Every setting that names an interface names one that the configuration declares. A name of the operating system is refused.

Thomas ruled it on 2027-01-01: "I do not want the second way, only the first one should be existing", and "I don't want to have to rely on an OS nomenclature" (`plan/records/ruling-missing-network-card.md`). He was shown it for a routing protocol.

What an operator sees, with OSPF as the example. The text of the message is a proposal:

- The one form that stays: `interface { ethernet uplink { mac { match a0:36:9f:12:34:56; } } }` with `ospf { interface uplink { } }`
- The form that goes: `ospf { interface <name that Linux gives the card> { } }` with no such entry. The commit is refused, and the message gives the two commands: `set interface ethernet uplink mac match <address>` and `set ospf interface uplink`

The mechanism exists. The YANG type `zt:configured-interface` refuses a name that no `interface` entry declares, and the settings of tunnels, mirrors, bridges, network instances and PPPoE use it. The settings that do not use it, from a search of the YANG modules on 2027-01-01:

| Owner | Settings |
|-------|----------|
| Routing protocols | `ospf` (two lists), `isis`, `ldp`, `rsvp-te`, `bfd` and its BGP client, `static` |
| Servers | `listen-interface` of the DHCP, TFTP and image servers, and the interface settings in `ze-types.yang` and `ze-system-conf.yang` |
| Packet handling | `firewall`, its IRR plugin, `policy` interface groups, `policy route`, `traffic control`, routing tables |
| Others | `vrrp` track, `vpn ipsec`, flow export, traffic usage, BGP health check |

The design has to settle:

- Each row of the table: whether it takes the type as it is. He was asked about protocols. That the rule reaches the other rows is the main session's reading.
- Interfaces that come and go, and that no entry declares: the sessions of an access concentrator, and wildcards such as `ppp*` in a policy route.
- A server on which Linux manages the network and Ze runs a protocol alone. Its cards need an entry each. An entry with a `mac match` and no unit has to leave the addresses and the routes of the card as they are. The page says so for the addresses, and says that the entry claims the administrative state.
- What a start does with a stored configuration that breaks the rule. Ze always starts (`docs/architecture/core-design.md`), and a later row there makes the routing protocols hold the start, so the two have to be read together.
- `iface.EnsureBackend`, which loads a backend for a configuration with no `interface` block. Part of its callers lose their reason.
- Places that take the configured name and pass it on as it is, so that the name of a card with a `mac match` does not work there. By reading, on 2027-01-01:
  - The firewall, its NAT rules and its IRR plugin: `input-interface uplink` matches no packet. This is the work of `plan/release/fixes/spec-firewall-follows-the-interface-name.md` (its phase 2). It has to land before this spec and before the phase of `spec-iface-apply-on-device-appear.md` that refuses an entry with a name alone. Otherwise no rule can name a real card.
  - A protocol that runs in a process of its own (`bfd`, `ldp`, `isis`, `ospf`, `static`) cannot ask which card `uplink` is, and takes the name as it is. Today an operator can write the name that Linux gives the card there. When this spec refuses that name, nothing is left, so `plan/release/fixes/spec-iface-resolution-across-the-plugin-boundary.md` has to land first too.
  - `show interface` and `show interface rate`, when given a name (`ShowInterfaceQuery.matchedByName`, `rateAnswer`).
  - `show traffic stat` and `monitor interface rate`, by the same reading.
  - RSVP-TE: its package has no call to the resolver.
  - `traffic control` with the VPP backend, which looks the name up in VPP's own list.
  - `irq-affinity` and the `ethtool` settings, whose schema asks for the kernel name.
  - sFlow and BFD output, which shows the name of the device.
  - The zone of a link-local address, such as `fe80::1%uplink`, which the kernel reads as its own name for the card. BGP does so. RPKI and BMP were not traced.
  - The pages that show an operating system name for these reasons change with the fix of each: `docs/guide/` (`firewall`, `configuration`, `production-diagnostics`, `rsvp-te`, `traffic-control`, `bgp-peering`, `rpki`, `bmp`, `cli`, `command-reference`, `flow-export`, `bfd`) and `docs/architecture/` (`api/commands`, `cli/`, `api/birdwatcher-compat`, `diagnostics/active-probes`, `config/yang-config-design`).
  - The help texts of the schema that still show such a name: `container`, `policyroute`, `ospf`, `isis`, `ping`, `sysctl`, `iface`, `firewall` with its IRR plugin, and `pppoe`.
- The message of the existing check. It says `set interface ethernet <name>` with no `mac match`, which `spec-iface-apply-on-device-appear.md` makes a refused entry for a real card.

Every configuration of the repository that uses the old form is converted in the same work: the tests, the interoperability labs, the examples and the documentation.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/iface/logical-name-resolution.md` - "Design decisions", and which settings must name a declared interface
  → Decision: a protocol names an interface that the configuration declares (Thomas, 2027-01-01).
- [ ] `docs/architecture/core-design.md` - "Design decisions"
  → Constraint: Ze always starts, and the essential services hold the start.

## Current Behavior (MANDATORY)

**Source files read:** design has not started. The table in the Task comes from a search of the YANG modules.
- [ ] `internal/component/iface/interface_reference.go` - `configuredInterfaceReference` reads the declared names from the configuration and never from the kernel, so an interface whose card is absent is accepted. `checkConfiguredInterface` writes the refusal

**Behavior to preserve:**
- A declared interface whose card is missing is accepted.
- A VLAN unit is named `<interface>.<vlan-id>`, and the peer end of a `veth` and the ports of a cross-connect count as declared.

**Behavior to change:**
- A setting of the table accepts a name that no `interface` entry declares.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Reference to a declared interface | `internal/component/config/yang/coreyang/ze-types.yang` `configured-interface`, `internal/component/iface/interface_reference.go` `configuredInterfaceReference` | Refuses an undeclared name, and completes the declared ones | Extends: the settings of the table take the type |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A configuration file, or `set` in the editor

### Transformation Path
1. The reference check over the whole configuration, then the owner of the setting, which resolves the name to a card. To be traced in design for each owner

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Configuration ↔ each owner | The name of a declared interface | No |

### Integration Points
- To be named in design

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An entry with a `mac match` and no unit changes no address of the card | `docs/architecture/iface/logical-name-resolution.md`: "With no unit the entry adds no address to" reconcile | A server that Linux set up loses its address when its card is declared | A test on Linux that declares a card with addresses and routes of its own | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A firewall rule that names an undeclared interface is refused, and the operator removes it | The refusal of a rule that protected something | Design settles the interfaces that no entry can declare before it changes the firewall |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A commit with OSPF on an undeclared name | → | the reference check | `test/parse/protocol-interface-undeclared.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit in which a setting of the table names an interface that no entry declares | It is refused, and the message gives the commands that declare the interface | The cases that the design names, each with its reason |
| AC-2 | A card with addresses and routes that Linux gave it, declared with a `mac match` and no unit, and OSPF on it | The addresses and the routes of the card stay, and OSPF runs on it | none |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEveryInterfaceSettingIsAReference` | Over the loaded schema: each setting that names an interface has the type, or a reason not to. And each setting with the type works on a card that Linux names otherwise: a setting with no such case fails the test | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `protocol-interface-undeclared` | `test/parse/protocol-interface-undeclared.ci` | An operator puts OSPF on a name that Linux gave, and is told how to declare the card | |

## Subsystems changed
- `internal/component/config/yang/coreyang` - the shared settings that take an interface name
- `internal/plugins/ospf` - the first owner to change. Design adds every other owner from the Task's table

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | The modules of each owner in the Task's table |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, and the guide of each owner |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the failing refusal test. Design writes the later phases, one for each group of owners

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 and AC-2 demonstrated
- [ ] The targeted tests pass: `./le test functional parse`, `./le test integration iface`, and the unit tests of each owner that changes

### TDD
- [ ] Tests written
- [ ] Tests FAIL (output pasted)
- [ ] Tests PASS (output pasted)
