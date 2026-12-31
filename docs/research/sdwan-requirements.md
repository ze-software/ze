# Ze SD-WAN Tender Requirements and Gap Analysis

Working note on what Ze needs to bid credibly for SD-WAN tenders under the MEF (Mplify Alliance) SD-WAN standards and standard enterprise or carrier RFPs.

Corrected 2026-12-27 against the text of MEF 70.2 and the current Ze pages. This page keeps the tender view. What the standard itself asks, requirement by requirement, is in `docs/research/sdwan-mef-70.2-ledger.md`; the proposed design is in `docs/research/sdwan-design.md`; the specs are in `plan/post-release/features/spec-sdwan-0-umbrella.md`.

---

## 1. Standards Baseline (MEF / Mplify Alliance)

MEF defines SD-WAN by externally visible service behavior rather than by specific wire protocols:

> An overlay connectivity service that optimizes transport of IP packets over one or more Underlay Connectivity Services by recognizing Application Flows and applying Policies to determine forwarding behavior. (MEF 70.2)

| Standard | Revision | Scope |
|---|---|---|
| **MEF 70.2** | Oct 2023 (supersedes 70 and 70.1) | Core SD-WAN service attributes and framework: SD-WAN UNI, SD-WAN Edge, Underlay Connectivity Services (UCS), Tunnel Virtual Connections (TVC), SD-WAN Virtual Connection (SWVC) and End Points (SWVCEP), Application Flows, and Policy Criteria. |
| **MEF 88** | — | Application security for SD-WAN: inline firewall, URL filtering, malware protection, and threat policy actions. |
| **MEF 105** | — | Performance monitoring and service readiness testing (SOAM): standardized measurement and reporting of latency, jitter, packet loss, and availability. |
| **MEF 117** | — | SASE service attributes and framework: combining SD-WAN with cloud-delivered Security Service Edge (SSE) and Zero Trust (MEF 118). |

### Core MEF 70.2 Policy Criteria

| Criterion | Meaning |
|---|---|
| `PUBLIC-PRIVATE` | `Private-Only` (private UCS such as MPLS only) vs `Either` (public Internet allowed). |
| `ENCRYPTION` | `Required-Always` (encrypt every TVC) vs `Required-Public-Only` (encrypt TVCs over public UCS) vs `Optional`. |
| `INTERNET-BREAKOUT` | Local Internet offload at the Edge vs backhaul. If disabled, Internet-destined packets are dropped. When local breakout applies, overlay criteria (`PUBLIC-PRIVATE`, `ENCRYPTION`, `VIRTUAL-TOPOLOGY`) are ignored, while `BANDWIDTH`, `BILLING-METHOD`, and ingress security still apply. |
| `BILLING-METHOD` | Steers flows according to flat-rate vs metered/usage-based underlay billing. |
| `BANDWIDTH` | Bandwidth limits and commitments per application flow or policy. |
| `BACKUP` | Primary vs backup underlay selection. |
| `VIRTUAL-TOPOLOGY` | Overlay connectivity topology per flow (hub-and-spoke, mesh, etc.). |
| Performance / SLA objectives | Latency, jitter, and packet-loss targets governing dynamic path selection. |

Only `ENCRYPTION`, `INTERNET-BREAKOUT` and `PUBLIC-PRIVATE` are mandatory (R35). The others are recommended (D3), together with five the table omits: `ALLOWED-DESTINATION-ZONES`, `BUSINESS-IMPORTANCE`, the two security criteria (ingress and egress) and `EGRESS-BLOCK`. A recommended criterion still has a mandatory default: a policy that names no destination zone reaches only its own zone (R62).

Note: The repository holds `standards/reference/ietf/idr/draft-ietf-idr-sdwan-edge-discovery.txt` and our own summaries under `standards/reference/mef/`.

---

## 2. Existing Ze Foundation

Ze already implements most of the underlying router, tunnel, and fleet plumbing:

