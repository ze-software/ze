# 2026-11-30 – 2026-12-07 (8 days)

This week reshaped route policy, CLI filtering, service authentication and signing keys, and added coordinated routing drain on shutdown, so please review the changes below and run `ze config validate` before upgrading.

There are 152 release work items left before the first release, down from 199 last week. 31 items were completed or dropped, 20 moved to after the release, and 4 new ones were added. That leaves 515 items planned for after the release. These numbers compare the list at both ends of the week, so anything added and finished in between does not appear, and they count items rather than release readiness. The full list is on the roadmap: https://ze-software.net/project/roadmap/

## ⚠️ Changes to check: configuration and CLI

- Route policy now uses composable `policy { statement <name> { rule <name> { ... } } }` blocks evaluated in-process, with `action` (`accept`, `deny`, `next`, `continue`), `default` (`continue` by default), and `final` (`accept` or `deny`). The 25 October update introduced `policy { match }`; `policy { match }`, `policy { modify }`, `final reject`, and per-entry actions in `prefix-list` are now retired:
```ze
policy {
    statement customers-in {
        rule allow-customer {
            when {
                prefix 198.51.100.0/24 { le 28; }
            }
            set {
                local-preference 200;
            }
            action accept;
        }
        default deny;
    }
}
```

- CLI selectors moved into pipes across `show` commands, replacing positional selectors and `list` or `detail` subcommands. Narrow with `| limit <key> <value>`, expand nested branches with `| depth <n>` or `| recursive`, and select peer views with `| capabilities` or `| statistics` (for example `show bgp peer | limit name edge1 | capabilities`). `show bgp <afi>` shorthands are also gone in favour of `show bgp peer | limit family <afi/safi>` (and `show rib bgp | limit family <afi/safi>` for routes).
- `environment looking-glass auth-mode` now has no default and must be set (`open`, `secret`, or `user`). `environment gnmi auth-mode` now defaults to `user`. Across gNMI, looking glass and MCP, `token`, `bearer`, and `bearer-list` are renamed to `secret` and `secret-list` (`ze.gnmi.secret`, `ze.looking-glass.secret`, `ze.mcp.secret`), and `show gnmi` now prints `secret-set`.
- Plain `ssh` logins now open in `operational` mode (`ze>`) instead of the configuration editor (`ze#`). Should you want the old default, set `environment ssh login-mode configuration` (or `ze.ssh.login-mode=configuration`). In the interactive CLI, `Ctrl+C` now clears input or stops a monitor without asking to quit, and `Ctrl+D` exits on an empty prompt.
- The SSH server drops legacy SHA-1 key exchange (`diffie-hellman-group14-sha1`) and SHA-1 `ssh-rsa` authentication (`rsa-sha2-256` and `rsa-sha2-512` still work). Fresh installs generate ECDSA P-384 host keys (`ssh_host_ecdsa_key`), while existing `ssh_host_ed25519_key` files keep loading unchanged.
- All five imperative `request interface` commands (`up`, `down`, `mtu`, `mac`, `migrate`) are removed; interface state now changes through configuration and `commit`.
- The Go execution flight recorder is on by default, with a small idle CPU and memory overhead. Set `environment { flight-recorder false; }` (or `ze.flight-recorder=false`) to disable it.

## ⚠️ Changes to check: BGP and networking

- `show bgp peer` now puts the RFC 4271 FSM state in `state` (`idle`, `connect`, `active`, `opensent`, `openconfirm`, `established`) and moves lifecycle state to `peer-state` (`passive` in place of `active`). `fsm-state` is removed (updating the 3 August and 12 October updates), and `state-reason`, `reason-detail`, `next-retry`, and the `ze_peer_fsm_state` Prometheus gauge are new.
- `bgp-epe` and `bgp-ls-export` now live under `bgp { epe { ... } }` and `bgp { ls-export { ... } }`. `ospf max-metric router-lsa on-shutdown` is replaced by `ospf drain-on-shutdown`.
- `rib distance connected` default rose from `0` to `5`, and Linux routes now carry their administrative distance as `RTA_PRIORITY` so Ze routes no longer collide with external defaults.
- The firewall now stops `ze start` on invalid configuration or a data-plane mismatch instead of booting unfiltered (clarifying the 23 November update on services staying down at start).
- The 31 August update said `ze exabgp migrate` skips unsupported capability words and converts the rest of a neighbor; it now refuses configuration nodes it can not translate, and `ze exabgp plugin` requires `--family`.

