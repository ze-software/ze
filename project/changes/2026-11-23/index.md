# 2026-11-23 – 2026-11-30 (8 days)

A lot of configuration changed this week, starting with how plugins are set up, so please read the changes below and run `ze config validate` before upgrading.

There are 199 things left to do before the first release, down from 307 last week. Most of that drop comes from 83 items moved to after the release, since they can wait. 46 others were completed or dropped, and 20 new ones were added. That leaves 484 items planned for after the release. These numbers compare the list at the start and the end of the week, so anything added and finished within the week does not appear. The full list is on the roadmap: https://ze-software.net/project/roadmap/

## ⚠️ Changes to check: configuration

- Plugins are now set up under `bus`, one endpoint each, internal or external. The old `plugin`, `process`, `attach` and `exabgp` blocks are refused, and `ze exabgp migrate` writes the new form. Replace `/usr/local/bin/my-script` with your installed plugin before validation.
```ze-bus-script
bus {
    endpoint rib {
        internal bgp-rib;
    }
    endpoint my-script {
        external {
            run "/usr/local/bin/my-script";
        }
    }
}
```

- A route server now sends routes only to peers with `rs-client true` in their `session`. Clients without it receive nothing.
- The interface, firewall and traffic control backends are now all called `kernel`, which is the default. The old names `netlink`, `nft` and `tc` are refused.
- The looking glass `tls` setting now lives in each `server` entry, so one looking glass can serve HTTP and HTTPS at the same time. The setting for the whole block and the `ze.looking-glass.tls` variable are gone.
- `show reload-status` is now `show system reload status`.
- The old `host-name` and `domain-name` settings under a peer's `session` are refused. Merge this `capability` block into the existing peer session.
```ze-routing-session
session {
    capability {
        hostname {
            host router1;
            domain example.net;
        }
    }
}
```

- When a management service can not start, for example because its certificate is missing or its address is not allowed, Ze still starts. That service stays down, and the log and `ze doctor` explain why. A commit or a reload with the same problem is still refused.

## ⚠️ Changes to check: BGP

- `next-hop` under `session` is refused. The next hop is now set by an export filter, `next-hop:self` or `next-hop:unchanged`, and `next-hop:auto` ends the chain when neither is written. This peer example permits all eligible exports. Keep your own export restrictions in place.
```ze-filter
filter {
    export {
        filters [ next-hop:self ];
        final accept;
    }
}
```

- The 9 November update said that by default Ze sets itself as next hop on routes sent to eBGP peers. Routes it forwarded from other peers still kept their original next hop, which an eBGP peer could reject as unreachable. Those routes now carry Ze's address too.
- An import `as-path-prepend` is now refused on a route server client (RFC 7947 Section 2.2.2.1) and on a peer with `no-prepend` in its `local-options`.
- Ze no longer sends the Origin Validation State community to eBGP peers (RFC 8097 Section 2). To send it to a peer you trust, set `send-origin-validation-state true` in its `session`.
- FlowSpec routes are now sent with an empty next hop, including those that redirect to an IP address (RFC 8955 Section 4). `flowspec-redirect-next-hop true` in the peer's `session` brings back the older behaviour from the draft, and `ze exabgp migrate` sets it when a migrated config needs it.
- A path is no longer selected when its SRv6 Service SID can not be reached (RFC 9252 Section 5). `show rib bgp | match srv6-sid-unresolvable` lists these paths, and `ignore true` under `srv6-sid-resolvability` keeps the old behaviour.
- The prefix-count metrics now carry a `mode` label, `offered` or `installed`, which dashboards that add them up should allow for.

Before moving to the new build, `ze config validate` lists every refused setting with its fix.

## 🔒 Security

- Plugins: any plugin, external ones included, could run any CLI command whatever the authorization profiles said. Each plugin is now checked against its own identity. A config without external plugins was not open to outside code.
- IKEv2 EAP-TLS: any certificate signed by the configured CA could connect as any client, or pretend to be the server. Ze now checks the identity in the certificate. A responder lists the identities it accepts with `authentication allowed-identities`, and an existing responder is refused until it has one. An initiator can name the server with `authentication server-identity`. PSK, x509, EAP-MSCHAPv2 and EAP-MD5 peers were not exposed.
- `show pki certificate bundle pem | limit name <name>` showed the device's private key to read-only users. It now needs `confirm` and a specific permission, and every use goes into the audit log.
- PPPoE ignored a RADIUS request to disconnect a subscriber, and ignored Session-Timeout and Idle-Timeout, so subscribers stayed connected longer than RADIUS allowed. All three now end the session. L2TP was not affected.
- Anomaly shaping in `mode armed` with `action limit`, the default action, counted the excess traffic but never dropped it. It now drops it. `mode shadow` and `action drop` were not affected.
- New: a login service sets which ways in an account may use, and is given to a local user, a TACACS+ profile or RADIUS with `login-service`:
```ze
system {
    authorization {
        login-service operators {
            service [ ssh web ];
        }
    }
}
```

## 🌐 Fleet (experimental)

- New: the hub keeps the last inventory and health report of every device, even while it is offline. `show fleet devices`, `show fleet device inventory`, `show fleet device health` and `show fleet health` show them.
- New: `show fleet sample series` keeps up to seven days of CPU, memory, traffic, BGP and subscriber figures for each device, sized under `history` in the hub's `bus` settings.
- New: `show fleet alarm` lists the alarms and their history, and marks those caused by a device going offline. `show fleet audit` records device connections and configuration pushes.

## 📡 Access and VPN

New:

- PPPoE now sends RADIUS accounting, repeats each Class attribute in every record (RFC 2865 Section 5.25), and applies a CoA change of rate or class of service on the kernel data plane.
- IPsec can limit an SA by volume with `vpn ipsec esp-group <name> life-bytes` and `life-packets`. Ze rekeys a little before the limit and closes the SA when it is reached. This has not yet been tested against another implementation.

Fixed:

- Idle-Timeout could end a session up to twice as late as set, or end an active session when its traffic counter could not be read.
- A firewall set using `flags-interval` matched only the first address of each prefix.

## 🛰️ Routing

New:

- `fib { dummy { } }` is for route reflectors and route servers: routes are selected and kept, but nothing is installed in a forwarding table.

Fixed:

- When the import policy refuses a peer's new route, the route it replaced is now withdrawn (RFC 4271 Section 9). Before, the old route stayed and could still be selected.
- The 9 November update said that after a restart, route selection waits for End-of-RIB from the peers that are restarting. It waits for the peers that are not restarting (RFC 4724 Section 4.1), and only when `bgp update-delay max-delay` is set.

## 📚 Closing the RFC gap

Each MUST in the RFCs Ze implements gets a test. When the test is written, the code behind it is broken on purpose to see the test fail, and that check is repeated only when the test itself changes.

- 57.0% of all the MUSTs have a test checked this way (2,696 of 4,726). This counts every MUST of every RFC Ze implements, including the 1,348 for parts of an RFC Ze does not build today, which need no test until they are built.
- 79.8% of the MUSTs for what Ze builds have a test checked this way. This leaves those 1,348 out, so it shows how well the features Ze ships are tested.

Most of this week's new tests are for EAP-TLS (RFC 5216), followed by IPsec (RFC 4301) and IPv6 over PPP (RFC 5072): https://ze-software.net/release/master/quality/rfc-compliance/
