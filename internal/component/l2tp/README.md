# L2TP, PPPoE, and Subscriber Access (`internal/component/l2tp`)

Owns Ze's subscriber access subsystem (`ze_l2tp`): L2TPv2 (RFC 2661) wire codec, tunnel/session FSMs, and initiator/responder subsystem; transport-agnostic PPP control plane (LCP, CHAP/PAP, IPCP, IPv6CP) and `/dev/ppp` kernel channel owner; PPPoE (RFC 2516) access concentrator (kernel and VPP dataplanes) and CPE PPPoE client dialer; the shared `subscriber` session model and handler registries; and subscriber plugins (`authlocal`, `authradius`, `pool`, `shaper`, `pppoe-kernel`, `pppoe-vpp`). Does not own admin AAA authentication (`internal/component/aaa/`, `internal/component/radius/`) or hub subsystem startup wiring (`cmd/ze/hub/register_l2tp.go`).

## Primary design document (read first)

- `docs/architecture/l2tp/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and `ze_l2tp` compile-tag contracts |
| `ai/doors/access-security.md` | Subscriber auth priority rules, `ppp` leaf boundary, `ze_l2tp` gate, and interop gates |
| `ai/digests/subscriber.md` | End-to-end L2TP and PPPoE session flow through PPP, auth, pool, and shaper |
| `docs/architecture/l2tp/subscriber-session-model.md` | Unified subscriber session model, handler registries, and event namespace |
| `docs/architecture/l2tp/bng-5-pppoe.md` | PPPoE access concentrator discovery, AC-Cookie, dataplanes, and CLI |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | PPPoE client dialer and CPE uplink interface integration |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | RADIUS Access-Accept subscriber attribute routing and CoA/Disconnect handling |
| `docs/architecture/l2tp/followup-l2tp-call.md` | L2TPv2 initiator half for dialing tunnels and placing calls |
| `docs/architecture/l2tp/l2tp-9-observer.md` | Per-session lifecycle event rings and echo quality measurement |
| `docs/architecture/l2tp/l2tp-10-metrics.md` | Prometheus metrics for L2TP sessions and RADIUS servers |
| `docs/architecture/wire/l2tp.md` | L2TPv2 wire format, AVP encoding, and hidden-AVP layout |
| `docs/architecture/testing/interop.md` | L2TP, PPPoE, accel-ppp, and FreeRADIUS interop test suites |
| `standards/rfc/short/rfc2661.md` | Normative RFC 2661 L2TPv2 requirements |
| `standards/rfc/short/rfc2516.md` | Normative RFC 2516 PPPoE requirements |
| `standards/rfc/short/rfc1661.md` | Normative RFC 1661 PPP LCP requirements |
| `standards/rfc/short/rfc2865.md` | Normative RFC 2865 RADIUS authentication requirements |
| `standards/rfc/short/rfc2866.md` | Normative RFC 2866 RADIUS accounting requirements |
| `standards/rfc/short/rfc5176.md` | Normative RFC 5176 RADIUS CoA/Disconnect requirements |
| `ai/rules/rfc-compliance.md` | RFC MUST/MUST NOT comments, wire diagrams, and discrimination records |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | L2TPv2 wire codec, tunnel/session FSMs, reactor, initiator/responder subsystem, config parsing, redistribution, health, and kernel capability enrollment |
| `cli` | Local `ze l2tp` CLI subcommand (`decode` offline wire decoder and SSH-forwarded show/teardown verbs) |
| `cmd` | Daemon operational RPC handlers for `show l2tp`, `clear l2tp`, and L2TP fleet metric samples |
| `cmd/yang` | Embeds and registers the L2TP operational command YANG schema module |
| `events` | Typed EventBus handles for L2TP route-change and tunnel/session lifecycle events |
| `plugins/authlocal` | Local subscriber authentication plugin (`AuthPriorityLocal`) verifying PPP credentials |
| `plugins/authlocal/yang` | Embeds and registers the L2TP local authentication YANG schema module |
| `plugins/authradius` | RADIUS subscriber authentication, accounting, and RFC 5176 CoA/Disconnect plugin (`AuthPriorityRemote`) |
| `plugins/authradius/yang` | Embeds and registers the L2TP RADIUS authentication YANG schema module |
| `plugins/pool` | Subscriber IP address pool allocator plugin and `show l2tp pool` command proxy |
| `plugins/pool/yang` | Embeds and registers the L2TP address pool configuration and command YANG modules |
| `plugins/pppoe-kernel` | Registration plugin wiring the Linux kernel PPPoE session dataplane |
| `plugins/pppoe-vpp` | Registration plugin wiring the VPP PPPoE session dataplane (`ze_vpp`) |
| `plugins/shaper` | Subscriber traffic shaper plugin and rate control command proxies |
| `plugins/shaper/yang` | Embeds and registers the L2TP shaper configuration and command YANG modules |
| `ppp` | Transport-agnostic PPP control plane (LCP, PAP/CHAP, IPCP, IPv6CP) |
| `ppp/kernel` | Linux `/dev/ppp` kernel channel/unit session attachment and ordered I/O |
| `ppp/yang` | Embeds the shared LCP YANG grouping used by L2TP and PPPoE servers |
| `pppconfig` | Shared PPP/LCP configuration defaults and boundary extractors |
| `pppoe` | PPPoE (RFC 2516) access concentrator discovery, AC-Cookie, session lifecycle, and redistribution |
| `pppoe/cmd` | Daemon operational RPC handlers for `show pppoe`, `clear pppoe`, and PPPoE fleet metric samples |
| `pppoe/cmd/yang` | Embeds and registers the PPPoE operational command YANG schema module |
| `pppoe/dataplane` | Backend-agnostic PPPoE session dataplane registry and prepared-access interface |
| `pppoe/dataplane/kernel` | Linux kernel PPPoX socket and session dataplane factory |
| `pppoe/dataplane/vpp` | VPP PPPoE session dataplane factory and control-map ownership (`ze_vpp`) |
| `pppoe/dataplane/vpp/binapi/feature` | Generated GoVPP binary API bindings for VPP `feature.api` |
| `pppoe/dataplane/vpp/binapi/memclnt` | Generated GoVPP binary API bindings for VPP `memclnt.api` |
| `pppoe/dataplane/vpp/binapi/pppoe` | Generated GoVPP binary API bindings for VPP `pppoe.api` |
| `pppoe/yang` | Embeds and registers the PPPoE configuration and API YANG modules |
| `pppoeclient` | CPE PPPoE client dialer performing RFC 2516 discovery and kernel session setup |
| `subscriber` | Unified subscriber session model, handler registries (auth, pool, shaper), observer rings, and metrics |
| `subscriber/cmd` | Daemon RPC handlers for `show subscriber` operational commands |
| `subscriber/cmd/yang` | Embeds and registers the subscriber command YANG schema module |
| `subscriber/events` | Typed subscriber session event namespace and payloads |
| `yang` | Embeds and registers the L2TP configuration and API YANG schema modules |