Before moving to the new build, `ze config validate` lists every refused setting with its fix.

## 🔒 Security

- Signed updates and appliance images: self-update statements and appliance images now require an OpenSSH SSHSIG signature using `ecdsa-sha2-nistp384` or `ssh-mldsa-87` (`ssh-ed25519` is refused), configured with `system update-check trusted-key` (up to 16 keys). Appliances also disable `/divert` and `/uploadtemp/`. Routers using self-update or appliance updates without signed statements were exposed; routers with updates disabled were not.
- Archive credentials: `system archive <name> location` now refuses credentials in URLs and refuses plain `http://` to non-loopback hosts, moving credentials to `username` and `$9$`-encoded `password`. Configs using remote `http://` or URL credentials were exposed; local or HTTPS archives without URL credentials were not.
- Web UI and looking glass open redirect: login `return_to`, `Referer`, and `HX-Current-URL` now reject control bytes, backslashes, and off-origin URLs. Deployments serving the web UI or `auth-mode user` looking glass to browsers were exposed; those without them were not.
- Privilege drop order: `ze start` as root with `ze.user` now drops privileges before opening its store or starting external plugins, keeping `CAP_NET_BIND_SERVICE`, `CAP_NET_ADMIN`, `CAP_NET_RAW`, and `CAP_BPF`. Deployments running external plugins under `ze.user` were exposed to plugins starting as root; deployments without `ze.user` or external plugins were not.

- BGP Role and BLACKHOLE guards: eBGP peers with a BGP Role now reject OPEN with NOTIFICATION 2/11 if `bgp-role` is down or restarting instead of accepting unchecked sessions. Separately, the 12 October `BLACKHOLE` (`65535:666`) egress guard now also catches routes tagged by export policy. Peers without BGP Role or without export-tagged `65535:666` were not exposed.
- Bus peer-inspection scope: restricted external plugin endpoints (`bus { endpoint <name> { send { to [ ... ]; } } }`) could previously inspect all peers via status commands; peer inspection now enforces each endpoint's allowed peers. Configs without restricted external plugins were not exposed.
- New: TLS listeners prefer hybrid post-quantum key exchange (`SecP384r1MLKEM1024`, `X25519MLKEM768`), and newly generated local CA and self-signed HTTPS keys use ECDSA P-384 (existing P-256 keys still load). PKI and SSH user keys (`ssh-mldsa-44`, `ssh-mldsa-65`, `ssh-mldsa-87`) support ML-DSA. Edit-authorised configuration editors now see restorable login password hashes while read-only views stay masked (updating the 10 August update).

## 🛰️ Routing and BGP

New:

- Coordinated routing drain on shutdown: `bgp drain-on-shutdown`, `ospf drain-on-shutdown`, and `isis drain-on-shutdown` (seconds, default `0`, maximum `60`) signal neighbours before Ze stops. BGP sends `GRACEFUL_SHUTDOWN` (`65535:0`, RFC 8326) and `LOCAL_PREF 0` to iBGP peers, OSPF and OSPFv3 advertise max-metric LSAs (RFC 6987) and start planned Graceful Restart on restarts, and IS-IS sets the overload bit (RFC 3787). Tested against FRR; interop reports against other routers are welcome. Receiver-side RFC 8326 handling and RSVP-TE drain are not built yet. Merge each setting into the corresponding configured protocol. OSPF still requires its router ID and area configuration.
```ze-routing-drain
bgp { drain-on-shutdown 15; }
ospf { drain-on-shutdown 15; }
isis { drain-on-shutdown 15; }
```

- Ze can retain routes in the Adj-RIB-In before import policy runs. The `pre-policy-rib` block under `bgp` selects peers and address families. For a configured peer called `transit-a`, `pre-policy-rib { peer transit-a { family [ ipv4/unicast ]; } }` selects its IPv4 unicast routes. You can inspect them with `show rib bgp | pre-policy`.
- `show bgp | summary` gains more counters. `show rib bgp` gains pipe operations (`| candidates`, `| depth <n>`, `| recursive`, `| totals`, `| cidr-only`, `| limit regexp <pattern>`, `| limit community-list <name>`, `| limit as-path-list <name>`), and bulk resets add `request bgp reset all`, `external`, and `peer-group`.
- ExaBGP bridge adds `show neighbor` (API 4) and `peer show` (API 6), plus `rib { to enable|disable; from enable|disable; }` and `external { on-exit withdraw|keep; }` on `bus` endpoints.