| Layer | Existing Ze Capabilities | Reference |
|---|---|---|
| **Access and underlay** | Ethernet, VLAN 802.1Q/802.1p, PPPoE client, DHCPv4/v6 client with IA_PD, BGP, OSPF, IS-IS, static routes with ECMP/weighted ECMP and BFD failover, VRRP | `docs/features/interfaces.md`, `docs/guide/static-routes.md`, `docs/features.md` |
| **Overlay tunnels and crypto** | IKEv2 (initiator and responder, PSK/X.509/EAP, NAT-T, MOBIKE), XFRM route-based IPsec interfaces, WireGuard, GRE/VXLAN/IPIP tunnels, PKI store | `docs/features.md`, `docs/guide/ipsec.md` |
| **Dataplane and edge services** | Stateful nftables firewall, SNAT/DNAT/masquerade, TCP MSS clamping, L3/L4 policy routing (`policy route`), QoS (`traffic-control`), Flow Export (sFlow/NetFlow v9/IPFIX), Prometheus telemetry, DHCPv4 server, DNS resolver | `docs/guide/firewall.md`, `docs/guide/policy-routing.md`, `internal/component/traffic/` |
| **Central management** | `managed` hub/client over TLS 1.3 with config fetch/push, SHA-1 hash-chain drift detection, device inventory/health/samples, alarms, centralized audit log, OTA push (`ze appliance push`) | `docs/features/fleet-management.md` |

---

## 3. Priority 1: Mandatory Compliance Gaps (Tender Disqualifiers)

Without these five capabilities, an RFP evaluator classifies Ze as a centrally managed VPN router rather than an SD-WAN solution.

These are tender expectations, not MEF 70.2 requirements. The standard does not mandate R1, R3 or R5. Of R2 it needs only that an application can be matched by name, without packet inspection. It needs R4 only when one router carries several services. The gap that MEF 70.2 does make mandatory is the policy layer itself: zones, ordered application definitions, policies with a mandatory discard, and breakout. None of R1 to R5 describes it.

### R1. Active SLA Probing and Dynamic Path Selection (MEF 70.2, MEF 105)

- **Current state:** BFD provides binary up/down liveness for BGP, OSPF, and static routes. `policy route` maps static L3/L4 matches via nftables fwmarks to fixed routing tables or next-hops.
- **Missing:**
  - Continuous active path-quality probing across every overlay tunnel and underlay link (TWAMP, STAMP, or lightweight synthetic UDP/BFD-style probes measuring one-way or round-trip latency, jitter, packet loss, and optionally MOS).
  - Named SLA profiles defining thresholds (for example: latency < 50 ms, jitter < 10 ms, loss < 1%) and hold-down / hysteresis timers to prevent path flapping during brownouts.
  - Dynamic steering controller that updates policy-routing tables or next-hop groups when a path degrades (not only when an interface or BFD session goes hard-down), while preserving session stickiness where required.
  - Operational visibility (`show` commands, Prometheus metrics, and fleet sample export) exposing per-tunnel and per-underlay SLA state and steering switchover history.

### R2. L7 Application Classification / Application-Aware Policies (MEF 70.2)

- **Current state:** Firewall matches L3/L4 fields (IP/prefix, ports, protocol, and IPv4-only DSCP); `policy route` matches IP/prefix, ports, protocol, and TCP flags (no DSCP yet). The firewall supports URL- and DNS-sourced address groups, while `policy route` rejects externally sourced dynamic groups at commit time.
- **Missing:**
  - Flow-level L7 application identification: at minimum TLS SNI extraction, DNS-snooped SaaS domain classification, and QUIC/HTTP host recognition; ideally a pluggable DPI/eBPF engine (for example nDPI or custom eBPF classifier) with updatable application signature packs.
  - Application Flow and Application Flow Group abstractions usable directly in steering (`policy route`), QoS (`traffic-control`), local Internet breakout, and firewall rules.
  - First-packet classification handling and flow caching (conntrack mark/label propagation) so subsequent packets in an identified flow follow the chosen path without re-inspection.

### R3. Automated Overlay Control Plane (Auto-VPN)

- **Current state:** IPsec (`vpn ipsec`), WireGuard, and GRE tunnels are configured statically peer by peer. BGP RFC 9012 Tunnel Encapsulation consumption is only a skeleton spec (`plan/post-release/features/spec-bgp-tunnel-encapsulation-consumption.md`).
- **Missing:**
  - Overlay control plane (either hub-brokered via `managed` or BGP-signaled using RFC 9012 / `draft-ietf-idr-sdwan-edge-discovery`) that distributes underlay endpoints, NAT mappings, encryption keys/certificates, and site prefixes automatically.
  - Declarative topology modes: hub-and-spoke, partial mesh, and on-demand dynamic spoke-to-spoke tunnels (MEF `VIRTUAL-TOPOLOGY`).
  - Automatic handling of dynamic WAN IPs and dual-NAT scenarios (STUN/rendezvous or hub-assisted NAT hole punching and fallback through a hub when direct spoke-to-spoke NAT traversal fails).
  - Automated key/certificate lifecycle and rotation across all edges in an overlay without manual peer edits.

