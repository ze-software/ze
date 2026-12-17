// Design: website/AI.md -- the homepage's authored copy, as one template
// Related: home.go renders it; the data files supply the cards and the numbers.
package site

// routerLabSizeTemplate is the start card's size breakdown. The build fills
// only {terminal_bytes}, the website's own terminal assets, and {reading}, the
// text of a row before the page fills it. router-lab.js reads every
// data-router-lab-size row's size from the nightly descriptors at page load,
// rounds it up to hundredths of a megabyte, sums the displayed amounts into
// the VM image subtotal, the subtotals of what the browser downloads before
// Linux boots and of what the guest downloads after, and the total, and sizes
// the bar's segments, which follow the order of the legend.
const routerLabSizeTemplate = `<details class="router-lab-sizes" open data-terminal-bytes="{terminal_bytes}">
    <summary>Size breakdown</summary>
    <div class="router-lab-download-bar" aria-hidden="true">
        <span class="router-lab-size-kernel"></span>
        <span class="router-lab-size-filesystem"></span>
        <span class="router-lab-size-browser"></span>
        <span class="router-lab-size-ze"></span>
        <span class="router-lab-size-configs"></span>
    </div>
    <div class="router-lab-size-groups">
        <dl aria-label="Download, before Linux boots">
            <dt>Before boot, by your browser</dt><dd data-router-lab-size="before-boot">{reading}</dd>
            <dd class="router-lab-image-parts"><dl aria-label="Downloaded by your browser before Linux boots">
                <dt>VM image subtotal</dt><dd data-router-lab-size="image">{reading}</dd>
                <dd class="router-lab-image-parts"><dl aria-label="Included in the VM image">
                    <dt class="router-lab-size-key router-lab-size-kernel">Kernel + Wasm wrapper</dt><dd data-router-lab-size="kernel">{reading}</dd>
                    <dt class="router-lab-size-key router-lab-size-filesystem">Guest filesystem (gzip)</dt><dd data-router-lab-size="filesystem">{reading}</dd>
                </dl></dd>
                <dt class="router-lab-size-key router-lab-size-browser">Browser SDK + terminal</dt><dd data-router-lab-size="browser">{reading}</dd>
            </dl></dd>
        </dl>
        <dl aria-label="Download, after Linux boots, and the total">
            <dt>After boot, by the guest</dt><dd data-router-lab-size="after-boot">{reading}</dd>
            <dd class="router-lab-image-parts"><dl aria-label="Downloaded by the guest after Linux boots">
                <dt class="router-lab-size-key router-lab-size-ze">Ze arm64 archive</dt><dd data-router-lab-size="ze-archive">{reading}</dd>
                <dt class="router-lab-size-key router-lab-size-configs">Lab configurations archive</dt><dd data-router-lab-size="configs-archive">{reading}</dd>
            </dl></dd>
            <dt>Total</dt><dd data-router-lab-size="total">{reading}</dd>
        </dl>
        <div class="router-lab-unpacked"><h3>Inside the guest, unpacked</h3><dl>
            <div><dt>Ze binary</dt><dd data-router-lab-size="ze-binary">{reading}</dd></div>
            <div><dt>Base tools (BusyBox, strace, free, top)</dt><dd data-router-lab-size="base">{reading}</dd></div>
            <div><dt>Ze configurations</dt><dd data-router-lab-size="configs">{reading}</dd></div>
        </dl></div>
    </div>
</details>`

