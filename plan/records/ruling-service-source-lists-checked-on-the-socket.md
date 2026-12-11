# Ruling: a service checks its source lists on its own socket, not through a firewall

- **Date:** 2026-12-11
- **Owner:** Thomas Mangin
- **Context:** The design of `plan/post-release/features/spec-service-source-access-lists.md` had to settle where a service's allow and deny source lists are enforced. The research listed two candidates: a check inside the service, on the connection or datagram it receives, or one kernel table installed through the firewall producer registry (an extension of the control-plane-protection plugin).

## Decision

Thomas's request, as voice-transcribed:

> "can you make sure all our services have a allow and deny cidr list (with an option to use defined list like for firewall). please consider the architecture before doing anything to prevent code/feature duplication"

Asked where the lists are enforced, his words, as voice-transcribed and relayed by the main session:

> "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list."

## What the main session read from it

These five points are the main session's reading, not his words.

1. Enforcement is in the service's own socket path: on each accepted TCP connection and each received UDP datagram, the service checks the packet's source IP against the lists. No kernel table, no firewall producer and no extension of the control-plane-protection plugin carries a service's list.
2. WireGuard has no Ze socket, so it is outside the lists: filtering it is a firewall job.
3. The check is one shared mechanism every service calls. The resolver's and AS112's `allow-from`, the DNS harness matcher used as an access list, and the RADIUS dynamic-authorisation source filter become users of it or are replaced by it. It works the same in a forked plugin, from the config the plugin is delivered.
4. "with an option to use defined list like for firewall" stands: an operator defines a named list once and references it from a service's lists, without the enforcement becoming a firewall feature.
5. The kernel-table design is recorded as an alternative set aside, with this ruling as the reason.

## Second ruling, the same day: WireGuard

Told that WireGuard has no Ze socket and so would leave the lists, his words, as voice-transcribed and relayed by the main session:

> "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided. it will be a simpler way to configure the firewall"

What the main session read from it (its reading, not his words). It supersedes point 2 above.

1. WireGuard stays in scope. It offers the same allow and deny lists as every other service: the same shared YANG definition and the same named-list references.
2. Because WireGuard has no Ze socket, its lists are enforced by the firewall: they are lowered into a firewall table through the existing producer and table mechanism, with the firewall's own sets and terms, never through a second packet-filter path. This is a simpler way to configure the firewall for WireGuard. The socket check of the first ruling stays the mechanism for every service whose socket Ze holds.
3. The option exists only where the firewall exists: the WireGuard leaves are provided by the firewall side, so a build without the firewall does not offer them, and the schema never offers an option nothing enforces.

## Where it is recorded

`docs/architecture/config/yang-config-design.md`, `## Design decisions`, the two rows of 2026-12-11. That page documents how a service declares its listener (section 11, "Network Endpoints"), which is where the source lists are declared.