### R4. VRF Multi-Tenancy and Segmentation (MEF SWVC Isolation)

- **Current state:** Named network instances (VRFs) work with static routes, IS-IS, OSPF, unicast BGP, policy routing and BFD (`docs/guide/network-instances.md`).
- **Missing:**
  - Firewall rules, the DHCP client, and DNS and DHCP services inside a named instance, so that one edge device can carry independent MEF SWVCs.
  - Support for overlapping IP address spaces across VRFs (corporate LAN, guest Wi-Fi, VoIP, PCI/OT, or multiple MSP customers on shared hub/edge hardware).
  - Controlled cross-VRF route leaking and policy-based steering between VRFs, plus VRF-aware overlay route exchange (BGP VPNv4/VPNv6 or per-VRF overlay tunnels).

### R5. WAN Zero-Touch Provisioning (ZTP) and Fleet Orchestration

- **Current state:** `ze provision` performs LAN PXE/iPXE installation, not WAN ZTP. `managed` requires pre-configured hub host, per-client token, and CA. Device command relay is implemented (`docs/architecture/fleet-config.md`, `docs/guide/fleet-config.md`); fleet templates (`plan/post-release/features/spec-fleet-2-config-templates.md`), staged rollouts (`plan/post-release/features/spec-fleet-5-staged-rollout.md`), and parts of the fleet web UI (`plan/post-release/features/spec-fleet-ui-0-umbrella.md`) remain in progress. `plan/post-release/features/spec-fleet-0-umbrella.md` explicitly excludes ZTP, automated device certificate enrollment, and multi-hub HA.
- **Missing:**
  - **WAN ZTP:** Ship an unconfigured appliance to a branch, plug into DHCP/PPPoE/LTE WAN, authenticate via hardware identity (serial/TPM/factory cert) against a bootstrap redirector or controller, enroll a device certificate (EST/SCEP/ACME or hub CA), and pull site configuration automatically.
  - **Template-driven configuration:** Site/profile templates with per-site variables, inheritance, diff preview, and staged/canary rollouts with automatic pause on failure.
  - **Controller high availability:** Multi-hub HA/clustering so control plane management survives hub loss or maintenance.
  - **Multi-tenant RBAC and management portal:** Tenant isolation, role-based access control, estate topology view, and self-service read-only or co-managed customer views.

---

## 4. Priority 2: High-Weight RFP Scoring Requirements

These items regularly appear as mandatory or heavily weighted sections in enterprise and MSP SD-WAN tenders.

### R6. WAN Remediation, Cost/Backup Policy, and Local Internet Breakout

- **Current state:** Static weighted ECMP and basic NAT exist. No packet remediation or metered-underlay policy exists.
- **Missing:**
  - **Link remediation:** Forward Error Correction (FEC) and per-packet duplication across dual underlays for voice/video over lossy broadband or cellular links.
  - **MEF 70.2 `BILLING-METHOD` and `BACKUP` policies:** Tag underlays as flat-rate vs metered/usage-based and primary vs backup (for example, keep an LTE circuit idle except for probes unless primary WAN fails or violates SLA, with optional monthly data caps).
  - **MEF 70.2 `INTERNET-BREAKOUT` (DIA):** Per-application local Internet breakout with active SaaS probing (DNS/HTTP/TCP probes to M365, Google Workspace, Salesforce over each WAN) and automatic NAT failover between local WANs or backhaul to a hub.
  - **Explicit MEF policy rule semantics:** Enforce drop-on-disabled Internet breakout and ensure local breakout honors `BANDWIDTH`, `BILLING-METHOD`, and ingress security while bypassing overlay-only criteria.

### R7. Branch Access Interface Completeness

- **Current state:** Ethernet, VLAN, bridge, bonding with LACP, PPPoE client, DHCPv4/v6 client, and VRRP are implemented.
- **Missing:**
  - **Cellular LTE/5G WWAN:** Modem control (QMI/MBIM), APN/PIN/bearer management, signal/carrier telemetry, and auto-redial (`plan/post-release/features/spec-iface-wwan-lte-modem.md`).
  - **DHCP relay:** Missing, and no spec covers it; common at branch sites with centralized enterprise DHCP servers.
  - **Dynamic WAN route/NAT resilience:** Seamless failover of DHCP/PPPoE/WWAN default routes, NAT pools, and overlay tunnels when WAN leases renew or change IP.

### R8. Integrated Security and SASE Readiness (MEF 88, MEF 117)

