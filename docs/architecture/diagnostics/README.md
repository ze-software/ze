# Diagnostics Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for in-daemon probes, crash capture, granular debug, event rings, packet capture, and `/proc` diagnostics.

| Document | Summary |
|----------|---------|
| [active-probes.md](active-probes.md) | In-daemon ICMP ping, traceroute, and route lookup probes |
| [crash-capture.md](crash-capture.md) | Capturing panic stack traces on appliances without stderr |
| [debug-filtering.md](debug-filtering.md) | Per-subsystem debug flags, direction filters, instance scopes, and profiles |
| [event-history-rings.md](event-history-rings.md) | In-memory event history and FSM transition rings for recent-state queries |
| [packet-capture.md](packet-capture.md) | Decoded control-message capture and live interface frame capture |
| [path-mtu.md](path-mtu.md) | Tunnel path MTU measurement from live dataplane encapsulation state |
| [procfs-diagnostics.md](procfs-diagnostics.md) | Built-in `/proc` readers and show commands for appliance diagnostics |
| [production-diagnostics.md](production-diagnostics.md) | Overview of built-in daemon operational diagnostics and probes |