// homeTemplate is the homepage under <main>, as its author wrote it.
//
// The hero, the proof block, the why-Ze cards and the quickstart terminal are
// bespoke homepage copy: there is nothing repeated here to
// model as data, and the retired renderer held them as a literal template for
// the same reason. The placeholders are the parts that ARE data.
// home.go fills each one:
//
//	{hero_demo}                    the recorded terminal the homepage replays
//	{hero_demo_file} {hero_demo_title}
//	{hero_demo_transcript}         its file name, manifest title and transcript link
//	{router_lab_ready} {router_lab_download}  whether the terminal assets are staged, and the
//	                              download summary the page fills from the nightly descriptors
//	{router_lab_sizes}             the size breakdown, routerLabSizeTemplate
//	{router_lab_nightly_base} {router_lab_nightly_host}
//	                              the nightly site the lab loads from and the guest's mapped host name
//	{nightly_builds_url}           the published nightly builds site linked from the homepage
//	{router_lab_cpus} {router_lab_memory_mib} settings announced here and used by the launcher
//	{tour_demo_href}               the browser showcase's demonstration link
//	{web_demo_poster} {web_demo_transcript}
//	                              verified browser screenshot and transcript
//	{run_cards}                    website/data/audience.json Run entries, in order
//	{interop_scenarios}           the scenario card: tiles, peer links, one row per area, the quarter's graphs
//	{rfc_graph_all} {rfc_graph_built}
//	                              the graph under each percentage of the RFC card, empty until a build publishes the RFC history
//	{test_layers}                  the Go test, end-to-end and fuzz cards, each count over its graph of the quarter
//	{category_links}               the feature count under each category
//	{feature_overview}             every feature destination, by category
//	{blog_teaser_cards}            the three newest weekly updates
//
// The proof strip's figures are not slots: each is a {{ze:<dotted.key>}} token
// naming its key in data/site-facts.json, which home.go resolves to the marked
// value before it fills the slots.
//
// It is markup rather than a Go builder because it is prose an editor changes,
// and because shell.go already holds themeBootstrap and structuredData the same
// way.
const homeTemplate = `        <div class="site-home">
            <section class="hero" aria-labelledby="hero-title">
                <div>
                    <aside class="hero-start-panel" aria-label="Start with Ze">
                        <div class="hero-start-intro hero-grid">
                            <div class="hero-start-copy hero-copy">
                                <p class="eyebrow">Ze, an OpenNOS</p>
                                <h1 id="hero-title" class="hero-start-title">A network OS.<br /><em>A platform for immutable services.</em></h1>
                                <p class="hero-start-points" aria-label="Key capabilities">
                                    <span>Self-contained</span>
                                    <span>Extend with plugins</span>
                                    <span>Appliance option</span>
                                    <span>ExaBGP compatible</span>
                                </p>
                                <p><strong>A next-generation NOS. Fully scriptable and extensible.</strong></p>
                                <p>Your business support system (BSS) can use Ze’s APIs to configure network services and check their operational state. An AI assistant can use the Model Context Protocol (MCP) to inspect the same configuration and check whether a peer is up. You can add features with plugins written in any language and manage them through Ze’s configuration and CLI.</p>
                                <p class="hero-intro">Ze is built on a <a href="architecture/">configuration and plugin engine</a>, with <a href="reference/plugins/">pre-installed plugins</a> for <a href="guides/bgp-peering/">BGP</a>, <a href="guides/ospf/">OSPF</a>, <a href="guides/isis/">IS-IS</a>, <a href="guides/ipsec/">VPNs</a>, <a href="features/interfaces/">interfaces</a>, <a href="features/dns-resolver/">DNS</a>, <a href="reference/plugins/dhcpserver/">DHCP</a> and <a href="features/">other network functions</a>. Its single <a href="reference/configuration/">YANG-defined configuration</a> can be managed through Ze’s own <a href="features/cli-commands/">SSH server, CLI</a>, <a href="features/web-interface/">web interface</a>, <a href="features/mcp-integration/">MCP</a> and <a href="features/api-commands/">APIs</a>. You can <a href="developers/plugins/">develop your own plugins in any programming language</a> and run Ze as a <a href="guides/ubuntu-build-install/">Linux daemon</a> or an <a href="guides/appliance/">immutable OS</a>.</p>
                                <p class="hero-project-intro"><a href="project/why-ze/">Why Ze exists →</a> · Ask questions and follow development on <a href="https://discord.gg/T8s7CjPDne" target="_blank" rel="noopener">Discord</a>.</p>
                                <div class="hero-actions">
                                    <a class="button primary" href="guides/quickstart/">Try the BGP quickstart <span aria-hidden="true">→</span></a>
                                    <a class="button ghost" href="demos/terminal/">Watch the demos <span aria-hidden="true">→</span></a>
                                </div>
                                <p class="hero-status">Linux service or immutable appliance. <span>No stable release yet.</span> <a href="{nightly_builds_url}">Download nightly builds →</a></p>
                            </div>
                            <div class="hero-lab-preface">
                                <h2 id="hero-lab-title">Run Ze in your browser</h2>
                                <p id="hero-lab-preface">Start lab runs Ze1 and Ze2 as separate processes in one VM and opens Ze1’s CLI. Choose Linux shell to use the guest during startup, or follow the commands in Startup log.</p>
                            </div>
                            <div class="hero-demo" aria-labelledby="hero-lab-title" aria-describedby="hero-lab-preface" role="region">
                                <div class="router-lab-intro">
                                    <div class="router-lab-start-content">
                                        <div class="router-lab-start-actions">
                                            <button class="button primary" id="router-lab-start" type="button" data-lab-ready="{router_lab_ready}" data-nightly-base="{router_lab_nightly_base}" data-nightly-host="{router_lab_nightly_host}" data-cpus="{router_lab_cpus}" data-memory-mib="{router_lab_memory_mib}" aria-describedby="router-lab-download router-lab-vm" disabled>Start lab</button>
                                            <button class="button ghost" id="router-lab-resume" type="button" hidden>Resume lab</button>
                                        </div>
                                        <div>
                                            <p id="router-lab-download">{router_lab_download}</p>
                                            <p id="router-lab-vm">{router_lab_cpus} vCPU · {router_lab_memory_mib} MiB guest RAM</p>
                                        </div>
                                        {router_lab_sizes}
                                        <p class="router-lab-credit">Thanks to <a href="https://unkernel.dev/" target="_blank" rel="noopener">unkernel.dev</a> for the browser VM that powers this lab.</p>
                                    </div>
                                    <noscript>Enable JavaScript to start the lab.</noscript>
                                </div>
                                <div class="router-lab-console" hidden>
                                    <div class="router-lab-toolbar">
                                        <strong>Ze router lab</strong>
                                        <span id="router-lab-elapsed" hidden></span>
                                        <button id="router-lab-pause" type="button" title="Pause lab and save it in this browser" hidden><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9 5v14m6-14v14"/></svg><span class="sr-only">Pause lab</span></button>
                                        <button id="router-lab-expand" type="button" title="Expand terminal" aria-controls="router-lab-terminal" aria-expanded="false"><svg viewBox="0 0 24 24" aria-hidden="true"><path class="expand-icon" d="M9 4H4v5m11-5h5v5M4 15v5h5m11-5v5h-5"/><path class="restore-icon" d="M4 9h5V4m6 0v5h5M9 20v-5H4m16 0h-5v5"/></svg><span class="sr-only">Expand terminal</span></button>
                                        <button id="router-lab-stop" type="button" title="Stop lab"><svg viewBox="0 0 24 24" aria-hidden="true"><path class="stop-icon" d="m6 6 12 12M18 6 6 18"/><path class="restart-icon" d="M4 5v5h5M4.5 10a8 8 0 1 1 .5 6"/></svg><span class="sr-only">Stop lab</span></button>
                                    </div>
                                    <div class="router-lab-views" role="group" aria-label="Console view">
                                        <button type="button" data-console="log" aria-pressed="true" aria-controls="router-lab-terminal">Startup log</button>
                                        <button type="button" data-console="shell" aria-pressed="false" aria-controls="router-lab-terminal" disabled>Linux shell</button>
                                        <button type="button" data-console="ze1" aria-pressed="false" aria-controls="router-lab-terminal" disabled>Ze1 CLI</button>
                                        <button type="button" data-console="ze2" aria-pressed="false" aria-controls="router-lab-terminal" disabled>Ze2 CLI</button>
                                    </div>
                                    <div id="router-lab-terminal"></div>
                                    <div class="router-lab-statusbar">
                                        <strong>Lab status</strong>
                                        <p id="router-lab-status" role="status"></p>
                                    </div>
                                </div>
                                <script type="module" src="assets/router-lab.js?v=21"></script>
                            </div>
                            <div class="hero-lab-explanation">
                                <div id="hero-lab-explanation">
                                    <div class="lab-guide-tabs" role="tablist" aria-label="What to explore in the router lab">
                                        <button type="button" role="tab" id="lab-tab-network" aria-controls="lab-guide-network" aria-selected="true">IPs &amp; ports</button>
                                        <button type="button" role="tab" id="lab-tab-peers" aria-controls="lab-guide-peers" aria-selected="false" tabindex="-1">BGP session</button>
                                        <button type="button" role="tab" id="lab-tab-routes" aria-controls="lab-guide-routes" aria-selected="false" tabindex="-1">Routes</button>
                                        <button type="button" role="tab" id="lab-tab-access" aria-controls="lab-guide-access" aria-selected="false" tabindex="-1">Switch instance</button>
                                        <button type="button" role="tab" id="lab-tab-host" aria-controls="lab-guide-host" aria-selected="false" tabindex="-1">Host ports</button>
                                    </div>
                                    <div id="lab-guide-network" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-network">
                                        <p>Ze1 and Ze2 are independent Ze processes with their own configurations and routing tables. They share one Linux kernel and its loopback interface. Ze1 listens for BGP at <code>127.0.0.1:1179</code>. When Ze2 starts, it connects from <code>127.0.0.2</code>. Both are in AS 65001.</p>
                                        <table aria-label="Ze instance addresses inside the guest"><thead><tr><th scope="col">Inside the guest</th><th scope="col">Ze1</th><th scope="col">Ze2</th></tr></thead>
                                        <tbody><tr><th scope="row">BGP IP</th><td>127.0.0.1</td><td>127.0.0.2</td></tr>
                                        <tr><th scope="row">Router ID</th><td>192.0.2.1</td><td>192.0.2.2</td></tr>
                                        <tr><th scope="row">SSH</th><td>127.0.0.1:2200</td><td>127.0.0.1:2222</td></tr>
                                        <tr><th scope="row">HTTPS</th><td>127.0.0.1:8443</td><td>Off</td></tr></tbody></table>
                                    </div>
                                    <div id="lab-guide-peers" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-peers" hidden>
                                        <ol><li>At Ze1’s <code>ze&gt;</code> prompt, enter <code>show bgp</code>.</li>
                                        <li>Find <code>Ze2</code>. The <code>state</code> field reads <code>established</code> once the two peers have negotiated the session. The uptime shows how long it has been up.</li>
                                        <li>Run <code>show bgp peer | limit peer 127.0.0.2</code> to inspect the session timers and BGP messages exchanged with Ze2.</li></ol>
                                    </div>
                                    <div id="lab-guide-routes" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-routes" hidden>
                                        <ol><li>On Ze1, run <code>show bgp rib | received</code>. Find <code>198.51.100.0/24</code> from peer <code>127.0.0.2</code>.</li>
                                        <li>Run <code>show bgp rib | advertised</code> to look in the other direction. Ze1 announces <code>192.0.2.0/24</code> to Ze2.</li>
                                        <li>To verify delivery, select Ze2 CLI. Run <code>show bgp rib | received</code> there and find <code>192.0.2.0/24</code>.</li></ol>
                                    </div>
                                    <div id="lab-guide-access" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-access" hidden>
                                        <ol><li>Choose Ze1 CLI or Ze2 CLI above the terminal to switch routers. Each keeps its session and scrollback. Choose Linux shell for guest commands.</li>
                                        <li>You can also open Ze2 from the Linux shell with this command.
                                            <pre><code>ZE_SSH_PASSWORD=lab ze cli --remote 127.0.0.1:2222 --user lab</code></pre>
                                        </li>
                                        <li>From that SSH session, type <code>exit</code> to return to the Linux shell. Exiting a CLI opened from the selector closes that session. Select it again to reconnect.</li></ol>
                                    </div>
                                    <div id="lab-guide-host" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-host" hidden>
                                        <p>The host is the computer running your browser. Its <code>127.0.0.1</code> and the VM’s <code>127.0.0.1</code> belong to separate TCP stacks. The in-page terminal runs inside the VM and works without a helper.</p>
                                        <ol><li>After startup, pair the Python helper below. Choose the two SSH ports it will open on your computer’s loopback interface. The defaults are <code>2200</code> for Ze1 and <code>2222</code> for Ze2.</li>
                                        <li>With the defaults, run <code>ssh -p 2200 lab@127.0.0.1</code> on your computer. Your SSH client connects to Python on the host. Python tells the paired browser tab which port you opened.</li>
                                        <li>The homepage calls <code>vm.connect(2200)</code>. Unkernel opens a second TCP connection inside Linux, to Ze1 on guest port <code>2200</code>. The helper and browser pass bytes both ways. Ze1 handles the SSH login.</li></ol>
                                        <p>The second SSH port reaches Ze2 the same way. Port <code>8443</code> carries HTTPS to Ze1. The pairing helper uses port <code>8921</code>. All four host listeners stay on your computer; the website server only supplies the demo files.</p>
                                        <details id="router-lab-ports" hidden>
                                            <summary>Pair the local ports</summary>
                                            <p>On the computer running this browser, <a href="assets/ze-lab-ports.py" download>download the Python 3 helper</a> and run this command in its download directory.</p>
                                            <code data-helper-command>python3 ze-lab-ports.py</code>
                                            <div class="lab-host-port-fields">
                                                <label>Host SSH port for Ze1 <input data-ze1-port type="number" min="1" max="65535" value="2200" required /></label>
                                                <label>Host SSH port for Ze2 <input data-ze2-port type="number" min="1" max="65535" value="2222" required /></label>
                                            </div>
                                            <p>Enter the token the helper prints. Keep this tab and the Python helper running while using the ports.</p>
                                            <label>Pairing token <input data-token type="password" autocomplete="off" spellcheck="false" /></label>
                                            <button type="button" data-pair>Connect local ports</button>
                                            <p data-port-status role="status"></p>
                                            <div data-port-links hidden>
                                                <p>From a terminal on this computer, connect with either command.</p>
                                                <dl class="lab-ssh-commands">
                                                    <dt>Ze1</dt><dd><code data-ze1-ssh></code></dd>
                                                    <dt>Ze2</dt><dd><code data-ze2-ssh></code></dd>
                                                </dl>
                                                <p><a href="https://127.0.0.1:8443/" target="_blank" rel="noopener noreferrer">Open Ze1’s web UI</a>. The lab username and password are both <code>lab</code>.</p>
                                                <p>Each fresh lab generates its own HTTPS certificate and SSH host key. Your browser and SSH client may ask you to confirm them.</p>
                                            </div>
                                        </details>
                                    </div>
                                </div>
                            </div>
                        </div>
                        <div class="hero-action-row">
                            <div class="hero-release-callout">
                                <div class="hero-release-details">
                                    <a
                                        class="hero-release-speaker"
                                        href="zeledon/"
                                        aria-label="Meet Zeledon, the Ze mascot"
                                    >
                                        <img
                                            class="hero-mascot"
                                            src="assets/zeledon.svg"
                                            alt="Zeledon, the Ze bird mascot"
                                            width="134"
                                            height="134"
                                        />
                                    </a>
                                    <p>
                                        <strong class="hero-release-title">Planned release</strong>
                                        <span>Initial version</span><br /><span>December 2026</span>
                                    </p>
                                </div>
                            </div>
                            <div class="hero-project-metrics" aria-label="Project size and scope">
                                <div class="hero-metrics-grid">
                                    <a class="hero-project-metric" href="project/activity/">
                                        <strong>{{ze:repo.go_source_lines_display}}</strong>
                                        <span>lines of Go source code</span>
                                    </a>
                                    <a class="hero-project-metric" href="project/activity/">
                                        <strong>{{ze:repo.go_test_lines_display}}</strong>
                                        <span>lines of Go test code</span>
                                    </a>
                                    <a class="hero-project-metric" href="project/activity/">
                                        <strong>{{ze:repo.go_vendor_lines_display}}</strong>
                                        <span>lines of third-party Go code</span>
                                    </a>
                                </div>
                            </div>
                        </div>
                        <div class="hero-outcome-links" aria-label="Ze product map">
                            <a href="architecture/">Core shared by all protocols</a>
                            <a href="reference/configuration/">Configuration models in YANG</a>
                            <a href="features/#routing">BGP, interfaces, FIB</a>
                            <a href="features/cli-commands/">CLI, SSH, web, API, MCP</a>
                            <a href="reference/plugins/">Compiled or external plugins</a>
                            <a href="license/">AGPLv3 source</a>
                        </div>
                    </aside>
                </div>
            </section>

            <section id="reasons-to-choose-ze" class="cards usp-grid reveal" aria-label="Reasons to choose Ze">
                <article class="card usp-card cat-automate">
                    <span class="cat">ExaBGP</span>
                    <h3><a href="features/exabgp-compatibility/">ExaBGP on steroids</a></h3>
                    <p>
                        Used as a controller, Ze behaves like ExaBGP: your scripts run
                        unchanged and the host's routing table is left alone. Its native
                        API offers much more: a program written in any language can
                        filter each route (accept, reject or rewrite it), add its own
                        commands and YANG configuration, and report problems through
                        <code>ze doctor</code>.
                    </p>
                </article>
                <article class="card usp-card cat-operate">
                    <span class="cat">Peering</span>
                    <h3><a href="guides/irr-filtering/">Made for operators</a></h3>
                    <p>
                        Give Ze a peer's ASN and it finds the AS-SET in PeeringDB,
                        builds the IRR prefix filter and keeps it up to date, so no
                        bgpq4 job is needed. RPKI validation and a looking glass with a
                        Birdwatcher-compatible API are built in, and the CLI completes
                        every command and explains what is wrong.
                    </p>
                </article>
                <article class="card usp-card cat-routing">
                    <span class="cat">Deployment</span>
                    <h3><a href="guides/ze-install/">Run it the way you want</a></h3>
                    <p>
                        One binary, four ways to run it: a daemon on the Linux host you
                        already have, a dedicated appliance image for a VM or mini PC,
                        a Docker container, or a node in a containerlab topology. The
                        configuration and the commands stay the same.
                    </p>
                </article>
                <article class="card usp-card cat-platform">
                    <span class="cat">AI</span>
                    <h3><a href="guides/ai-agent/">Made for AI assistants</a></h3>
                    <p>
                        Connect an assistant to Ze's MCP server and describe the
                        symptom. It runs <code>ze doctor</code>, reads peer, route
                        and interface state from the live daemon, and explains the
                        cause, using a reference built from that binary.
                    </p>
                </article>
            </section>

            {release_progress}
            <section id="try" class="home-section-panel home-section-panel-try" aria-labelledby="try-title">
                <div class="section-head reveal cat-meta">
                    <h2 id="try-title">Getting started with Ze.</h2>
                    <p>Run the <a href="guides/quickstart/">two-peer BGP quickstart</a> by hand, or ask Claude Code or Codex to run it with Ze’s bundled skill. Both paths start on a Linux lab host with Go and Git.</p>
                </div>
                <div class="terminal-panel reveal">
                    <div class="terminal" aria-label="Quick start commands">
                        <div class="terminal-dots">
                            <span></span><span></span><span></span>
                            <h3 class="terminal-title">By hand</h3>
                        </div>
                        <div class="terminal-body">
                            <pre><code><span class="term-comment"># build from source</span>
<span class="term-prompt">$</span> <span class="term-cmd">git clone</span> https://github.com/ze-software/ze.git
<span class="term-prompt">$</span> <span class="term-cmd">cd</span> ze &amp;&amp; ./ze version

<span class="term-comment"># copy the supplied local lab configuration</span>
<span class="term-prompt">$</span> mkdir -p lab/r1 lab/r2
<span class="term-prompt">$</span> cp examples/quickstart/r1.conf lab/r1/ze.conf
<span class="term-prompt">$</span> cp examples/quickstart/r2.conf lab/r2/ze.conf

<span class="term-comment"># one peer in each terminal</span>
<span class="term-prompt">$</span> ./ze <span class="term-cmd">start</span> lab/r1/ze.conf
<span class="term-prompt">$</span> ./ze <span class="term-cmd">start</span> lab/r2/ze.conf

<span class="term-comment"># inspect received routes from a third terminal</span>
<span class="term-prompt">$</span> ZE_SSH_PASSWORD=lab ./ze <span class="term-cmd">cli</span> --remote 127.0.0.1:2221 --user lab -c "show bgp rib | received"</code></pre>
                        </div>
                    </div>
                    <div class="terminal" aria-label="AI setup and lab prompt">
                        <div class="terminal-dots">
                            <span></span><span></span><span></span>
                            <h3 class="terminal-title">With AI</h3>
                        </div>
                        <div class="terminal-body">
                            <pre><code><span class="term-comment"># build from source</span>
<span class="term-prompt">$</span> <span class="term-cmd">git clone</span> https://github.com/ze-software/ze.git
<span class="term-prompt">$</span> <span class="term-cmd">cd</span> ze &amp;&amp; ./ze version

<span class="term-comment"># make ze available to your agent</span>
<span class="term-prompt">$</span> export PATH="$PWD:$PATH"
<span class="term-prompt">$</span> ze <span class="term-cmd">create agent skill</span>
<span class="term-prompt">$</span> ze <span class="term-cmd">show agent skill</span>

<span class="term-comment"># start Claude Code or Codex from this shell</span>
<span class="term-comment"># in Codex, trust Ze's hook with /hooks</span></code></pre>
                        </div>
                        <div class="terminal-dots">
                            <span class="terminal-title">Then ask your agent</span>
                        </div>
                        <div class="terminal-body">
                            <pre><code>Use the ze skill and docs/guide/quickstart.md
to run the local two-peer lab.

Validate both configurations, start both peers,
and verify that the session is established.
Check that r1 receives 198.51.100.0/24 and
r2 receives 192.0.2.0/24. Show me the results.

Stop only the lab processes you started.
Keep the logs if a check fails.</code></pre>
                        </div>
                    </div>
                </div>
            </section>

            <section class="home-section-panel home-section-panel-run index4-try" aria-labelledby="run-title">
                <div class="section-head reveal cat-platform">
                    <h2 id="run-title">Choose how to try Ze.</h2>
                    <p>
                        Run Ze on Linux, in Docker or as an appliance, and use
                        containerlab to explore a test network. Linux and Docker
                        are also options for replacing an existing ExaBGP setup.
                    </p>
                </div>
                <div class="build-size">
                    <p>Ze runs BGP with BMP, OSPF (v2 and v3), IS-IS, MPLS with LDP and RSVP-TE, BFD and VRRP. It manages the Linux interfaces and the forwarding table.</p>
                    <p>For network services, Ze provides DHCP, DNS and NTP. It also handles IPsec with IKEv2 and subscriber access over L2TP and PPPoE with RADIUS.</p>
                    <p>For route policy, you can build IRR filters from PeeringDB or write a program in any language to decide what happens to a route.</p>
                    <p><strong id="build-size-title">Build Ze to fit your needs.</strong> Choose which optional subsystems to include at compile time, from a focused service to a full network OS. Subsystems you leave out are excluded from the binary.</p>
                </div>
                <div class="index4-choice-grid reveal">
{run_cards}
                </div>
                <div class="index4-other-paths">
                    <strong>Other ways to evaluate</strong>
                    <a href="{nightly_builds_url}">Download nightly builds</a>
                    <a href="guides/quickstart/">Two-peer quickstart</a>
                    <a href="guides/netlab/">netlab and containerlab</a>
                    <a href="labs/netlab/">Explore a supplied topology</a>
                    <a href="labs/bgp-interop/">BGP interoperability labs</a>
                    <a href="guides/ai-agent/">Test with an AI agent</a>
                    <a href="reference/cli/">Explore the CLI</a>
                    <a href="guides/public-looking-glass/">Publish a looking glass</a>
                    <a href="guides/ze-install/#choose-a-deployment-path">Compare all deployment paths →</a>
                </div>
                <p class="index4-try-note">The quickstart builds from source and needs Go and Git. It checks the BGP control plane; receiving routes does not establish forwarding connectivity. For a live topology that also checks kernel routes and traffic, use the netlab guide.</p>
            </section>

            <section id="why-ze" class="home-section-panel home-section-panel-management" aria-labelledby="management-title">
                <article class="why-lead">
                    <div class="why-lead-copy">
                        <h2 id="management-title">Manage Ze the way you manage a router.</h2>
                        <p>On Linux, routing, filtering and management usually come from separate tools. Ze brings them together in one program with one configuration.</p>
                        <p>
                            Ze runs its own SSH server, with its own CLI and configuration
                            editor, so you connect to Ze itself and never to a Linux shell.
                            Off the local machine, every API is served only over TLS, so the
                            router can be managed across the network safely. The web
                            interface, REST, gRPC, gNMI and MCP all work on that same
                            YANG-modeled configuration, so a change made in one is seen in all
                            the others.
                        </p>
                        <div class="interface-map" aria-label="Ze’s own SSH server, CLI, web interface, APIs and MCP connect to its YANG-modeled configuration">
                            <div><span>Ze SSH + CLI</span><span>Web</span><span>APIs + MCP</span></div>
                            <div class="map-stem" aria-hidden="true">↓</div>
                            <strong>YANG-modeled configuration</strong>
                            <small>Routing · Interfaces · Network services</small>
                        </div>
                        <nav class="why-lead-links" aria-label="Management guides and demos">
                            <a href="features/web-interface/">See the browser workflow →</a>
                            <a href="features/cli-commands/">Explore CLI interaction →</a>
                            <a href="labs/looking-glass-graph/">Try the looking glass replay →</a>
                            <a href="features/looking-glass/">Explore the looking glass →</a>
                            <a href="{tour_demo_href}">Watch the web configuration demo →</a>
                            <a href="{web_demo_transcript}">Web configuration transcript →</a>
                            <a href="features/bgp-configuration/">Explore BGP configuration →</a>
                            <a href="{hero_demo_transcript}">Ze at work transcript →</a>
                            <a href="{management_demo_transcript}">SSH walkthrough transcript →</a>
                            <a href="{management_demo_guide}">SSH recording and quickstart →</a>
                            <a href="demos/terminal/">Watch the other demos →</a>
                        </nav>
                    </div>
                    <div class="why-demo">
                        <h3 id="connection-to-configuration">From connection to configuration</h3>
                        <div class="showcase" data-product-showcase>
                            <div class="product-panels">
                                <figure class="screen product-screen" id="product-terminal" data-product-panel>
                                    <div class="screen-toolbar">
                                        <strong>Ze / <span>{hero_demo_file}</span></strong><a href="{hero_demo_transcript}">Read transcript</a>
                                        <strong id="hero-demo-title">{hero_demo_title}</strong>
                                    </div>
                                    <div class="screen-media" data-cast-poster="32">{hero_demo}</div>
                                    <figcaption class="screen-description">
                                        <p>Watch ExaBGP migration, inspect BGP peers, then configure, diagnose and repair services without restarting Ze. The transcript includes the commands and their output.</p>
                                        <p class="capture-caption">Enlarged preview from the recording. Play shows the full terminal. Use full screen for a closer look.</p>
                                    </figcaption>
                                </figure>
                                <figure class="screen product-screen" id="ssh-walkthrough" data-product-panel>
                                    <div class="screen-toolbar">
                                        <strong>Ze / SSH editor</strong>
                                        <p class="screen-preface">Change a setting through Ze’s SSH editor, review the diff, commit it and check the result.</p>
                                        <ol class="why-demo-steps" aria-label="SSH walkthrough steps"><li>Connect</li><li>Edit</li><li>Review</li><li>Commit</li></ol>
                                    </div>
                                    <div class="screen-media" data-cast-start="{management_demo_start}">{management_demo}</div>
                                    <figcaption class="screen-description">
                                        <p>Playback starts at the SSH introduction ({management_demo_start}) in the full recorded session. Use full screen for a closer look.</p>
                                        <a href="{management_demo_guide}">Full recording and quickstart →</a>
                                    </figcaption>
                                </figure>
                                <figure class="screen product-screen" id="product-routes" data-product-panel>
                                    <div class="screen-toolbar"><strong>Ze / Looking glass<br /><small>LINX talk, June 2026</small></strong><a href="assets/product-routes.webp" target="_blank" rel="noopener">Open full size ↗</a></div>
                                    <a href="assets/product-routes.webp" target="_blank" rel="noopener"><img src="assets/product-routes.webp" alt="Ze looking glass with prefix, AS path and community filters, a route graph and route table" width="2820" height="1848" loading="lazy" /></a>
                                </figure>
                                <figure class="screen product-screen" id="product-web" data-product-panel>
                                    <div class="screen-toolbar"><strong>Ze / Web configuration<br /><small>Local Ze lab, after the hostname commit</small></strong><a href="{web_demo_poster}" target="_blank" rel="noopener">Open full size ↗</a></div>
                                    <a href="{web_demo_poster}" target="_blank" rel="noopener"><img src="{web_demo_poster}" alt="Ze web configuration showing the system identity form with the committed hostname edge-demo" width="1680" height="1008" loading="lazy" /></a>
                                </figure>
                                <figure class="screen product-screen" id="product-editor" data-product-panel>
                                    <div class="screen-toolbar"><strong>Ze / CLI configuration editor<br /><small>Local Ze lab, 23 October 2026 · Pending edit</small></strong><a href="assets/product-editor.webp" target="_blank" rel="noopener">Open full size ↗</a></div>
                                    <a href="assets/product-editor.webp" target="_blank" rel="noopener"><img src="assets/product-editor.webp" alt="Ze configuration editor showing a transit peer, a pending remote ASN edit and contextual connection completions" width="1440" height="852" loading="lazy" /></a>
                                </figure>
                                <figure class="screen product-screen" id="product-dashboard" data-product-panel>
                                    <div class="screen-toolbar"><strong>Ze / CLI dashboard<br /><small>Frame from the Ze terminal recording</small></strong><a href="assets/product-dashboard.webp" target="_blank" rel="noopener">Open full size ↗</a></div>
                                    <a href="assets/product-dashboard.webp" target="_blank" rel="noopener"><img src="assets/product-dashboard.webp" alt="Ze terminal dashboard showing three established BGP peers, uptime and message counters" width="1384" height="811" loading="lazy" /></a>
                                </figure>
                            </div>
                            <div class="screen-tabs" role="group" aria-labelledby="connection-to-configuration" hidden>
                                <button type="button" data-product-target="product-terminal" aria-controls="product-terminal" aria-pressed="true" title="Watch Ze at work">Ze demo</button>
                                <button type="button" data-product-target="ssh-walkthrough" aria-controls="ssh-walkthrough" aria-pressed="false" title="SSH walkthrough">SSH</button>
                                <button type="button" data-product-target="product-routes" aria-controls="product-routes" aria-pressed="false" title="Inspect routes">Routes</button>
                                <button type="button" data-product-target="product-web" aria-controls="product-web" aria-pressed="false" title="Web configuration">Web</button>
                                <button type="button" data-product-target="product-editor" aria-controls="product-editor" aria-pressed="false">CLI editor</button>
                                <button type="button" data-product-target="product-dashboard" aria-controls="product-dashboard" aria-pressed="false" title="Monitor peers">Peers</button>
                            </div>
                        </div>
                    </div>
                </article>
            </section>

            <section id="proof" class="home-proof-block index4-evidence reveal" aria-labelledby="proof-title">
                <div class="index4-evidence-heading">
                    <div><span class="index4-kicker">Evidence for your decision</span><h2 id="proof-title">Tests that catch bugs</h2></div>
                    <p>Go tests, complete operator scenarios, generated inputs and exchanges with other implementations
                        cover different kinds of failure. These figures show the inventory and the evidence behind it.</p>
                </div>
                <div class="index4-role-path">
                    <div><span class="index4-badge">By use case</span><h3>Start with the role you have in mind.</h3>
                        <p>Inspect the requirements and remaining gaps for your network role, alongside the feature maturity information.</p></div>
                    <div class="index4-role-actions"><a class="button" href="quality/rfc-compliance/profiles/">See completion by use case →</a>
                        <a href="compare/">Compare with BIRD, FRR and VyOS</a><a href="performance/">BGP benchmarks</a><a href="quality/">How Ze is tested</a><a href="#why-ze">Watch the configuration demo</a></div>
                </div>
                <article class="index4-rfc-panel" aria-labelledby="index4-rfc-title">
                    <h3 id="index4-rfc-title">Testing Ze against network standards</h3>
                    <p class="rfc-intro">Protocol standards called RFCs use <strong>MUST</strong> to say what an implementation is required to do. These figures show how many mandatory RFC requirements our tests verify.</p>
                    <div class="rfc-card">
                        <div class="rfc-top">
                            <section class="rfc-share" aria-labelledby="rfc-shipped">
                                <h4 id="rfc-shipped">Requirements for features Ze ships</h4>
                                <p class="rfc-measure"><strong class="release-big">{{ze:rfc.proven_built_percent}}<span class="index4-percent">%</span></strong>
                                    <span>{{ze:rfc.proven_display}} of {{ze:rfc.must_built_display}} verified by tests</span></p>
                                {rfc_graph_built}{rfc_bar_built}
                            </section>
                            <section class="rfc-share" aria-labelledby="rfc-all">
                                <h4 id="rfc-all">All RFC requirements that apply to Ze</h4>
                                <p class="rfc-measure"><strong class="release-big">{{ze:rfc.proven_percent}}<span class="index4-percent">%</span></strong>
                                    <span>{{ze:rfc.proven_display}} of {{ze:rfc.must_kept_display}} verified by tests</span></p>
                                {rfc_graph_all}{rfc_bar_all}
                            </section>
                        </div>
                        <p class="rfc-scope">The larger total includes {{ze:rfc.must_not_built_display}} requirements for features Ze has yet to build. We will test those requirements when Ze implements the features.</p>
                        <nav class="rfc-links" aria-label="RFC test evidence">
                            <a class="rfc-report" href="{{ze:rfc.report_url}}" data-ze-stat-href="rfc.report_url">See requirements and test results <span aria-hidden="true">→</span></a>
                            <a href="quality/rfc-map/">Explore the RFC coverage map</a>
                        </nav>
                        <p class="rfc-report-scope">The report lists the evidence and gaps for each of the {{ze:rfc.implemented_display}} RFCs covered here.{rfc_review_note}</p>
                        <div class="rfc-methods">
                            <details><summary>Our testing goal</summary>
                                <p>We aim to test every applicable mandatory requirement wherever testing is possible. Each test names the requirement it checks. When we write or change the test, we deliberately break the behavior it checks and confirm that the test fails.</p>
                                <p>We follow the requirements as later RFCs update or replace them. The {{ze:rfc.proven_percent}}% figure tracks progress towards that goal across all applicable requirements. The test results show the evidence for each requirement and where coverage is missing.</p>
                            </details>
                            <details><summary>How the percentages have changed</summary>
                                <p>A percentage can change even when the software stays the same. For example, removing requirements from the total changes the percentage that our tests cover.</p>
                                <p><strong>Until 31 October 2026,</strong> a requirement counted as proven if it had a passing test. The total covered all mandatory requirements, including annotated ones, and excluded summary rows. We now also check that the test fails when the behavior breaks.</p>
                                <p><strong>On 13 November,</strong> we began counting requirements met by Linux or a linked library when a test verifies that behavior for Ze. We also introduced the percentage for features Ze ships.</p>
                                <p><strong>On 23 November, we changed which rules count.</strong></p>
                                <ul>
                                    <li><strong>Updated rules.</strong> Sometimes a newer RFC replaces an older rule. If Ze implements the newer RFC and our test verifies the replacement, we count the old rule as covered too.</li>
                                    <li><strong>Rules for people.</strong> Some rules tell network operators how to set up their networks. A test of Ze cannot tell us whether an operator followed those instructions, so we removed them from the total.</li>
                                    <li><strong>Draft proposals.</strong> The total used to include 91 requirements from seven proposals called Internet-Drafts. We now count those separately because the proposals have yet to become published RFCs.</li>
                                </ul>
                                <p><a href="quality/rfc-compliance/#how-compliance-is-calculated">Read the full counting rules and history</a></p>
                            </details>
                        </div>
                    </div>
                </article>
                <section class="index4-scenario-panel" aria-labelledby="index4-scenario-title">
                    <div class="index4-scenario-heading"><div><span class="index4-kicker">The scenarios behind the figure</span><h3 id="index4-scenario-title">Where the scenarios are defined.</h3></div>
                        <a href="labs/bgp-interop/">Explore the BGP lab →</a></div>
                    {interop_scenarios}
                </section>
                {test_layers}
                <p class="index4-development-note">Ze is written with AI agents working under a quality process based on ISO management systems.
                    <a href="project/ai-development/">How Ze is developed with AI</a> explains the process.</p>
                <div class="interop-strip" id="interop-targets" aria-label="Implementations Ze is tested against">
                    <span class="interop-strip-label concept-evidence">Tested against</span>
                    <div class="interop-groups">
                        <span class="interop-group"><b>BGP</b>
                            <a class="concept-software" href="labs/bgp-interop/">FRR</a>
                            <a class="concept-software" href="labs/bgp-interop/">BIRD</a>
                            <a class="concept-software" href="labs/bgp-interop/">GoBGP</a>
                        </span>
                        <span class="interop-group"><b>Process API</b>
                            <a class="concept-software" href="features/exabgp-compatibility/">ExaBGP</a>
                        </span>
                        <span class="interop-group"><b>RTR / BMP</b>
                            <a class="concept-software" href="architecture/testing/interop/#tested-daemons">StayRTR</a>
                            <a class="concept-software" href="architecture/testing/interop/#tested-daemons">pmacct</a>
                        </span>
                        <span class="interop-group"><b>RSVP-TE</b>
                            <a class="concept-software" href="architecture/testing/interop/#the-freerouter-rsvp-te-suite">freeRtr</a>
                        </span>
                        <span class="interop-group"><b>VPN</b>
                            <a class="concept-software" href="labs/ipsec-interop/">strongSwan</a>
                            <a class="concept-software" href="use-cases/site-to-site-vpn/#lab-evidence">Linux WireGuard</a>
                        </span>
                        <span class="interop-group"><b>PPPoE / PPP</b>
                            <a class="concept-software" href="labs/pppoe-interop/">accel-ppp</a>
                            <a class="concept-software" href="labs/pppoe-interop/">pppd</a>
                        </span>
                        <span class="interop-group"><b>L2TP</b>
                            <a class="concept-software" href="labs/l2tp-interop/">xl2tpd</a>
                            <a class="concept-software" href="labs/l2tp-interop/">kl2tpd</a>
                        </span>
                        <span class="interop-group"><b>RADIUS / TACACS+</b>
                            <a class="concept-software" href="architecture/testing/interop/#the-freeradius-admin-login-suite">FreeRADIUS</a>
                            <a class="concept-software" href="guides/tacacs/#authentication-flow">tac_plus-ng</a>
                        </span>
                        <span class="interop-group"><b>VRRP</b>
                            <a class="concept-software" href="use-cases/igp-edge/">keepalived</a>
                        </span>
                        <span class="interop-group"><b>DNS / DHCP</b>
                            <a class="concept-software" href="architecture/testing/interop/#live-interop-tests-testinterop">dnsmasq</a>
                            <a class="concept-software" href="architecture/testing/interop/#live-interop-tests-testinterop">Kea</a>
                            <a class="concept-software" href="architecture/testing/interop/#tested-daemons">Knot DNS</a>
                            <a class="concept-software" href="architecture/testing/interop/#tested-daemons">Unbound</a>
                            <a class="concept-software" href="architecture/testing/interop/#tested-daemons">dhcpcd</a>
                        </span>
                        <span class="interop-group"><b>TFTP</b>
                            <a class="concept-software" href="architecture/testing/interop/#zes-tftp-server-against-tftp-hpa-and-curl-options">tftp-hpa</a>
                            <a class="concept-software" href="architecture/testing/interop/#zes-tftp-server-against-tftp-hpa-and-curl-options">curl</a>
                        </span>
                        <span class="interop-group"><b>Flow export</b>
                            <a class="concept-software" href="architecture/testing/interop/#a-package-tests-own-server-container-labtest">nfdump (nfcapd)</a>
                            <a class="concept-software" href="architecture/testing/interop/#a-package-tests-own-server-container-labtest">sflowtool</a>
                        </span>
                        <span class="interop-group"><b>NTP</b>
                            <a class="concept-software" href="architecture/testing/interop/#a-package-tests-own-server-container-labtest">chrony</a>
                        </span>
                        <span class="interop-group"><b>gNMI</b>
                            <a class="concept-software" href="architecture/testing/interop/#a-package-tests-own-server-container-labtest">gnmic</a>
                        </span>
                    </div>
                </div>
                <div class="interop-strip" id="bgp-benchmarks" aria-label="BGP benchmark peers">
                    <span class="interop-strip-label concept-evidence">BGP benchmarks</span>
                    <div class="interop-groups">
                        <span class="interop-group"><b>Other routers compared</b>
                            <a class="concept-software" href="performance/">BIRD</a>
                            <a class="concept-software" href="performance/">FRR</a>
                            <a class="concept-software" href="performance/">GoBGP</a>
                            <a class="concept-software" href="performance/">freeRtr</a>
                            <a class="concept-software" href="performance/">OpenBGPD</a>
                            <a class="concept-software" href="performance/">RustyBGP</a>
                            <a class="concept-software" href="performance/">rustbgpd</a>
                        </span>
                    </div>
                </div>
            </section>

            <section id="features-summary" class="home-section-panel home-section-panel-map" aria-labelledby="core-title">
                <div class="section-head reveal">
                    <h2 id="core-title">Capabilities and current limitations.</h2>
                    <div class="reference-intro">
                        <p>Feature pages explain behavior and limits. The <a href="reference/feature-status/">maturity record</a> separates available code from the evidence still needed before a feature can be recommended for production.</p>
                    </div>
                </div>
                <div class="reference-grid reveal">
                    <a class="card reference-card cat-platform" href="reference/configuration/">
                        <span class="cat">Configuration</span>
                        <strong class="reference-card-title">The YANG tree</strong>
                        <span class="reference-card-description">Settings for the documented build, including plugins →</span>
                    </a>
                    <a class="card reference-card cat-operate" href="reference/cli/">
                        <span class="cat">Commands</span>
                        <strong class="reference-card-title">{{ze:cli_commands}} CLI commands</strong>
                        <span class="reference-card-description">Syntax, arguments and pipe operators →</span>
                    </a>
                    <a class="card reference-card cat-automate" href="reference/plugins/">
                        <span class="cat">Plugins</span>
                        <strong class="reference-card-title">{{ze:plugin_registrations}} registered plugins</strong>
                        <span class="reference-card-description">Purpose, dependencies, configuration roots and source →</span>
                    </a>
                </div>
                <p class="reference-generation-note">The configuration and command references come from the definitions used by Ze itself. When those definitions change, the next website build updates the reference, including settings supplied by plugins.</p>
                <h3 class="feature-directory-title">Explore features by category</h3>
                <div class="legend reveal" role="group" aria-label="Browse features by category">
{category_links}
                </div>
                <div class="capability-grid">
{feature_overview}
                    <aside class="capability capability-guide">
                        <div class="capability-guide-card">
                            <span class="cat">Find the right page</span>
                            <h3>Keep the reference close.</h3>
                            <p>The documentation index groups guides by the job you want to do. The feature catalog includes maturity filters.</p>
                            <a href="docs/">Open documentation →</a>
                            <a href="features/">Browse the feature catalog →</a>
                        </div>
                    </aside>
                </div>
            </section>

            <section class="home-section-panel home-section-panel-momentum" aria-labelledby="blog-teaser-title">
                <div class="section-head reveal">
                    <h2 id="blog-teaser-title">Recent development updates.</h2>
                    <p>
                        The update reports describe changes recorded in git
                        and shared in Discord's <code>ze-news</code> channel.
                    </p>
                </div>
                <div class="cards reveal">
{blog_teaser_cards}
                </div>
                <div class="link-list reveal">
                    <a href="project/changes/">See all updates</a>
                    <a href="blog/">Read the engineering blog</a>
                    <a href="project/roadmap/">View the release roadmap</a>
                </div>
            </section>

        </div>
`
