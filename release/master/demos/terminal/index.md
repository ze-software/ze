# Terminal Demonstrations

These recordings run real Ze commands against isolated local fixtures. Each checked-in tape file defines every keystroke, pause, and terminal size. A release can therefore regenerate the recordings when Ze changes.

Press **Play** to go straight to the first command. To read the introduction
first, select the opening chapter from the contents.
Each chapter explains what we’ll do and what to look for in the output.
Use **Chapters** to revisit a step, **Zoom** to enlarge the terminal or
**Full screen** to use the whole display.
<!-- source: website/assets/js/lab-player.js -- mountLab, layout -->

You can select and copy commands in the terminal. The guided player adds
reading time to the recording and shortens long pauses in some walkthroughs.
The browser lab walks you through one captured screen. All the examples
use local fixtures and the player runs from this site.
<!-- source: internal/le/site/demo.go -- demoKindAssets, renderDemoHTML -->

Each demo also appears beside the documentation for the feature it exercises. The transcript below each player provides the same command sequence without replaying the recording.

## Continuous live configuration showcase

One independently recorded session starts with ExaBGP migration and the live BGP
dashboard. The migration preserves the neighbor's identity, local and remote
AS numbers, and configured hold time. The session then loads, proves, diagnoses
and repairs eight features on the same running Ze daemon. Each topic below uses
the same configuration and demonstration fragments as this continuous recording.
<!-- source: demos/terminal/showcase/demo.tape -- authored chapter order -->
<!-- source: internal/le/site/terminaldemo/validate_showcase_topics.go -- validateShowcase -->

### Demo: One running router, eight live configuration topics

We’ll start with the router’s existing connections. We’ll add features one at a time, introduce faults and use the router’s output to find the cause.

[Download the asciicast recording](../../../../assets/demos/showcase.cast?v=cbaf3d6284) · [Plain-text transcript](../../../../assets/demos/showcase.txt?v=1530d01f1e)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 24 minutes 55 seconds.