- **Current state:** Stateful L3/L4 nftables firewall, NAT, CoPP, DDoS mitigation, and sourced URL/DNS/country address groups exist. Zone-based firewall is a skeleton (`plan/post-release/features/spec-firewall-zones.md`).
- **Missing:**
  - **Zone-based firewall:** Complete `spec-firewall-zones.md` so branch policies are written as LAN/Guest/DMZ/WAN/Overlay zone matrices.
  - **Cloud SSE / SASE integration (fastest path for MEF 117):** Automated IPsec/GRE tunnel provisioning, health-checking, and policy steering into third-party cloud SSE providers (Zscaler, Cloudflare, Netskope, Palo Alto Prisma).
  - **On-box MEF 88 security (where tenders demand an all-in-one UTM/SD-WAN edge):** IDS/IPS (for example Suricata integration or container workload), DNS security/category filtering, URL filtering, and threat-feed integration.
  - **CrowdSec (`https://www.crowdsec.net/`):** Collaborative threat intelligence and bouncer integration feeding Ze firewall address groups (`url` or `external` nftables sets), BGP RTBH, or WAF block feedback.
  - **Vedette (`https://github.com/knt048/vedette`, Apache-2.0):** Out-of-band LAN asset-discovery and CISA KEV / EPSS / CVE exploited-vulnerability alerting (deployable as a companion container workload on a Ze edge box or feeding firewall block rules into Ze).
  - **NetAPI Compromised IPs (`https://netapi.com/compromised-ips/`, CC BY 4.0):** Hourly honeypot IPv4 threat feed (plain text, CSV, JSONL, Suricata rules) consumable via Ze's URL-sourced `policy address-group` for firewall blocking or BGP RTBH.
  - **Coraza WAF (`https://github.com/corazawaf/coraza` and `https://github.com/corazawaf/coraza-spoa`, Apache-2.0):** Pure-Go ModSecurity SecLang + OWASP CRS inline HTTP/HTTPS inspection engine.

---

## 5. Priority 3: Commercial, Scale, and Operational Readiness

### R9. Cloud On-Ramp Virtual Edges

- Pre-built, tested virtual appliance images (AWS AMI, Azure VHD, GCP image, KVM/VMware OVA) with cloud-init / ZTP support so customers can terminate the SD-WAN overlay directly inside cloud VPCs/VNets.

### R10. Subscriber-Facing SLA and Performance Reporting (MEF 105)

- Historical per-site, per-underlay, and per-application SLA compliance reports (availability %, latency/jitter/loss percentiles, switchover counts, bandwidth utilization per app and underlay) exportable via UI, API, and scheduled reports.

### R11. Dataplane Throughput, Maturity, and Certification

- **Maturity:** Most capabilities in `docs/features.md` are currently marked `Experimental` or `Experimental (partial)`. Tendered capabilities need `Supported` status with documented interop and scale test evidence.
- **Encrypted throughput:** High-bandwidth hub and large-branch tenders (1 Gbps to 10+ Gbps encrypted IPsec) require validated throughput numbers and likely VPP/DPDK or kernel crypto-offload tuning.
- **Certification:** Carrier tenders occasionally require formal MEF 3.0 SD-WAN certification (verified against MEF 70.2 / 88 / 105 test suites).

---

## 6. Suggested Phasing

| Phase | Target Market | Scope |
|---|---|---|
| **Phase 1: Minimum Viable MEF 70.2 SD-WAN** | ISP / MSP managed branch CPE | The MEF 70.2 policy layer (`plan/post-release/features/spec-sdwan-0-umbrella.md`), R1 (SLA probing + dynamic steering), R2 (SNI/DNS + L7 app classification), R3 (Auto-VPN hub-and-spoke + mesh), R4 (firewall and services in VRFs), R5 (WAN ZTP + fleet templates/staged rollout/HA), R7 (LTE/5G WWAN, DHCP relay) |
| **Phase 2: Enterprise RFP Competitive** | Mid-market and distributed enterprise | R6 (FEC/duplication, metered-link backup policies, SaaS DIA probing), R8 (zone-based firewall + automated cloud SSE tunneling), R9 (AWS/Azure/GCP virtual edge images), R10 (MEF 105 SLA dashboards and reports) |
| **Phase 3: Carrier / Full SASE** | Tier-1 carrier and regulated tenders | R8 (on-box IDS/IPS and URL/DNS security or native SSE), R11 (high-throughput VPP/crypto offload benchmarks, formal MEF 3.0 certification) |
