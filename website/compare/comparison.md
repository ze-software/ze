# How Ze compares

Compare BGP implementations, check OSPF and IS-IS support, or compare Ze, VyOS, freeRtr, osvbng and Teraplane as network operating systems.

> **AI-generated comparisons.** We apologise for any inaccuracies. We welcome reports of errors or misrepresentations and will correct confirmed mistakes. Please include the affected claim and a source if you have one. [Report a correction on GitHub](https://github.com/ze-software/ze/issues).

**Ze is pre-release.** A **Yes** for Ze means the code does it today. It does not mean that production use has proven it.
Treat a Ze feature as Experimental unless the [feature status page](../reference/feature-status/) says Supported.

**Last reviewed 29 December 2026.** Each page identifies the software versions or source snapshots behind its findings.

Download one CSV record per feature and implementation, or use the JSON that generates the tables.
The page review date covers the revision as a whole. A blank date in the CSV means no individual review was recorded.

| Comparison | Spreadsheet | Source data |
| --- | --- | --- |
| [BGP](bgp/) | [BGP CSV](../data/comparisons/bgp.csv) | [BGP JSON](../data/comparisons/bgp.json) |
| [OSPF and IS-IS](igp/) | [IGP CSV](../data/comparisons/igp.csv) | [IGP JSON](../data/comparisons/igp.json) |
| [Network operating systems](nos/) | [NOS CSV](../data/comparisons/nos.csv) | [NOS JSON](../data/comparisons/nos.json) |

<div class="cards compare-dispatch">
  <a class="card cat-routing compare-card-bgp" href="bgp/">
    <span class="cat">BGP</span>
    <h3>BGP daemon comparison</h3>
    <p>Ze against BIRD, FRR, OpenBGPD, GoBGP, bio-rd, ExaBGP, RustyBGP, rustbgpd, and freeRtr across AFI/SAFI, core protocol, policy, security, observability, APIs, operations, and best-path behavior.</p>
    <ul>
      <li>Best for protocol capability checks.</li>
      <li>Includes where Ze is behind today.</li>
      <li>One page for each section, with a filter by feature or implementation.</li>
    </ul>
  </a>
  <a class="card cat-routing compare-card-igp" href="igp/">
    <span class="cat">IGP</span>
    <h3>OSPF and IS-IS comparison</h3>
    <p>Ze against FRR, BIRD, freeRtr, OpenBSD and Holo, one feature or standard at a time.</p>
    <ul>
      <li>Best for checking support for one OSPF or IS-IS feature.</li>
      <li>Includes where Ze is behind today.</li>
      <li>One page for each section, with a filter by feature or implementation.</li>
    </ul>
  </a>
  <a class="card cat-platform compare-card-nos" href="nos/">
    <span class="cat">NOS</span>
    <h3>Open Source Network OS comparison</h3>
    <p>Ze against VyOS, freeRtr, osvbng and Teraplane across routing, interfaces, firewall, NAT, VPN, AAA, services, management APIs, automation, packaging, observability, tests, and implementation model.</p>
    <ul>
      <li>Best for router/NOS product decisions.</li>
      <li>Includes source revisions and links to the evidence.</li>
      <li>One page for each section, with a filter for its tables.</li>
    </ul>
  </a>
</div>

## Source comparisons

These pages explain how each project and Ze are built, and what each choice means for an operator.
Claude Opus 5.6, an AI model, wrote them on 28 and 29 December 2026 from the source code. Each page names its review date and the versions it read.

- [BIRD 2 and 3](source/bird/)
- [FRR](source/frr/)
- [VyOS](source/vyos/)
- [freeRtr](source/freertr/), in 25 reports
- [osvbng](source/osvbng/), a broadband gateway
- [Teraplane](source/teraplane/), a router with its own packet engine

## Reading the pages

**Yes** means the documentation or implementation shows the named operation. **Partial** identifies a limited implementation.
**No** applies to the operation, version and scope shown in the cell. A missing manual entry alone is inconclusive.
**Unclear** means the evidence is incomplete. **Not checked** means the review did not cover that combination.
**N/A** means the operation does not apply to the product's role.

Every finding has an **i** button. Hover over the cell, focus the button or tap it to see the review date, follow the sources and read any explanation.
A review date on an **Unclear** finding records when we checked the evidence. The explanation says what remains unresolved.

The search box on each section page filters rows locally.
Use the column controls to choose the implementations you want to compare.

## Evidence and fairness policy

Each comparison identifies the version checked and the operation being compared.
A project may provide that operation through a bundled daemon, library or separate
official tool. We name the integration where it matters. A missing citation or
an incomplete search cannot establish that a feature is absent.
