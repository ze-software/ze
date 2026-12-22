# Documentation

Explore the [feature catalogue](../features/) or follow a [guide](../guides/) to configure Ze.
Use the [reference](../reference/) to look up a command or setting.
If something goes wrong, [start with the symptom](../guides/production-diagnostics/#quick-reference)
or [ask for help](../faq/#help).

<div class="docs-path-grid cards" aria-label="Documentation paths">
    <article class="card docs-path-card cat-operate">
        <span class="cat">Start</span>
        <h2>Get Ze running</h2>
        <p>Guides that take you from a blank shell to a working setup.</p>
        <div class="link-list">
            <a href="../guides/quickstart/">Quickstart <span>build Ze on Linux and verify that two local BGP peers exchange routes</span></a>
            <a href="../guides/ze-install/">Install Ze <span>daemon install or bootable appliance</span></a>
            <a href="../guides/ubuntu-build-install/">Build on Ubuntu <span>compile, install, initialize the store, start SSH</span></a>
            <a href="../guides/configuration-model/">Configuration model <span>interfaces, services, routing and policy</span></a>
            <a href="../guides/config-editor/">Configuration editor <span>review a diff, commit changes and roll back</span></a>
            <a href="../guides/cli/">CLI tour <span>interactive, one-shot, pipes, and runtime control</span></a>
            <a href="../guides/lifecycle/">Lifecycle and rollback <span>reload, restart, archive, update, and recover</span></a>
        </div>
    </article>
    <article class="card docs-path-card cat-meta">
        <span class="cat">Operate</span>
        <h2>Do a specific job</h2>
        <p>Task-oriented guides for protocol setup, access services, migration, and diagnostics.</p>
        <div class="link-list">
            <a href="../use-cases/exabgp-migration/">ExaBGP migration <span>convert an existing config and process scripts</span></a>
            <a href="../guides/operator-access-rbac/">SSH and RBAC <span>local users, profiles, and operator access</span></a>
            <a href="../guides/radius/">RADIUS operator login <span>authenticate SSH, web, gNMI and looking glass users</span></a>
            <a href="../guides/flowspec-route-reflector/">FlowSpec route reflector <span>reflect FlowSpec routes to iBGP clients</span></a>
            <a href="../guides/flowspec-protected-router/">FlowSpec protected router <span>turn FlowSpec into nftables protection</span></a>
            <a href="../guides/ddos-mitigation/">DDoS mitigation <span>detect floods and respond locally or upstream</span></a>
            <a href="../guides/anomaly/">Anomaly detection <span>baseline source behavior and respond shadow-first</span></a>
            <a href="../guides/public-looking-glass/">Looking glass <span>publish read-only BGP visibility</span></a>
            <a href="../guides/firewall/">Firewall <span>filter traffic with packet rules</span></a>
            <a href="../guides/policy-routing/">Policy routing <span>choose a routing table or next hop for matching traffic</span></a>
            <a href="../guides/ospf/">OSPF <span>configure OSPFv2 or OSPFv3 and check neighbors</span></a>
            <a href="../guides/isis/">IS-IS <span>configure interfaces and check adjacencies</span></a>
            <a href="../guides/static-routes/">Static routes <span>set a next hop and verify the route</span></a>
            <a href="../guides/bfd/">BFD <span>detect forwarding failures and check a session on a live link</span></a>
            <a href="../guides/mpls/">MPLS <span>label switching with LDP and RSVP-TE</span></a>
            <a href="../guides/bgp-peering/#exchange-srv6-routes">SRv6 <span>exchange service routes and check SID reachability</span></a>
            <a href="../guides/traffic-control/">Traffic control <span>shape, queue, and prioritize egress traffic</span></a>
            <a href="../guides/pppoe/">PPPoE <span>configure an access concentrator and authenticate subscribers</span></a>
            <a href="../guides/l2tp/">L2TP <span>configure tunnels and inspect subscriber sessions</span></a>
            <a href="../guides/ipsec/">Native IPsec <span>configure IKEv2 initiator and responder tunnels</span></a>
            <a href="../guides/monitoring/">Monitoring <span>flow export, MRT, and operational checks</span></a>
            <a href="../guides/production-diagnostics/">Production diagnostics <span>investigate a failed session, a missing route or an unreachable service</span></a>
            <a href="../guides/debugging-tools/">Debugging tools <span>trace netlink events, capture packets, and inspect state</span></a>
            <a href="../guides/bgp-peering/">BGP peering <span>groups, families, capabilities, and verification</span></a>
            <a href="../guides/bgp-policy/">BGP policy <span>import, export, validation, and redistribution</span></a>
            <a href="../guides/bgp-resilience/">BGP resilience <span>refresh, GR, persistence, reflection, and multipath</span></a>
            <a href="../guides/fleet-config/">Fleet management <span>hub, managed clients, cached config, and reconnect</span></a>
        </div>
    </article>
    <article class="card docs-path-card cat-automate">
        <span class="cat">Automate</span>
        <h2>Use and extend Ze's interfaces</h2>
        <p>Management APIs, browser and public interfaces, and the plugin SDK.</p>
        <div class="link-list">
            <a href="../guides/api/">REST and gRPC <span>authentication, commands, config sessions, and streaming</span></a>
            <a href="../guides/gnmi/">gNMI <span>Capabilities, Get, Set, Subscribe, TLS, and metrics</span></a>
            <a href="../guides/web-interface/">Web interface <span>workbench, editing, commands, and live updates</span></a>
            <a href="../guides/looking-glass/">Looking Glass <span>routes, topology, Birdwatcher API, and security</span></a>
            <a href="../guides/mcp/overview/">MCP <span>connect an external AI client to Ze and discover its tools</span></a>
            <a href="../guides/ssh-ai-assistant/">SSH AI assistant <span>ask questions in the CLI using the model connection on your laptop</span></a>
            <a href="../developers/plugins/#run-the-python-example">Write your first plugin <span>run and modify a Python command, then explore the SDK, protocol, YANG, handlers and tests</span></a>
        </div>
    </article>
    <article class="card docs-path-card cat-meta">
        <span class="cat">Reference</span>
        <h2>Look up generated facts</h2>
        <p>Information-oriented pages generated from live data where possible.</p>
        <div class="link-list">
            <a href="../features/">Features <span>capabilities by category and maturity</span></a>
            <a href="../reference/feature-status/">Feature status <span>maturity record and recorded evidence</span></a>
            <a href="../reference/cli/">CLI reference <span>all generated commands in one place</span></a>
            <a href="../reference/configuration/">Configuration reference <span>the whole config as a searchable tree</span></a>
            <a href="../reference/command-equivalents/">Command equivalents <span>Ze syntax across Junos, IOS XR, SR OS, and VyOS</span></a>
            <a href="../reference/rfcs/">RFC status <span>implemented RFCs, partial support, and remaining gaps</span></a>
            <a href="../reference/plugins/">Plugin catalog <span>runtime plugins, dependencies, and config roots</span></a>
            <a href="../reference/glossary/">Glossary <span>routing, policy, configuration, and testing terms</span></a>
            <a href="../reference/deprecations/">Deprecated options <span>removed syntax and its replacements</span></a>
            <a href="../reference/dependencies/">Dependencies <span>direct Go packages and why they exist</span></a>
        </div>
    </article>
    <article class="card docs-path-card cat-meta">
        <span class="cat">Design</span>
        <h2>Understand the system</h2>
        <p>Explanations of architecture, comparisons, performance, labs, and deployment examples.</p>
        <div class="link-list">
            <a href="../architecture/">Architecture <span>engine, configuration, plugins, and management interfaces</span></a>
            <a href="../architecture/route-selection/">Route selection <span>how Ze picks the best path, step by step</span></a>
            <a href="../compare/">Compare <span>Ze against BIRD, FRR, GoBGP, and others</span></a>
            <a href="../performance/">Performance <span>measured BGP benchmarks and methodology</span></a>
            <a href="../architecture/vpp-deployment/">VPP deployment reference <span>startup.conf, NIC and LCP. VPP is experimental and unsupported in the first release.</span></a>
            <a href="../labs/">Labs and usage examples <span>tests with other routers and deployment examples</span></a>
            <a href="../guides/chaos-testing/">Chaos testing <span>deterministic faults, properties, replay, and shrink</span></a>
            <a href="../use-cases/route-server/">IXP route server <span>member policy, validation, and replay checks</span></a>
            <a href="../use-cases/transit-edge-rpki/">Transit edge with RPKI <span>dual transit, origin validation, and failover</span></a>
            <a href="../use-cases/flowspec-injection/">FlowSpec injection <span>authorized, atomic, and reversible route control</span></a>
        </div>
    </article>
    <article class="card docs-path-card cat-meta">
        <span class="cat">Community</span>
        <h2>Keep up and contribute</h2>
        <p>Project context for people deciding whether to try Ze or help shape it.</p>
        <div class="link-list">
            <a href="../project/why-ze/">Why Ze <span>what makes Ze different and who it is for</span></a>
            <a href="../project/roadmap/">Roadmap <span>the path to the first release</span></a>
            <a href="../project/changes/">Changes <span>what shipped, update by update</span></a>
            <a href="../blog/">Blog <span>longer notes behind the work</span></a>
            <a href="../faq/">FAQ <span>answers before you commit time</span></a>
            <a href="../contribute/">Contribute <span>code, bug reports, and interop results</span></a>
            <a href="../contribute/developer-setup/">Developer setup <span>build, test, and debug the Ze source tree</span></a>
            <a href="../contribute/rfc-implementation-guide/">RFC implementation guide <span>how a new RFC gets built and proven</span></a>
            <a href="../contribute/documentation-testing/">Documentation testing <span>keep docs honest with tested command output</span></a>
            <a href="../project/history/">Project history <span>how ExaBGP's programmable model grew into Ze</span></a>
            <a href="../contribute/testing/">Contributor testing <span>choose tests for your change and run them locally</span></a>
        </div>
    </article>
</div>
