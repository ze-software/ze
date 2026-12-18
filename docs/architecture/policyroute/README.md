# Policy Routing Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for policy-based routing with nftables marking, `ip rule` tables, and netlink field width limits.

| Document | Summary |
|----------|---------|
| [netlink-int-field-truncation.md](netlink-int-field-truncation.md) | Vendored Linux netlink `int` field truncation of `uint32` config on 32-bit builds |
| [policy-routing.md](policy-routing.md) | Traffic steering with nftables packet marks and `ip rule` table selection |