```console
One running router, eight live configuration topics

0. Migrate an actual ExaBGP neighbor configuration:
   ze exabgp migrate /src/demos/terminal/showcase/exabgp.conf
   Read the resulting bgp group and peer, remote address and AS numbers.
   This previews migration; it does not replace the lab's active configuration.

1. Connect to the base lab over SSH. Exit configuration mode, open monitor bgp,
   press s to sort by ASN, then q to return to the operational prompt.
   The transit and FRR peers are established before any feature is committed.
   The customer at 127.0.0.4 shows Idle and connect-refused before it starts.

2. RPKI: add cache and validation binding live. Compare Valid, NotFound and
   Invalid routes; explain the ROA, stop the cache, diagnose and restore it.
3. IRR: query a local test server, bind AS-TEST and import filtering live.
   Prove accepted and refused routes; diagnose a wrong AS-SET and restore it.
4. BFD: add a profile and opt-in to the established FRR BGP peer. Cut its link,
   show BFD diagnostics and BGP history, restore the link and the sessions.
5. OSPF: add the area and interface. Follow Full adjacency through the router
   database to the loopback route. Diagnose a Hello mismatch and restore it.
6. IPsec: load IKE, ESP, authenticated peer/selectors and XFRM route in one
   candidate. Prove negotiated and kernel SPIs with protected-host traffic.
   Mismatch ESP alone, diagnose NO_PROPOSAL_CHOSEN without calling IKE down,
   restore the matching ESP group, clear the peer SAs and prove traffic again.
7. VRRP: add the gateway and uplink tracking. Observe master, tracked-link
   demotion and reduced priority; stop the companion master to show failover
   while the shown Ze stays running. Restore the companion and tracked link.
8. Traffic usage: attach accounting live, identify the heavy source and port,
   stop the burst, and observe recovery without changing forwarding.
9. Commit confirmed: leave a risky hostname change unconfirmed, observe its
   automatic rollback, then explicitly accept the next change and prove it stays.
10. Recap: the same daemon received each live commit, diagnostic and recovery.

Every topic uses its standalone recording's configure.tape and show.tape.
The showcase is recorded as one continuous session, not assembled from casts.
See each topic transcript for the commands, topology and vendor references.
BGP vendor mapping: FRR show bgp summary displays session state; Ze's monitor bgp
adds the interactive live view used here.
https://docs.frrouting.org/en/latest/bgp.html#clicmd-show-ip-bgp-all-summary-wide-json

Ordered visible commands from the continuous tape and its shared topic fragments:

$ ze-demo card showcase intro
$ ze exabgp migrate /src/demos/terminal/showcase/exabgp.conf
$ ze-demo card showcase bgp
$ sshpass -e ssh ze-demo
ze> monitor bgp
ze> exit

RPKI live configuration, outage diagnosis and recovery:
$ ze-demo card topic-rpki lab
ze> configure
ze# load file absolute merge topics/rpki/1-cache.conf
ze# show | compare
ze# load file absolute merge topics/rpki/2-policy.conf
ze# show | compare
ze# load file absolute merge topics/rpki/3-attach.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show bgp rpki | status | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | yaml | no-more'
$ ze-demo run showcase-lab control rtr-cache stop
$ ze cli -c 'show log recent | limit component bgp.rpki | limit level warn | first 3 | yaml | no-more'
$ ze-demo run showcase-lab control rtr-cache start
$ ze cli -c 'show bgp rpki | status | yaml | no-more'

IRR live configuration, wrong AS-SET and repaired route decisions:
$ ze-demo card topic-irr lab
ze> configure
ze# load file absolute merge topics/irr/1-server.conf
ze# show | compare
ze# load file absolute merge topics/irr/2-as-set.conf
ze# show | compare
ze# load file absolute merge topics/irr/3-import.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'
ze> configure
ze# load file absolute merge topics/irr/4-wrong-as-set.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'
ze> configure
ze# load file absolute merge topics/irr/2-as-set.conf
ze# show | compare
ze# commit now
$ ze cli -c 'update irr as-set AS-TEST | yaml | no-more'
$ ze-demo run showcase-lab control customer reannounce
$ ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'

BFD opt-in, link failure and session recovery:
$ ze-demo card topic-bfd overview
ze> configure
ze# load file absolute merge topics/bfd/1-profile.conf
ze# show | compare
ze# load file absolute merge topics/bfd/2-peer.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze-demo run showcase-lab control frr down
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | history | no-more'
$ ze-demo run showcase-lab control frr up
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'

OSPF adjacency, Hello mismatch diagnosis and recovery:
$ ze-demo card topic-ospf overview
ze> configure
ze# load file absolute merge topics/ospf/1-area.conf
ze# show | compare
ze# load file absolute merge topics/ospf/2-interface.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show rib ospf | no-more'
ze> configure
ze# load file absolute merge topics/ospf/3-mismatch.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show metrics label interface frr0 label reason hello-interval | limit name ze_ospf_packets_dropped_total | no-more'
ze> configure
ze# load file absolute merge topics/ospf/4-recovery.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show rib ospf | no-more'

IPsec live tunnel, proposal mismatch and protected traffic recovery:
$ ze-demo card topic-ipsec lab
ze> configure
ze# load file absolute merge topics/ipsec/1-ike.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/2-esp.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/3-peer.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/4-xfrm.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show vpn ipsec dataplane sa | no-more'
$ ze-demo run showcase-lab control vpn ping
ze> configure
ze# load file absolute merge topics/ipsec/5-mismatch.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show vpn ipsec | limit peer responder | no-more'
$ ze cli -c 'show log recent | limit level warn | match NO_PROPOSAL_CHOSEN | last 1 | yaml | no-more'
$ ze cli -c 'show vpn ipsec dataplane sa | yaml | no-more'
$ ze cli -c 'show vpn ipsec dataplane drift | yaml | no-more'
ze> configure
ze# load file absolute merge topics/ipsec/2-esp.conf
ze# show | compare
ze# commit now
$ ze cli -c 'clear vpn ipsec sa peer responder | no-more'
$ ze-demo run showcase-lab control vpn ping
$ ze cli -c 'show vpn ipsec dataplane sa | no-more'

VRRP tracked preference, reduced-priority takeover and recovery:
$ ze-demo card topic-vrrp overview
ze> configure
ze# load file absolute merge topics/vrrp/1-group.conf
ze# show | compare
ze# load file absolute merge topics/vrrp/2-tracking.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ze-demo run showcase-lab control tracked-uplink down
$ ip link show zetrk1
$ ze-demo run showcase-lab control keepalived stop
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ze-demo run showcase-lab control keepalived start
$ ze-demo run showcase-lab control tracked-uplink up
$ ze cli -c 'show vrrp | statistics | no-more'

Traffic accounting, heavier senders and settled counters:
$ ze-demo card topic-traffic overview
ze> configure
ze# load file absolute merge topics/traffic/1-accounting.conf
ze# show | compare
ze# load file absolute merge topics/traffic/2-interface.conf
ze# show | compare
ze# commit now
$ ip netns exec traffic-peer ping -c 3 -W 2 10.77.0.1
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ ze-demo run showcase-lab control traffic burst
$ ze cli -c 'show metrics label interface traffic0 label src_ip 10.77.0.2 | limit name ze_traffic_usage_ingress_bytes_total | no-more'
$ ze-demo run showcase-lab control traffic stop
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'

Confirmed commit rollback and explicit acceptance:
$ ze-demo card topic-commit-confirmed lab
ze> configure
ze# show system
ze# load file absolute merge topics/commit-confirmed/1-trial-host.conf
ze# show | compare
ze# commit confirmed 15
ze# show system
ze# show system
ze# show | compare
ze# show | changes
ze# load file absolute merge topics/commit-confirmed/2-confirmed-host.conf
ze# show | compare
ze# commit confirmed 15
ze# commit accept
ze# show system
ze# exit
ze> exit
$ ze cli -c "show config history $ZE_CONFIG_DIR/ze.conf | yaml | no-more"
$ ze-demo card topic-commit-confirmed recap
$ ze-demo card showcase recap
```


## Interactive command launcher

### Demo: Find a command from a few letters

Type part of a command to narrow the menu. We’ll find traceroute, go back and look for the command that checks whether Ze is ready to run.

[Download the asciicast recording](../../../../assets/demos/launcher.cast?v=ce8175dd5b) · [Plain-text transcript](../../../../assets/demos/launcher.txt?v=0399dbc59f)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 1 minute 52 seconds.

```console
$ ze

Type "show" to filter the command launcher, then press Enter to open the show command tree.
Type "traceroute" to find the path diagnostic command.
Press Escape and Left to return, then type "doctor" to find the readiness checker.
Press Escape to move back through the menu and return to the shell.
```


## Live BGP dashboard

### Demo: Check a connection to another router

Routers use the Border Gateway Protocol (BGP) to exchange routes. We’ll find one neighbour on the dashboard and check whether its connection is up.

[Download the asciicast recording](../../../../assets/demos/cli-dashboard.cast?v=699b284491) · [Plain-text transcript](../../../../assets/demos/cli-dashboard.txt?v=4f47cea2bb)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 33 seconds.