Fixed:

- Export policy reload now reconciles already-advertised routes without resetting sessions (using `bgp-adj-rib-in` for received routes), and ROUTE-REFRESH re-applies current export policy instead of replaying cached bytes.
- Kernel FIB recovers routes Linux purges on link flaps and repairs degraded ECMP groups, and MPLS in-labels now track ownership across restarts (`rib { distance { rsvp-te } }`, default `100`).
- The 27 July update said BMP Loc-RIB dumps closed every address family cleanly; a race could still send End-of-RIB before routes, which is now ordered by `bgp-rib/replay-complete` with a 30-second idle timeout.
- IPv6 link-local next-hop changes now trigger bounded re-advertisement (RFC 2545), and `LLGR_STALE` is preserved on stale re-advertisements (RFC 9494 Section 4.3). Relayed UPDATEs naming one prefix in both withdraw and announce no longer reverse their order (correcting the 27 July update).

## 📡 Firewall, access, and platform

New:

- Firewall `source-address` and `destination-address` accept lists of up to 128 prefixes (bare IPs normalise to `/32` or `/128`), and `input-interface` and `output-interface` accept named `@ifname` sets. IPv6 rules gain `hop-limit`, and overlapping `flags interval` sets coalesce with a `ze doctor` warning (`doctor-firewall-set-overlap`). Multi-prefix lists and `hop-limit` are kernel backend only.
- Packaging and vendor-kernel support: `.deb` and `.rpm` packages bootstrap with `ze init --automatic` (SSH on `127.0.0.1:2222`), and versioned installs add `ze show version list`, `ze install release <tarball>`, and `ze uninstall version <release>` with SPDX 2.3 SBOMs. On standard distribution kernels, `ze kernel module load` (`environment { daemon { load-kernel-modules true; } }`) loads required modules. Prebuilt packages are not published yet.
- `pki local-ca` supports `type location` or encrypted `type blob`, and repeated `WARN` and `ERROR` logs back off exponentially (2 seconds to 15 minutes with `suppressed=<N>`). `ze doctor` detects IPv4 VRRPv3 checksum-mode mismatches against keepalived or VyOS and covers live BGP engine and plugin health.

Fixed:

- Large nftables rulesets no longer fail with `ENOBUFS` on apply, and multi-range port lists ending at `65535` no longer wrap to `0`.
- Static IPv6 addresses are restored automatically after a link flap, and `ze doctor` no longer reports false `EADDRINUSE` conflicts against Ze's own listeners.
- The 21 September update described config restore as configuration text only; single-config restore now restores referenced IRR and firewall DNS records atomically and refuses backups missing them.
- PPPoE LCP renegotiation now preserves session identity, uptime, and pool address, `show vpn ipsec` keeps uptime across rekeys, and NetFlow v9 `sysUpTime` and sFlow uptime count from host boot across reloads.
- The L2TP interop tests found a concurrent map write panic in `kl2tpd` v0.1.8; a fix was submitted upstream (`katalix/go-l2tp` PR #11).

## 📚 Closing the RFC gap

Each MUST in the RFCs Ze implements gets a test. When the test is written, the code behind it is broken on purpose to see the test fail, and that check is repeated only when the test itself changes.

- 66.6% of all the MUSTs have a test checked this way (3,079 of 4,623). This counts every MUST of every RFC Ze implements, including the 1,290 for parts of an RFC Ze does not build today, which need no test until they are built.
- 92.4% of the MUSTs for what Ze builds have a test checked this way. This leaves those 1,290 out, so it shows how well the features Ze ships are tested.

On 30 November, seven specifications published outside the RFC series (GRUB, Linux, OpenConfig gNMI authentication, sFlow v5, and ONIE) were moved out of these totals so they count published RFCs alone. On that same basis, the figures rose from 57.8% of all MUSTs and 80.3% of the MUSTs for what Ze builds last week. Most of this week's new tests are for BGP SR Policy (RFC 9830), followed by BFD (RFC 5880) and OSPF Segment Routing (RFC 8665 and RFC 8666): https://ze-software.net/release/master/quality/rfc-compliance/
