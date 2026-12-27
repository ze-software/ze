# MEF 70.2 -- SD-WAN Service Attributes and Service Framework

Non-normative clean-room reference summary. Publisher: Mplify Alliance (formerly MEF Forum), October 2023 (supersedes MEF 70 from 2019 and MEF 70.1 from 2021). Not an enrolled requirement set.

## Core Definition

MEF 70.2 defines an SD-WAN service strictly by externally visible behavior rather than by underlying wire protocols or vendor implementation:

> An overlay connectivity service that optimizes transport of IP packets over one or more Underlay Connectivity Services (UCS) by recognizing Application Flows and applying Policies to determine forwarding behavior.

## Architectural Concepts

| Term | Role |
|------|------|
| **SD-WAN Subscriber and Service Provider** | The buyer and seller roles between whom service attributes are agreed. |
| **SD-WAN UNI (User-Network Interface)** | The physical or logical demarcation point where a subscriber site connects to the SD-WAN service. |
| **SD-WAN Edge** | The physical or virtual function located between the SD-WAN UNI and the underlays that classifies flows, enforces policies, and steers IP packets. |
| **Underlay Connectivity Service (UCS)** | Any underlying transport carrying SD-WAN traffic (for example MPLS, dedicated Internet, broadband Internet, Ethernet, or LTE/5G). Each UCS has attributes including public vs private type and flat-rate vs usage-based billing. |
| **Tunnel Virtual Connection (TVC)** | Logical point-to-point overlay tunnels built across UCSs between SD-WAN Edges. TVCs are internal to the provider implementation and selected dynamically per flow according to policy. |
| **SD-WAN Virtual Connection (SWVC)** | The logical Layer 3 virtual private network construct associating multiple SWVC End Points. |
| **SWVC End Point (SWVCEP)** | The logical endpoint at an SD-WAN UNI where ingress IP packets are classified into Application Flows and where Policy Maps and routing rules are applied. |
| **Application Flow and Flow Group** | IP packets sharing common classification criteria (L2/L3/L4 header fields or L7 inspection), grouped so a single Policy governs related applications. |

## Policy Criteria

Each SWVC End Point maps Application Flow Groups to Policy Criteria:

| Criterion | Values / Behavior |
|-----------|-------------------|
| `PUBLIC-PRIVATE` | `Private-Only` restricts the flow to TVCs crossing private UCSs; `Either` (or omitted) allows both public and private underlays. |
| `ENCRYPTION` | `Required-Always` (encrypt every TVC), `Required-Public-Only` (encrypt TVCs crossing public UCSs), or `Optional` (leaves encryption to provider discretion). |
| `INTERNET-BREAKOUT` | Determines whether Internet-destined packets break out locally at the Edge or are backhauled over a TVC. If disabled, Internet-destined packets are discarded. When local breakout applies, overlay criteria (`PUBLIC-PRIVATE`, `ENCRYPTION`, `VIRTUAL-TOPOLOGY`) are ignored, while `BANDWIDTH`, `BILLING-METHOD`, and ingress application security (`AF-SECURITY-INGRESS`) still apply. |
| `BILLING-METHOD` | Steers flows according to flat-rate vs usage-based (metered) underlay billing models. |
| `BANDWIDTH` | Enforces bandwidth commitments or limits per application flow or policy. |
| `BACKUP` | Distinguishes primary vs backup underlays for path preference. |
| `VIRTUAL-TOPOLOGY` | Constrains overlay forwarding topology per flow (such as hub-and-spoke or mesh). |
| Performance objectives | Latency, jitter, and packet-loss targets governing dynamic underlay and TVC selection (monitored per [MEF 105](mef-105.md)). |

## Evolution Across Revisions

| Revision | Year | Key additions |
|----------|------|---------------|
| MEF 70 | 2019 | Initial baseline terminology (UNI, Edge, SWVC, Application Flows, policy-based steering). |
| MEF 70.1 | 2021 | Formal UCS attributes, measurable application performance metrics across provider networks, and hooks for application security ([MEF 88](mef-88.md)). |
| MEF 70.2 | 2023 | Refined service framework, terminology, and policy criteria aligned with multi-vendor orchestration and SASE ([MEF 117](mef-117.md)). |