```console
$ ssh ze-demo
ze> monitor bgp

The dashboard polls three local BGP sessions. Press "s" to sort by the next column, use the arrow keys to select a peer, and press Enter for live session details. Press Escape to return and "q" to leave the dashboard.
```


## ZeFS and SSH configuration

### Demo: Save your first router setting

We’ll set up ZeFS, where Ze stores its configuration. Then we’ll connect over Secure Shell (SSH), change how Ze displays a report and run it again to check the result.

[Download the asciicast recording](../../../../assets/demos/zefs-config.cast?v=efff51174e) · [Plain-text transcript](../../../../assets/demos/zefs-config.txt?v=f3fd9f09d3)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 2 minutes 24 seconds.

```console
$ ze init
username: admin
password: ***
host [127.0.0.1]: 
port [2222]: 
name [ze]: 
discovered 1 interface(s), wrote initial config
initialized /src/tmp/terminal-demos/state/zefs-config/config/database
$ ze config list
ze.conf
$ ze data check

$ ssh ze-demo 'show bgp | summary'

$ ssh ze-demo
ze> configure
ze# set environment cli format default table
ze# show | compare
ze# commit now
Session committed
ze# exit
ze> exit
$ ze cli -c 'show bgp | summary'
$ ze cli -c 'show bgp | summary | text'
$ ze cli -c 'show bgp | select router-id local-as peers-established'
$ ze cli -c 'show bgp | select router-id | fill alpha'
$ ze cli -c 'show bgp peer'
$ ze cli -c 'show bgp | raw' | head -14
$ ze cli -c 'show bgp | summary | raw' | ze pipe text

`ze init` asks for the operator account, the SSH address and port, and the instance name. The password is not echoed, and Enter accepts the default shown in brackets. The instance name defaults to the hostname, here `ze`, so Ze reads `ze.conf`, the configuration `ze init` writes. `ze init` creates `database.zefs`. The first BGP summary, `show bgp | summary`, uses the default text format. The SSH editor commits the format setting back to ZeFS, not to a second flat file, and the same operational command immediately uses the committed default. The last commands show the two ways to override that default, and they are different pipes. `| text` is Ze's own operator, inside the quoted command, and it wins over the committed setting. Then `| raw` on its own shows what every one of these renderings is made from: the payload as the daemon holds it, unrendered. The last command sends that same payload across a real shell pipe, and `ze pipe text` formats it on this side, which is how output captured earlier is formatted later. The command is `ze pipe` rather than `ze format` because the operator language also carries `match`, `count`, `first`, `last` and `resolve`, so `format` would name one clause of it. Every command answers with structured data, so `text`, `table`, `json`, `yaml` and `ndjson` all render the same payload. Two commands in the middle choose WHICH of that payload to read. `select` names the fields wanted, in the order wanted, and shows those alone. `fill` brings back the fields it did not name, and `alpha` orders them by field name. The peers are their own subject, so `show bgp peer` answers the per-peer rows without the totals beside them. Each command declares its own column order, so a table leads with the fields an operator reads first rather than with the alphabet.
```


## Read-only operator access

### Demo: Test a read-only account

We’ll use role-based access control (RBAC) to allow only show version. Watch what happens when noc types configure. If you see ze#, the recording predates the editor entry check. That build lets noc read settings.

[Download the asciicast recording](../../../../assets/demos/rbac.cast?v=97e73b65da) · [Plain-text transcript](../../../../assets/demos/rbac.txt?v=abd08aaeb3)

Recorded with Ze a16790b4c3 on macOS and Linux using Ze recorder. Duration: 3 minutes 2 seconds.

```console
$ ze config show rbac.conf system authorization profile version-check
run {
    default-action deny
    entry 10 {
        action allow
        match "^show version$"
        regex enable
    }
}
edit default-action deny

$ ze config show rbac.conf system authentication user noc | grep '^profile '
profile version-check

$ ze cli --user noc -c 'show version'
The response shows the running Ze version.

$ ze cli --user noc -c 'show health'
error: command restricted by access control

$ ze cli --user noc -c 'clear interface counters all'
error: command restricted by access control

$ ze cli --user noc
ze> configure
ze# set system host check-only
command restricted by access control: config set

The account can enter the editor and browse the configuration. It cannot change the hostname. Use this profile only for someone who may read the configuration.
```


## Traceroute in an isolated Linux lab

### Demo: See where packets go

We’ll trace the path to a host through a lab router, then monitor the same path to see how the response times change.

[Download the asciicast recording](../../../../assets/demos/traceroute.cast?v=514b0e2748) · [Plain-text transcript](../../../../assets/demos/traceroute.txt?v=218424e1bb)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 32 seconds.

```console
$ ssh ze-demo
ze> show traceroute 192.0.2.53
ze> monitor traceroute 192.0.2.53

The destination and router live in an isolated Linux network-namespace lab. Ze sends real ICMP probes, then shows the same path as a one-shot trace and as a continuously refreshed loss and latency table. No public DNS or Internet route is used.
```


## Web configuration commit

### Demo: Rename a router in the browser

Saving a draft leaves the router’s name unchanged. Follow the steps to review the new name, apply it and check what the router kept.

[View the WebP screenshot](../../../../assets/demos/web-config.webp?v=cc1c81754e) · [Plain-text transcript](../../../../assets/demos/web-config.txt?v=a614767cf2)

Recorded with Ze dev-26.51.50 on macOS and Linux using agent-browser 0.26.0 / Playwright 1.55.0 CDP. Duration: 58 seconds.

