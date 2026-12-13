# Firewall Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for firewall backends, domain and IRR address groups, health checks, and table ownership.

| Document | Summary |
|----------|---------|
| [backend-command-dispatch.md](backend-command-dispatch.md) | Backend-dispatched firewall and dataplane health checks |
| [firewall-domain-group.md](firewall-domain-group.md) | Populating nftables sets from resolved DNS names |
| [firewall-irr.md](firewall-irr.md) | Matching traffic by ASN or AS-SET with fail-closed IRR prefix lists |
| [fw-6-firewall-vpp.md](fw-6-firewall-vpp.md) | VPP ACL firewall backend registered beside the kernel backend |
| [table-ownership-and-shutdown-flush.md](table-ownership-and-shutdown-flush.md) | Shared registry of firewall table and set ownership and shutdown flush |
