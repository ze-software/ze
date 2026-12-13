# Class of Service (internal/plugins/cos)

Owns Ze's Class of Service (`cos`) plugin: named 802.1p VLAN QoS profile configuration (`ze-cos-conf` in `yang`), static profile installation into `internal/core/cos`, `show class-of-service` and session recovery commands, dynamic per-subscriber RADIUS/CoA VLAN QoS application (`ze_l2tp` builds), and subscriber show enrichers. Does not own low-level netlink VLAN QoS map programming (`internal/component/iface`, `internal/plugins/iface`) or the shared profile registry (`internal/core/cos`).

## Primary design document (read first)

- `docs/architecture/traffic/cos-plugin.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement, config transactions, and verification gates |
| `docs/architecture/traffic/cos-dynamic.md` | Dynamic RADIUS/CoA per-subscriber CoS ownership, leases, and recovery |
| `docs/architecture/iface/vlan-qos-map.md` | Interface-level VLAN ingress/egress QoS map programming mechanism |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | RADIUS `Filter-Id` and VSA attribute extraction feeding dynamic CoS |
| `docs/architecture/show-enricher.md` | Show enricher contract used to annotate subscriber views with CoS state |
| `docs/architecture/api/commands.md` | `show class-of-service` and `request class-of-service session` command shapes |
| `docs/architecture/plugin/feature-gates.md` | Dependent `ze_l2tp` build-tag gating for dynamic CoS (`handler_off.go`) |
| `ai/digests/subscriber.md` | End-to-end BNG subscriber session lifecycle and RADIUS event flow |
| `ai/rules/plugins.md` | Plugin self-containment and feature-gate stub obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | CoS profile config parsing and transactions, `show class-of-service` and session commands, dynamic RADIUS/CoA session CoS handler and recovery, and subscriber enrichers |
| `yang` | Embeds and registers the class-of-service (`ze-cos-conf`) configuration YANG schema module |