```console
Ze web configuration demo

1. Open the local Ze HTTPS interface.
2. Sign in as the local administrator.
3. Open System / Identity in configuration mode.
4. Change the hostname from ze-demo to edge-demo.
5. Save the draft and open Review & Commit.
6. Verify the diff contains `host edge-demo`.
7. Confirm the commit.
8. Reload the setting and verify the active hostname is edge-demo.

Expected result: Ze commits the browser user's isolated draft and the active YANG-backed hostname reads `edge-demo`.
```


## Confirmed commit rollback

### Demo: Make a remote change you can undo

What if a change cuts off your connection? We’ll use a harmless hostname change to see how Ze restores the previous settings unless you confirm in time.

[Download the asciicast recording](../../../../assets/demos/commit-confirmed.cast?v=2f457c6d9f) · [Plain-text transcript](../../../../assets/demos/commit-confirmed.txt?v=abc89d4000)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 1 minute 54 seconds.

```console
Commit confirmed: rollback and acceptance on the running router

Connect with sshpass -e ssh ze-demo and type configure. The editor starts from edge-original.
Load topics/commit-confirmed/1-trial-host.conf, review
show | compare, then run commit confirmed 15. Ze's timeout is in seconds,
unlike Junos commit confirmed, whose timeout is in minutes.

$ ze-demo card topic-commit-confirmed lab
$ ze-demo card topic-commit-confirmed overview
$ sshpass -e ssh ze-demo
ze> configure
ze# show system
ze# load file absolute merge topics/commit-confirmed/1-trial-host.conf
ze# show | compare
ze# commit confirmed 15

Show the active edge-trial value, then deliberately leave the change
unaccepted. Wait for the actual automatic rollback notice. Use show system
to check that host is edge-original, then check the empty show | compare view and
show | changes for the explicit No pending changes response.

ze# show system

After the automatic rollback:
ze# show system
ze# show | compare
ze# show | changes

Load topics/commit-confirmed/2-confirmed-host.conf,
compare, commit confirmed 15, then commit accept. Wait beyond the fifteen-second
deadline and inspect edge-confirmed again. The accepted value must remain.

ze# load file absolute merge topics/commit-confirmed/2-confirmed-host.conf
ze# show | compare
ze# commit confirmed 15
ze# commit accept

After waiting beyond the deadline:
ze# show system

Leave the editor and run:
ze# exit
ze> exit
$ ze cli -c "show config history $ZE_CONFIG_DIR/ze.conf | yaml | no-more"
The explicit config folder selects the running lab's stored revisions.
History is a local read: a bare ze.conf selects the shell's current folder,
not ZE_CONFIG_DIR. Both outcomes use the running daemon's session editor,
never an offline file editor or a router restart.

$ ze-demo card topic-commit-confirmed recap

These are the authored walkthrough steps. Runtime validation and recording
must succeed before this source is published as a recording.
```


## RPKI validation enforcement

### Demo: Check who can announce a route

Resource Public Key Infrastructure (RPKI) lets the holder of an address block say which network may announce it. We’ll check three routes, then see what happens when Ze loses access to those records.

[Download the asciicast recording](../../../../assets/demos/rpki.cast?v=79b57e0263) · [Plain-text transcript](../../../../assets/demos/rpki.txt?v=f9c04f0001)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 59 seconds.

```console
RPKI: live policy, failure diagnosis and recovery

The lab has one running Ze, transit AS 65001 and a local test RTR cache.
Before the change, inspect show bgp rpki | status and the retained transit routes.
Transit negotiated Route Refresh at boot; no RPKI topic binding was preloaded.

$ ze-demo card topic-rpki lab
$ ze cli -c 'show bgp rpki | status | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | no-more'

In the SSH editor, load the cache, validation policy and transit binding sections:
$ ze-demo card topic-rpki overview
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/rpki/1-cache.conf
ze# show | compare
ze# load file absolute merge topics/rpki/2-policy.conf
ze# show | compare
ze# load file absolute merge topics/rpki/3-attach.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

Inspect show bgp rpki | status, show bgp rpki | summary and show rib bgp | adj-rib-in.
The expected states are Valid for 9.43.0.0/24, NotFound for 11.43.0.0/24,
and Invalid for 10.43.0.0/24. Invalid remains visible but ineligible.
show bgp rpki | roas | limit prefix 10.43.0.0/24 explains the origin mismatch: the VRP names
AS 65099 while transit announces AS 65001.

$ ze-demo card topic-rpki proof
$ ze cli -c 'show bgp rpki | status | yaml | no-more'
$ ze cli -c 'show bgp rpki | summary | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | yaml | no-more'
$ ze-demo card topic-rpki origin
$ ze cli -c 'show bgp rpki | roas | limit prefix 10.43.0.0/24 | yaml | no-more'

Capture this outage's log boundary, then stop only the RTR service with
ze-demo run showcase-lab control rtr-cache stop.
Use show log recent | limit component bgp.rpki, show bgp rpki | cache and show bgp rpki | status to
diagnose a failed poll newer than that boundary. Idle is the state between polls, not
proof of an outage. The last complete VRP set remains valid until expiry.

$ ze-demo card topic-rpki failure
$ ze-demo run showcase-lab control rtr-cache stop
$ ze cli -c 'show log recent | limit component bgp.rpki | limit level warn | first 3 | yaml | no-more'
$ ze cli -c 'show bgp rpki | cache | yaml | no-more'
$ ze cli -c 'show bgp rpki | status | yaml | no-more'

Restart the cache with ze-demo run showcase-lab control rtr-cache start.
Require a sync-complete log strictly newer than this outage's failed poll and
recheck the route states. show bgp peer | limit peer transit exposes its counter;
the external fixture must also have accepted exactly one connection over the
whole chapter, so replacing a Ze Peer cannot hide a reconnect.

$ ze-demo card topic-rpki recovery
$ ze-demo run showcase-lab control rtr-cache start
$ ze cli -c 'show log recent | limit component bgp.rpki | first 4 | yaml | no-more'
$ ze cli -c 'show bgp rpki | status | yaml | no-more'
$ ze cli -c 'show bgp peer | limit peer transit | yaml | match connections-established | no-more'

These are the authored walkthrough steps. Runtime validation and recording
must succeed before this source is published as a recording.
```


