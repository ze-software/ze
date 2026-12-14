# Ruling: Ze Never Uses resolv.conf

- **Date:** 2026-12-14
- **Owner:** Thomas Mangin
- **Subject:** DNS server selection, `resolv.conf` reading and writing across Ze, and startup preparation.

## Ruling

> The appliance should operate entirely without resolv.conf.
>
> The appliance should obtain DNS servers exclusively from configured nameservers and dynamically learned sources such as DHCP. Any resolv.conf integration should be confined to platforms that explicitly require it.
>
> The startup fix should be revised accordingly.

Clarified on 2026-12-14 (voice transcription):

> we should NEVER use resolv.conf
>
> make this part of the design
>
> it was part of the design, you can write it for other program to use but ze itself must not use it

## Consequences

1. Ze itself never reads or uses `/etc/resolv.conf` on any platform (neither the appliance nor standard Linux distributions). There is no `"host"` fallback origin in `system.Resolvers`, no `resolv.conf` parser in `dnssource`, and no `/etc/resolv.conf` fallback in offline `ze resolve` commands.
2. Ze obtains DNS servers exclusively from configured `system name-server` entries and dynamically learned sources (DHCPv4, DHCPv6, PPPoE IPCP, RA RDNSS) through the in-memory registry — or an explicit `--server` / `--dns-server` flag for offline `ze resolve`. With none present, Ze fails closed (`no DNS server configured`).
3. `system dns resolv-conf-path` is retained solely as an opt-in output writer for other programs on non-appliance Linux hosts (`!ze_appliance`). Its default is `""` (writing disabled everywhere, removing the `/tmp/resolv.conf` default). Writing is compiled out on the appliance build (`ze_appliance`).
4. Startup preparation (`Resolvers.Prepare`) publishes configured `name-server` entries and dynamically learned leases to in-memory watchers without touching `resolv.conf`, holding any output file write until `Configure` runs after engine startup and PID creation succeed.
5. `ze doctor` (`checkResolvConfPath`) accepts an unset/empty `resolv-conf-path` on `gokrazy` and warns with `doctor-config-platform-mismatch` whenever any non-empty `resolv-conf-path` is configured on `gokrazy`.