## Live IRR filtering and AS-SET diagnosis

### Demo: Choose which customer routes to accept

An Internet Routing Registry (IRR) lists the address blocks a network announces. We’ll use those records to build a filter, then find out why a customer route disappears when we choose the wrong group.

[Download the asciicast recording](../../../../assets/demos/irr-filter.cast?v=529ebfec6b) · [Plain-text transcript](../../../../assets/demos/irr-filter.txt?v=c619ce642f)

Recorded with Ze dev-26.51.60 in a Linux namespace lab using Ze recorder. Duration: 6 minutes 55 seconds.

```console
Live IRR filtering

01  The network topology
Ze (AS 65000) receives routes from the customer (AS 65001).
Its Internet Routing Registry (IRR) server is a local test fixture.

02  The starting configuration
Lab setup imports demos/terminal/showcase-lab/ze.conf before Ze starts.
The customer is configured and will announce routes after the commit.
$ grep -A 15 'peer customer' demos/terminal/showcase-lab/ze.conf
$ ze cli -c 'show bgp irr | yaml | no-more'

03  Connect to the registry
Review each pending change in the same SSH session.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/1-server.conf
ze# show | compare

04  Choose the customer’s AS-SET
This session names AS-TEST. Without a name, Ze takes the AS-SET of the peer's
group, else the one PeeringDB registers for the customer's AS number.
ze# load file absolute merge topics/irr/2-as-set.conf
ze# show | compare

05  Apply the import filter
bgp-filter-irr gives each session the prefix list of its own AS-SET.
ze# load file absolute merge topics/irr/3-import.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

06  Check which routes passed
The customer announces both disputed routes and two controls. Inspect show bgp
irr, show bgp irr | prefixes | limit peer customer and show bgp irr check customer for each prefix.
Adj-RIB-In must contain 10.0.0.0/24 and the final accepted 10.0.1.0/24 control,
but omit both 192.168.0.0/24 and the wrong-set 192.0.2.0/24 control.

$ ze cli -c 'show bgp irr | yaml | no-more'
$ ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'
$ ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'
$ ze cli -c 'show bgp irr check customer 192.168.0.0/24 | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'

07  Introduce a mistake
Load 4-wrong-as-set.conf in the SSH editor and commit. The local AS-V4ONLY
object is valid, but its 192.0.2.0/24 prefix does not authorize this customer.
Before reannouncing, wait for the old session and its routes to clear. The new
fixture sends AS-V4ONLY's accepted 192.0.2.0/24 control last. Only after that
control arrives can the absence of both 10.0 routes prove refusal, not delay.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/4-wrong-as-set.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

08  Trace the missing route
$ ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'
$ ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'

09  Restore service
Load 2-as-set.conf again and commit the repair. Run update irr as-set
AS-TEST, then ze-demo run showcase-lab control customer reannounce. Inspect
the accepted decision, 10.0.0.0/24 and its final 10.0.1.0/24 control again.
The wrong-set control and outside route must be absent. Ze stays running.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/2-as-set.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit
$ ze cli -c 'update irr as-set AS-TEST | yaml | no-more'
$ ze-demo run showcase-lab control customer reannounce
$ ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'

10  Name an AS-SET in the filter
The transit peer, also in AS 65001, sets no session AS-SET. Attach
bgp-filter-irr:AS-TEST directly to its import filters, compare and commit,
then confirm selected-by: filter on transit while the customer stays untouched.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/5-named-set.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit
$ ze cli -c 'show bgp irr | limit peer transit | yaml | no-more'

Review
Ze accepted 10.0.0.0/24 and kept 192.168.0.0/24 out after repairing the
customer's session AS-SET without restarting Ze, and transit enforced
bgp-filter-irr:AS-TEST directly from its import filter.
```


## Route installation from BGP RIB to Linux FIB

### Demo: Check that a route reached Linux

Ze chooses a route from its routing information base (RIB). Linux uses its forwarding information base (FIB) to send packets. We’ll look for the same destination and next hop in both places.

[Download the asciicast recording](../../../../assets/demos/rib-fib.cast?v=cfb3ee3b46) · [Plain-text transcript](../../../../assets/demos/rib-fib.txt?v=429d8c44e7)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 1 minute 16 seconds.

```console
$ ze cli -c 'request bgp rib inject 192.0.2.10 ipv4/unicast 198.51.100.0/24 origin igp nexthop 127.0.0.1 med 42'
$ ze cli -c 'show rib bgp | best | limit prefix 198.51.100.0/24 | no-more'
198.51.100.0/24
$ ip -details route show exact 198.51.100.0/24
198.51.100.0/24 ... proto 250

The route enters Ze's BGP RIB, wins best-path selection, reaches the protocol-independent system RIB, and is programmed into Linux with Ze's route protocol ID. The validator withdraws it and confirms kernel removal.
```


## Live warnings and retained errors

### Demo: Tell an active warning from a past event

We’ll follow a warning from login to the affected neighbour. Then we’ll close a test connection and find the event in the router’s history.

[Download the asciicast recording](../../../../assets/demos/health-reports.cast?v=dd41be1b11) · [Plain-text transcript](../../../../assets/demos/health-reports.txt?v=0c1665e75e)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 2 minutes 13 seconds.

```console
$ sshpass -e ssh ze-demo
Warning: stale-prefix-data has stale prefix data (updated 2024-01-01)
$ sshpass -e ssh ze-demo 'show health'
ipsec  down  ike engine not running
$ sshpass -e ssh ze-demo 'show warnings | limit source bgp'
bgp  prefix-stale  warning  127.0.0.2  ... 2024-01-01
$ sshpass -e ssh ze-demo 'request peer 127.0.0.2 teardown 4'
$ sshpass -e ssh ze-demo 'show errors | limit source bgp'
bgp  notification-sent  error  127.0.0.2  direction sent  code 6  subcode 4

Health reports aggregate component state. Warnings describe conditions that remain active and disappear when resolved. Errors retain discrete events. The login banner and filtered commands use the same report bus.
```


## Configuration views and formatter pipes

### Demo: Read the same settings two ways

We’ll find a neighbour’s address in a configuration file and again in a list of commands. Then we’ll check that converting between the two formats preserves every setting.

[Download the asciicast recording](../../../../assets/demos/config-views.cast?v=1bf7ab4c04) · [Plain-text transcript](../../../../assets/demos/config-views.txt?v=50dfd3fb49)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 1 minute 53 seconds.

```console
$ ze config show router.conf bgp peer transit-a
connection {
    local ip 192.0.2.1
    remote ip 192.0.2.2
}
session {
    asn {
        local 65000
        remote 65001
    }
    family ipv4/unicast {
        prefix maximum 1000000
    }
}
$ ze config migrate format set router.conf 2>/dev/null | ze pipe match 'bgp peer transit-a'
set bgp peer transit-a connection local ip 192.0.2.1
set bgp peer transit-a connection remote ip 192.0.2.2
set bgp peer transit-a session asn local 65000
set bgp peer transit-a session asn remote 65001
set bgp peer transit-a session family ipv4/unicast prefix maximum 1000000
$ cmp -s $STATE/router.set $STATE/roundtrip.set && echo 'canonical output: identical'
canonical output: identical
$ ze show plugin list | ze pipe match flowspec
bgp-nlri-flowspec             FlowSpec NLRI encoding/decoding ...
ddos-flowspec                 DDoS FlowSpec/RTBH responder: upstream mitigation with leak-probe clear ...
flowspec-firewall             Translates BGP FlowSpec routes into nftables firewall rules ...
$ ze show plugin list | ze pipe match flowspec | ze pipe count
{"count":3,"pipe":[{"op":"count"}]}

Hierarchical and set syntax are alternate presentations of the same parsed configuration. Converting to set syntax and back produces identical canonical set commands. The standalone formatter composes the same match and count operators for shell pipelines.
```


## BFD-triggered BGP failover

### Demo: Spot a failed link quickly

Two routers exchange routes using the Border Gateway Protocol (BGP). We’ll add Bidirectional Forwarding Detection (BFD) to check the path, then cut the link and see how quickly the routers notice.

[Download the asciicast recording](../../../../assets/demos/bfd-failover.cast?v=7c1912d8d3) · [Plain-text transcript](../../../../assets/demos/bfd-failover.txt?v=eb3e2aca46)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 15 seconds.

```console
BFD live opt-in and link-failure walkthrough

Lab: one running Ze router and its established FRR BGP peer at 172.29.0.2.
$ ze-demo card topic-bfd overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show bfd | no-more'
$ ip netns exec showcase-frr vtysh -c 'show bgp neighbor 172.29.0.1 json'

Load: profile fast and peer frr BFD binding, section by section in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/bfd/1-profile.conf
ze# show | compare
ze# load file absolute merge topics/bfd/2-peer.conf
ze# show | compare
ze# commit now

Proof: show bfd/profile/session and BGP detail expose Up, real packet counts and the negotiated hold timer.
$ ze-demo card topic-bfd proof
$ ze cli -c 'show bfd profile | limit name fast | no-more'
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | no-more'
$ ip netns exec showcase-frr vtysh -c 'show bgp neighbor 172.29.0.1 json'

Failure: bring frr0 down; inspect detection-expired transition, BFD Down notification and BGP history before hold expiry.
$ ze-demo card topic-bfd failure
$ ze-demo run showcase-lab control frr down
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | history | no-more'

Fix: observe released-session retirement, restore frr0, require BFD Up and BGP Established, and print the same shown PID.
$ ze-demo card topic-bfd fix
$ ze cli -c 'show bfd | no-more'
$ ze-demo run showcase-lab control frr up
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | no-more'
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-bfd recap
```


## OSPF adjacency and learned route

### Demo: Track down a missing route

Open Shortest Path First (OSPF) lets routers share information about their links. We’ll change how often one router sends a Hello message and follow the missing route back to that change.

[Download the asciicast recording](../../../../assets/demos/ospf-adjacency.cast?v=08fc0bb1d3) · [Plain-text transcript](../../../../assets/demos/ospf-adjacency.txt?v=6a8d2f466f)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 3 minutes 18 seconds.

```console
OSPF live adjacency and Hello-mismatch walkthrough

Lab: Ze on frr0, FRR neighbor 172.29.0.2 and loopback 10.255.1.2/32.
$ ze-demo card topic-ospf overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show ospf neighbor | no-more'

Load: area 0 and broadcast interface timers 10/40 in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ospf/1-area.conf
ze# show | compare
ze# load file absolute merge topics/ospf/2-interface.conf
ze# show | compare
ze# commit now

Proof: show ospf neighbor | recursive, database router and route connect Full to the Router-LSA and loopback next hop.
$ ze-demo card topic-ospf proof
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show ospf interface | recursive | no-more'
$ ze cli -c 'show ospf database | limit type router | no-more'
$ ze cli -c 'show rib ospf | no-more'

Failure: commit Hello interval 20; inspect current interface timers, lost adjacency/route and the hello-interval packet-drop metric.
$ ze-demo card topic-ospf failure
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ospf/3-mismatch.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show ospf interface | recursive | no-more'
$ ze cli -c 'show metrics label interface frr0 label reason hello-interval | limit name ze_ospf_packets_dropped_total | no-more'
$ ze cli -c 'show rib ospf | no-more'

Fix: commit interval 10, require all three protocol observations again, and print the unchanged shown PID.
$ ze-demo card topic-ospf fix
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ospf/4-recovery.conf
ze# show | compare
ze# commit now
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show ospf database | limit type router | no-more'
$ ze cli -c 'show rib ospf | no-more'
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-ospf recap
```


## Native IPsec configuration and proposal diagnosis

### Demo: Find out why an encrypted tunnel stopped working

Internet Protocol Security (IPsec) protects packets between two networks. We’ll send a ping through an encrypted tunnel, change one encryption setting and use the logs to find the disagreement.

[Download the asciicast recording](../../../../assets/demos/ipsec.cast?v=6d6d00ce5a) · [Plain-text transcript](../../../../assets/demos/ipsec.txt?v=897917dc71)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 4 minutes 16 seconds.

```console
Native IKEv2 and Linux IPsec, configured live

Lab: shown Ze 172.30.0.1 initiates to a hidden Ze responder at 172.30.0.2.
Protected hosts 10.78.1.2 and 10.78.2.2 live behind different routers.
The shown daemon starts with no VPN configuration or XFRM interface.

$ ze-demo card topic-ipsec lab
$ ze-demo card topic-ipsec overview

In one SSH candidate, load topics/ipsec/1-ike.conf, 2-esp.conf, 3-peer.conf,
and 4-xfrm.conf with load file absolute merge. Review show | compare and
commit now. The sections define IKE, ESP, authenticated peer and selectors,
and the route through vpn-xfrm (if-id 42).

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ipsec/1-ike.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/2-esp.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/3-peer.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/4-xfrm.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

$ ze-demo card topic-ipsec proof
$ ze cli -c 'show vpn ipsec | status | no-more'
$ ze cli -c 'show vpn ipsec | no-more'
$ ze cli -c 'show vpn ipsec dataplane sa | no-more'
$ ze-demo run showcase-lab control vpn ping
$ ze cli -c 'show vpn ipsec | no-more'

The kernel SPIs must match the negotiated Child SA. The protected ping
must succeed and the same inbound SA's packets-in must increase.

Failure: load 5-mismatch.conf and commit. It changes only ESP to AES-128;
the far end offers AES-256. IKE can stay established while no Child SA exists.

$ ze-demo card topic-ipsec failure
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ipsec/5-mismatch.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

$ ze-demo card topic-ipsec diagnosis
$ ze cli -c 'show vpn ipsec | limit peer responder | no-more'
$ ze cli -c 'show log recent | limit level warn | match NO_PROPOSAL_CHOSEN | last 1 | yaml | no-more'
$ ze cli -c 'show vpn ipsec dataplane sa | yaml | no-more'
$ ze cli -c 'show vpn ipsec dataplane drift | yaml | no-more'

The same log entry carries peer responder and notify NO_PROPOSAL_CHOSEN
under attributes beside the message that IKE remains established. An empty
drift result means the engine and kernel agree, not that a tunnel carries traffic.
Load 2-esp.conf, review and commit, then clear vpn ipsec sa peer responder.
Verify the new kernel SPIs, successful protected ping and increasing packets-in.
The shown Ze process is never restarted.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ipsec/2-esp.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit
$ ze cli -c 'clear vpn ipsec sa peer responder | no-more'
$ ze-demo run showcase-lab control vpn ping
$ ze cli -c 'show vpn ipsec | no-more'
$ ze cli -c 'show vpn ipsec dataplane sa | no-more'
$ ze-demo card topic-ipsec recap

Vendor mapping: Junos show security ike security-associations reads IKE state;
show security ipsec security-associations reads the IPsec SAs and their SPIs.
https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-security-ike-security-associations.html
https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-security-ipsec-security-associations.html
https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/statement/security-edit-proposal.html
```


## Live traffic attribution

### Demo: Find the source of a traffic spike

We’ll measure a quiet link, start a large transfer and use the change in byte counts to identify the sender and the service it’s using.

[Download the asciicast recording](../../../../assets/demos/traffic-anomaly.cast?v=847e92a92f) · [Plain-text transcript](../../../../assets/demos/traffic-anomaly.txt?v=1167c1c9c9)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 20 seconds.

```console
Traffic usage live attribution walkthrough

Lab: traffic0 at 10.77.0.1, real sender 10.77.0.2 and HTTP server port 8080.
$ ze-demo card topic-traffic overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show traffic usage | no-more'

Load: bounded eBPF accounting and traffic0 attachment in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/traffic/1-accounting.conf
ze# show | compare
ze# load file absolute merge topics/traffic/2-interface.conf
ze# show | compare
ze# commit now

Proof: real ping and curl populate source, ICMP and TCP/8080 byte totals.
Long shell commands below quote their first painted-row prefix, not invented output.
$ ze-demo card topic-traffic proof
$ ip netns exec traffic-peer ping -c 3 -W 2 10.77.0.1
$ ip netns exec traffic-peer curl --fail --silent --show-error --max-time 5
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'

Failure: bounded heavier senders increase those specific totals in successive snapshots; filtered metrics identify the source.
$ ze-demo card topic-traffic failure
$ ze-demo run showcase-lab control traffic burst
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ ze cli -c 'show metrics label interface traffic0 label src_ip 10.77.0.2 | limit name ze_traffic_usage_ingress_bytes_total | no-more'
$ ze cli -c 'show metrics label interface traffic0 label dst_port 8080 label protocol tcp | limit name ze_traffic_usage_ingress_port
$ ze cli -c 'show metrics label interface traffic0 label dst_port 0 label protocol icmp | limit name ze_traffic_usage_ingress_port

Fix: stop the senders and require cumulative totals to settle for two seconds within ten seconds, without resetting counters or replacing Ze.
$ ze-demo card topic-traffic fix
$ ze-demo run showcase-lab control traffic stop
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ ze cli -c 'show traffic usage | limit name traffic0 | no-more'
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-traffic recap
```


## VRRP uplink tracking and gateway failover

### Demo: Keep a gateway available if a link fails

The Virtual Router Redundancy Protocol (VRRP) lets two routers share one gateway address. We’ll disconnect a link and check which router takes over.

[Download the asciicast recording](../../../../assets/demos/vrrp-tracking.cast?v=697ae12d0d) · [Plain-text transcript](../../../../assets/demos/vrrp-tracking.txt?v=577d1b843c)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 40 seconds.

```console
VRRP tracking and peer-failover walkthrough

Lab: VIP 203.0.113.1, VRID 12; shown Ze priority 200 and keepalived priority 100.
$ ze-demo card topic-vrrp overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show vrrp | no-more'

Load: gateway group and tracked zetrk1 decrement 150 in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/vrrp/1-group.conf
ze# show | compare
ze# load file absolute merge topics/vrrp/2-tracking.conf
ze# show | compare
ze# commit now

Proof: show vrrp, kernel VIP ownership, virtual MAC and a real reachability probe.
$ ze-demo card topic-vrrp proof
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip -br address show
$ ip netns exec showcase-vrrp ping -I eth0 -c 3 -W 2 203.0.113.1

Failure: uplink down makes Ze Backup at 50; stopping only keepalived makes Ze Master at 50.
$ ze-demo card topic-vrrp failure
$ ze-demo run showcase-lab control tracked-uplink down
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip link show zetrk1
$ ip -n showcase-vrrp -br address show
$ ping -I zeptrk0 -c 3 -W 2 203.0.113.1
$ ze-demo card topic-vrrp takeover
$ ze-demo run showcase-lab control keepalived stop
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip -br address show
$ ip -n showcase-vrrp -br address show
$ ip netns exec showcase-vrrp ping -I eth0 -c 3 -W 2 203.0.113.1

Fix: restart keepalived (Ze Backup 50), restore uplink (Ze Master 200), inspect statistics and reachability with the same shown PID.
$ ze-demo card topic-vrrp fix
$ ze-demo run showcase-lab control keepalived start
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip -n showcase-vrrp -br address show
$ ze-demo run showcase-lab control tracked-uplink up
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ze cli -c 'show vrrp | statistics | no-more'
$ ip -br link show
$ ip netns exec showcase-vrrp ping -I eth0 -c 3 -W 2 203.0.113.1
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-vrrp recap
```


## Offline Linux host inventory

### Demo: Check a Linux machine before starting Ze

We’ll find the Linux version, count processor cores and check how much memory is available. These checks still work when the Ze service is stopped.

[Download the asciicast recording](../../../../assets/demos/host-inventory.cast?v=b1b4c516ad) · [Plain-text transcript](../../../../assets/demos/host-inventory.txt?v=c197a8f8ea)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 1 minute 11 seconds.

```console
An operator needs to inspect an unfamiliar Linux host before starting Ze.

$ ze show host '|' kernel '|' yaml
The complete live kernel inventory is displayed.

$ ze show host '|' cpu '|' yaml
The complete CPU topology, model, core, and thread inventory is displayed.

$ ze show host '|' memory '|' yaml
The complete memory capacity, availability, cache, swap, and ECC inventory is displayed.

The commands work without a running Ze daemon. Every field returned by `ze show host` remains visible and machine-readable.
```


## Configuration dependency impact

### Demo: Find out which neighbours a change would affect

A group lets us give several routers the same setting. Before we edit the transit group, we’ll ask Ze which neighbours would be affected.

[Download the asciicast recording](../../../../assets/demos/config-graph.cast?v=02a46f42ab) · [Plain-text transcript](../../../../assets/demos/config-graph.txt?v=7a64ac5a0c)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 1 minute 32 seconds.

```console
An operator needs to change the transit group's remote ASN and identify every peer that inherits it before scheduling maintenance.

$ ze config show router.conf bgp group transit
The scoped configuration shows `upstream-a` and `upstream-b` inside the transit group.

$ ze config validate router.conf
configuration valid

$ ze config graph router.conf | ze pipe text | ze pipe match peer/upstream
$ ze config graph router.conf | ze pipe text | ze pipe match group/transit
$ ze config graph router.conf | ze pipe text | ze pipe match inherits
The graph answer holds two lists, `nodes` and `edges`. A row operator such as `match` has no single set of rows there, so Ze refuses it by name instead of picking one list. `| text` renders both lists as aligned rows, one relationship to a line. `| match` then keeps the lines that name the two peers, the group they share, and the two `inherits` relationships.

No reporting helper creates the displayed relationships. The command filters Ze's graph output directly through Ze's format pipeline.
```

