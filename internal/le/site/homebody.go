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
//	{binary_size}                  the compiled code the binary map draws, in megabytes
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
            <header class="home-opening">
                <div class="opening-sky" aria-hidden="true">
                    <svg viewBox="0 0 1600 540" preserveAspectRatio="none" focusable="false">
                        <defs>
                            <linearGradient id="ze-spectrum" x1="0" x2="1" y1="0" y2="0">
                                <stop stop-color="#4272ff"/>
                                <stop offset=".28" stop-color="#4abfff"/>
                                <stop offset=".55" stop-color="#b9f7ff"/>
                                <stop offset=".8" stop-color="#42e9d6"/>
                                <stop offset="1" stop-color="#1588fa"/>
                            </linearGradient>
                            <linearGradient id="ze-depth" x1="0" x2="0" y1="0" y2="1">
                                <stop stop-color="#399ef9" stop-opacity=".55"/>
                                <stop offset=".17" stop-color="#276fd6" stop-opacity=".25"/>
                                <stop offset=".65" stop-color="#133372" stop-opacity=".05"/>
                                <stop offset="1" stop-color="#10275c" stop-opacity="0"/>
                            </linearGradient>
                            <radialGradient id="ze-beacon">
                                <stop stop-color="#fff"/>
                                <stop offset=".12" stop-color="#a2faff" stop-opacity=".95"/>
                                <stop offset=".34" stop-color="#43cdff" stop-opacity=".46"/>
                                <stop offset="1" stop-color="#1094ff" stop-opacity="0"/>
                            </radialGradient>
                            <pattern id="ze-mesh" width="9" height="9" patternUnits="userSpaceOnUse">
                                <circle cx="2" cy="2" r="1.2" fill="#8fd9ff"/>
                            </pattern>
                            <path id="ze-horizon" d="M-20 512Q800 74 1620 512"/>
                            <clipPath id="ze-world"><path d="M-20 512Q800 74 1620 512V540H-20Z"/></clipPath>
                            <g id="ze-node">
                                <circle r="29" fill="url(#ze-beacon)"/>
                                <circle r="8" fill="none" stroke="#81e9ff" opacity=".65"/>
                                <circle r="3.6" fill="#fff"/>
                            </g>
                            <g id="ze-meridians" fill="none">
                                <path d="M764 283Q752 412 731 552M715 285Q672 439 624 552M646 286Q566 413 484 552M561 305Q437 422 336 552M461 316Q296 408 180 552M338 350Q159 419 17 552M215 395Q91 440-10 495"/>
                            </g>
                            <g id="ze-paths" fill="none" stroke-linecap="round">
                                <path pathLength="100" d="M-60 160Q100 106 374 378"/>
                                <path pathLength="100" d="M106 479Q304 115 625 321"/>
                                <path pathLength="100" d="M374 378Q740 170 1182 357"/>
                                <path pathLength="100" d="M625 321Q1074 227 1490 471"/>
                                <path pathLength="100" d="M1027 326Q1340 40 1490 471"/>
                                <path pathLength="100" d="M1182 357Q1433 64 1670 99"/>
                            </g>
                            <g id="ze-orbits" fill="none" stroke-linecap="round">
                                <path pathLength="100" d="M106 479Q-24 305 62 84T388-186Q726-278 1027 326"/>
                                <path pathLength="100" d="M-32 254Q175-76 388-186T1028-342Q1367-298 1546-68T1490 471"/>
                                <path pathLength="100" d="M-45-242Q50-168 62 84T374 378"/>
                                <path pathLength="100" d="M625 321Q816-209 1280-149Q1445-125 1546-68L1675 32"/>
                                <path pathLength="100" d="M1280-149Q1580 41 1542 268Q1484 393 1182 357"/>
                                <path pathLength="100" d="M1542 268Q1488 22 1690-129"/>
                            </g>
                        </defs>
                        <g class="sky-orbits">
                            <use href="#ze-orbits" stroke="url(#ze-spectrum)" stroke-width="1.45" opacity=".7"/>
                            <use href="#ze-orbits" class="opening-pulse" stroke="url(#ze-spectrum)" stroke-width="3" stroke-dasharray="1.8 98.2"/>
                            <use href="#ze-node" x="62" y="84"/>
                            <use href="#ze-node" x="388" y="-186"/>
                            <use href="#ze-node" x="1028" y="-342"/>
                            <use href="#ze-node" x="1280" y="-149"/>
                            <use href="#ze-node" x="1546" y="-68"/>
                            <use href="#ze-node" x="1542" y="268"/>
                        </g>
                        <g clip-path="url(#ze-world)">
                            <rect x="0" y="293" width="1600" height="250" fill="url(#ze-depth)"/>
                            <rect width="1600" height="540" fill="url(#ze-mesh)" opacity=".28"/>
                            <g stroke="url(#ze-spectrum)" opacity=".34" stroke-width="1.2">
                                <use href="#ze-meridians"/>
                                <use href="#ze-meridians" transform="translate(1600 0) scale(-1 1)"/>
                                <path fill="none" d="M-20 518Q800 99 1620 518M-20 531Q800 139 1620 531M-20 547Q800 201 1620 547M-20 566Q800 291 1620 566M-20 599Q800 419 1620 599"/>
                            </g>
                        </g>
                        <g fill="none" stroke="url(#ze-spectrum)">
                            <use href="#ze-horizon" class="opening-aura" stroke-width="24"/>
                            <use href="#ze-horizon" stroke-width="2.5"/>
                            <use href="#ze-horizon" transform="translate(0 -6)" opacity=".35"/>
                            <use href="#ze-paths" stroke-width="1.6" opacity=".65"/>
                            <use href="#ze-paths" class="opening-pulse" stroke-width="3.4" stroke-dasharray="3 97"/>
                        </g>
                        <use href="#ze-node" x="106" y="479"/>
                        <use href="#ze-node" x="374" y="378"/>
                        <use href="#ze-node" x="625" y="321"/>
                        <use href="#ze-node" x="1027" y="326"/>
                        <use href="#ze-node" x="1182" y="357"/>
                        <use href="#ze-node" x="1490" y="471"/>
                    </svg>
                </div>
                <div class="opening-message">
                    <a class="anniversary-link" href="#one-year"><span aria-hidden="true">✦</span> Celebrating one year of Ze <span aria-hidden="true">↓</span></a>
                    <h1 id="hero-title" class="hero-start-title">A single binary.<br /> Turn any Linux server<br /> <em>into a powerful router.</em></h1>
                    <p class="home-lead">Ze is a pre-release network OS. Use one CLI to configure BGP, OSPF, IS-IS, firewall rules and network services. <a href="reference/feature-status/">Check feature limits and test coverage</a></p>
                    <p class="hero-start-points" aria-label="Key capabilities">
                        <span>Self-contained</span>
                        <span>YANG-defined configuration</span>
                        <span>Built-in SSH</span>
                        <span>Extend with plugins</span>
                        <span>Appliance option</span>
                        <span>ExaBGP compatible</span>
                        <span>AI-friendly</span>
                        <span><a href="features/">And more <b aria-hidden="true">↗</b></a></span>
                    </p>
                </div>
                <div class="opening-actions">
                    <a class="opening-explore" href="#browser-lab">Try Ze in your browser <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M10 3v14m-6-6 6 6 6-6"/></svg></a>
                    <a class="opening-explore" href="#nightly">Get the nightly build <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M10 2v11m-4-4 4 4 4-4M3 14v3h14v-3"/></svg></a>
                    <a class="opening-explore" href="#film">Watch the film <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M6 3.5v13l10-6.5z"/></svg></a>
                </div>
            </header>

            <section id="film" aria-labelledby="film-title">
                <div>
                    <h2 id="film-title">Meet Ze in less than five minutes.</h2>
                    <p>Zeledon, Ze’s mascot, shows you what Ze does, from your home to the edge of your network.</p>
                    <small>The film is on YouTube. This page loads nothing from there until you press play.</small>
                </div>
                <div class="film-frame">
                    <a class="film-play" href="https://www.youtube.com/watch?v=fHR7_jaz3ew" target="_blank" rel="noopener" data-film="fHR7_jaz3ew" aria-label="Play the film: Meet Ze, an open source network OS"><img src="assets/meet-ze.webp" alt="Meet Ze: an operating system for routers, built by an operator, for operators" width="1280" height="720" decoding="async" /><svg viewBox="0 0 80 80" aria-hidden="true"><circle cx="40" cy="40" r="38"/><path d="M32 24v32l26-16z"/></svg></a>
                </div>
            </section>

            <section id="features-summary" class="home-section-panel-map protocol-box" aria-labelledby="core-title">
                <div class="protocol-tour" role="region" aria-roledescription="carousel" aria-label="What Ze can do">
                    <div class="protocol-picker" role="group" aria-label="Choose a protocol group" hidden></div>
                    <div class="protocol-slides">
                        <article class="protocol-slide" id="protocol-routing">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 16v-2a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v2M12 12V8M9 2h6v6H9zM3 16h6v6H3zM15 16h6v6h-6z" /></svg>
                                    <strong>Routing</strong><span>BGP · BMP · OSPF · IS-IS</span>
                                </span>
                                <h2>Run BGP at the edge and OSPF or IS-IS in the core.</h2>
                                <div class="protocol-answer">
                                    <p>Exchange routes with neighbors over eBGP and share them inside your network over iBGP.</p>
                                    <p>Try IS-IS for IPv4 and IPv6, or OSPFv2 for IPv4 and OSPFv3 for IPv6. Both IS-IS and OSPF are experimental. <a href="compare/igp/">Compare coverage</a>.</p>
                                    <p>Send route updates and peer events to a BMP collector, or use Ze to collect them from other routers.</p>
                                </div>
                                <div class="protocol-links"><a href="guides/bgp-peering/">BGP peering <span aria-hidden="true">↗</span></a><a href="guides/bmp/">BMP <span aria-hidden="true">↗</span></a><a href="guides/ospf/">OSPF <span aria-hidden="true">↗</span></a><a href="guides/isis/">IS-IS <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <svg class="protocol-art routing-map" viewBox="0 0 456 324" role="img" aria-label="A peer in AS 64501 exchanges routes with Ze over eBGP. Inside AS 64500, two Ze routers share routes over iBGP and reach each other through an OSPF or IS-IS core. Ze sends BGP updates and peer events to a BMP collector.">
                                <rect class="zone" x="166" y="5" width="285" height="313" rx="25"/>
                                <text class="asn" x="55" y="38">AS 64501</text>
                                <text class="asn" x="303" y="38">AS 64500</text>

                                <path class="feed" d="M86 100H184m-89-7-7 7 7 7m80-14 7 7-7 7"/>
                                <text x="135" y="82">eBGP</text>
                                <path class="feed" stroke-dasharray="6 7" d="M246 100H360"/>
                                <text x="303" y="82">iBGP</text>
                                <circle cx="55" cy="100" r="31"/>
                                <path class="router-arrows" d="M36 100h38M55 81v38M42 94l-6 6 6 6m26-12 6 6-6 6M49 87l6-6 6 6m-12 26 6 6 6-6"/>

                                <path class="signal" d="M215 131V261H391V131"/>
                                <circle class="end" cx="215" cy="261" r="24"/>
                                <circle class="end" cx="391" cy="261" r="24"/>
                                <path class="core-router" d="M202 261h26m-13-13v26m-9-17-4 4 4 4m18-8 4 4-4 4m-13-13 4-4 4 4m-8 18 4 4 4-4"/>
                                <path class="core-router" d="M378 261h26m-13-13v26m-9-17-4 4 4 4m18-8 4 4-4 4m-13-13 4-4 4 4m-8 18 4 4 4-4"/>
                                <text class="core-label" x="303" y="181">Core</text>
                                <text class="core-protocols" x="303" y="210">OSPF or IS-IS</text>

                                <path class="feed" d="M191 120l-27 27q-8 8-20 8H72q-17 0-17 17v57m-7-8 7 8 7-8"/>
                                <text x="94" y="199">BMP</text>
                                <rect x="23" y="236" width="64" height="45" rx="9"/>
                                <path class="feed" d="M23 258h64m-52-11h1m7 0h1m-9 22h1m7 0h1m16-22h14m-14 22h14"/>
                                <text x="55" y="308">Collector</text>
                                <circle cx="215" cy="100" r="31"/><circle cx="391" cy="100" r="31"/>
                                <text class="ze-node" x="215" y="109">Ze</text><text class="ze-node" x="391" y="109">Ze</text>
                            </svg>
                        </article>
                        <article class="protocol-slide" id="protocol-policy">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 5h18M3 12h18M3 19h18M8 2v6m8 1v6m-6 1v6" /></svg>
                                    <strong>Route policy</strong><span>IRR · Custom filters</span>
                                </span>
                                <h2>One IRR prefix list keeps eBGP and firewall filters in sync.</h2>
                                <div class="protocol-answer">
                                    <p>Give Ze a customer’s ASN. Ze can look up the AS-SET in PeeringDB and refresh its prefixes from the Internet Routing Registry.</p>
                                    <p>Use the same list to <a href="guides/irr-filtering/">reject unlisted routes</a> and <a href="guides/firewall/#per-interface-source-validation">drop packets with unlisted source addresses</a> on the customer’s interface.</p>
                                    <p><a href="developers/plugins/handlers/#route-filters">Write a filter</a> in any language to accept, reject or modify routes.</p>
                                </div>
                                <div class="protocol-links"><a href="guides/bgp-policy/">BGP policy <span aria-hidden="true">↗</span></a><a href="developers/plugins/protocol/">Plugin protocol <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <div class="irr-example" id="filter-story">
                                <div class="irr-source">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 10a8 8 0 0 0-14-4L3 9m0-6v6h6M4 14a8 8 0 0 0 14 4l3-3m0 6v-6h-6"/></svg>
                                    <span>Customer’s IRR list</span>
                                    <code>10.0.0.0/24</code>
                                </div>
                                <svg class="irr-branches" viewBox="0 0 400 48" preserveAspectRatio="none" aria-hidden="true">
                                    <path d="M200 0V8Q200 23 183 23H116Q98 23 98 40V48M200 0V8Q200 23 217 23H284Q302 23 302 40V48"/>
                                </svg>
                                <div class="irr-sample" role="group" aria-label="Choose an example to see both filter decisions">
                                    <input type="radio" id="irr-listed" name="irr-example" checked /><label for="irr-listed">Listed prefix</label>
                                    <input type="radio" id="irr-unlisted" name="irr-example" /><label for="irr-unlisted">Unlisted prefix</label>
                                    <div class="irr-results" aria-live="polite" aria-atomic="true">
                                        <div><strong>eBGP route</strong>
                                            <span class="listed"><code>10.0.0.0/24</code><b>Accepted</b></span>
                                            <span class="unlisted"><code>192.168.0.0/24</code><b>Rejected</b></span>
                                        </div>
                                        <div><strong>Packet source</strong>
                                            <span class="listed"><code>10.0.0.42</code><b>Passes source check</b></span>
                                            <span class="unlisted"><code>192.168.0.42</code><b>Dropped</b></span>
                                        </div>
                                    </div>
                                </div>
                                <a href="demos/terminal/#live-irr-filtering-and-as-set-diagnosis">Watch the BGP filter demo →</a>
                            </div>
                        </article>
                        <article class="protocol-slide" id="protocol-interfaces">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 4h18v13h-5v3H8v-3H3zM7 8v4m3-4v4m4-4v4m3-4v4" /></svg>
                                    <strong>Interfaces</strong><span>VLANs · FIB · Firewall</span>
                                </span>
                                <h2>Ze manages Linux interfaces and the forwarding table.</h2>
                                <div class="protocol-answer">
                                    <p>Split a physical port into VLANs. Give each VLAN its own IP addresses and firewall rules.</p>
                                    <p>Ze installs selected routes in the Linux forwarding table so the kernel can send packets through the right interface.</p>
                                </div>
                                <div class="protocol-links"><a href="features/interfaces/">Interfaces <span aria-hidden="true">↗</span></a><a href="reference/plugins/fib-kernel/">Kernel FIB <span aria-hidden="true">↗</span></a><a href="guides/firewall/">Firewall <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <svg class="protocol-art port-map" viewBox="0 0 420 240" role="img" aria-label="Linux port eth0 carries two VLANs. VLAN 10 serves 192.0.2.0/24 and VLAN 20 serves 198.51.100.0/24.">
                                <path class="feed" d="M210 96v17q0 13-13 13h-84q-13 0-13 13v15M210 113q0 13 13 13h84q13 0 13 13v15"/>
                                <rect x="114" y="19" width="192" height="77" rx="14"/>
                                <path class="router-arrows" d="M137 40h46v29h-12v7h-22v-7h-12zM146 48v9m9-9v9m10-9v9m9-9v9"/>
                                <text x="242" y="52">Linux</text><text class="asn" x="242" y="76">eth0</text>
                                <rect class="zone" x="4" y="154" width="192" height="78" rx="13"/><rect class="zone" x="224" y="154" width="192" height="78" rx="13"/>
                                <circle class="end" cx="100" cy="154" r="5"/><circle class="end" cx="320" cy="154" r="5"/>
                                <text x="100" y="186">VLAN 10</text><text x="320" y="186">VLAN 20</text>
                                <text class="asn" x="100" y="213">192.0.2.0/24</text><text class="asn" x="320" y="213">198.51.100.0/24</text>
                            </svg>
                        </article>
                        <article class="protocol-slide" id="protocol-failover">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M2 12h5l3-9 4 18 3-9h5" /></svg>
                                    <strong>Failover</strong><span>BFD · VRRP</span>
                                </span>
                                <h2>A backup router takes over the gateway address.</h2>
                                <div class="protocol-answer">
                                    <p>With <a href="guides/vrrp/">VRRP</a>, two routers share a virtual IP address. If the primary fails, clients keep using the same gateway.</p>
                                    <p>Use <a href="guides/bfd/">BFD</a> to detect a lost forwarding path, even when the physical link stays up.</p>
                                </div>
                                <div class="protocol-links"><a href="guides/vrrp/">Configure VRRP <span aria-hidden="true">↗</span></a><a href="guides/bfd/">Set BFD timers <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <svg class="protocol-art" viewBox="0 0 420 180" aria-hidden="true">
                                <path d="M56 90H120Q138 90 138 72V54Q138 36 156 36H326" stroke-dasharray="5 8"/>
                                <path class="signal" d="M56 90H120Q138 90 138 108V126Q138 144 156 144H326"/>
                                <rect x="14" y="63" width="86" height="54" rx="12"/><text x="57" y="96">LAN</text>
                                <rect x="268" y="9" width="136" height="54" rx="12"/><text x="336" y="42">Primary</text>
                                <rect class="end" x="268" y="117" width="136" height="54" rx="12"/><text x="336" y="150">Backup</text>
                                <path class="down" d="M195 24L219 48M219 24L195 48"/><text x="206" y="96">VRRP</text>
                            </svg>
                        </article>
                        <article class="protocol-slide" id="protocol-transport">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M2 7l10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5" /></svg>
                                    <strong>Transport</strong><span>MPLS · LDP · RSVP-TE</span>
                                </span>
                                <h2>You choose the path through your MPLS network.</h2>
                                <div class="protocol-answer">
                                    <p>Ze exchanges labels with LDP. For traffic that needs a specific path, use RSVP-TE to specify the hops through your network.</p>
                                    <p>Inspect the labels installed in the Linux forwarding table directly from Ze with <code>show mpls forwarding</code>.</p>
                                </div>
                                <div class="protocol-links"><a href="guides/mpls/">Set up MPLS <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <svg class="protocol-art" viewBox="0 0 420 180" aria-hidden="true">
                                <path d="M47 90L155 148H268L373 90M155 44V148M268 44V148" stroke-dasharray="5 7"/>
                                <circle cx="155" cy="148" r="14"/><circle cx="268" cy="148" r="14"/>
                                <path class="signal" d="M47 90L155 44H268L373 90"/>
                                <circle cx="47" cy="90" r="25"/><circle cx="155" cy="44" r="18"/><circle cx="268" cy="44" r="18"/><circle class="end" cx="373" cy="90" r="25"/>
                                <text x="210" y="101">RSVP-TE</text><text x="49" y="143">Ingress</text><text x="374" y="143">Egress</text>
                            </svg>
                        </article>
                        <article class="protocol-slide" id="protocol-vpn">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2l9 4v6q0 6-9 10-9-4-9-10V6zM8 12l3 3 5-6" /></svg>
                                    <strong>VPNs</strong><span>WireGuard · IPsec · IKEv2</span>
                                </span>
                                <h2>Run WireGuard and IPsec on the same router.</h2>
                                <div class="protocol-answer">
                                    <p>Connect sites with <strong>WireGuard</strong>. Set each peer’s public key, endpoint, allowed IP ranges and keepalive interval.</p>
                                    <p>Ze’s native <strong>IKEv2</strong> engine negotiates IPsec tunnels, handles NAT traversal and renews keys before they expire.</p>
                                    <p>Authenticate IPsec peers with shared keys, X.509 certificates or EAP. Assign virtual IP addresses to configured remote peers.</p>
                                </div>
                                <div class="protocol-links"><a href="features/interfaces/#wireguard-configuration">WireGuard setup <span aria-hidden="true">↗</span></a><a href="guides/ipsec/">IPsec guide <span aria-hidden="true">↗</span></a><a href="use-cases/site-to-site-vpn/">Site-to-site examples <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <svg class="protocol-art" viewBox="0 0 420 224" aria-hidden="true">
                                <path class="signal" d="M54 112H92Q114 112 114 90V72Q114 50 136 50H326"/>
                                <path class="signal" d="M92 112Q114 112 114 134V152Q114 174 136 174H326"/>
                                <rect class="zone" x="8" y="70" width="84" height="84" rx="22"/>
                                <circle cx="50" cy="112" r="32"/><text x="50" y="118">Ze</text>
                                <rect class="end" x="139" y="28" width="152" height="44" rx="22"/><text x="215" y="56">WireGuard</text>
                                <rect class="end" x="139" y="152" width="152" height="44" rx="22"/><text x="215" y="180">IPsec · IKEv2</text>
                                <rect x="326" y="18" width="78" height="64" rx="12"/>
                                <path d="M343 68H387M350 68V33H380V68M359 44H371M359 54H371"/>
                                <text x="365" y="106">Branch</text>
                                <rect x="329" y="144" width="72" height="46" rx="7"/>
                                <path d="M320 198H410M370 162V159a5 5 0 0 0-10 0v3M357 162h16v13h-16z"/>
                                <text x="365" y="221">Peer</text>
                            </svg>
                        </article>
                        <article class="protocol-slide" id="protocol-access">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M16 21v-2a5 5 0 0 0-5-5H7a5 5 0 0 0-5 5v2M13 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0M17 4a4 4 0 0 1 0 7M18 15q4 1 4 6" /></svg>
                                    <strong>Access</strong><span>PPPoE · L2TP · RADIUS</span>
                                </span>
                                <h2>Ze authenticates broadband subscribers with RADIUS.</h2>
                                <div class="protocol-answer">
                                    <p>Terminate PPPoE sessions on the access network or receive subscriber sessions over L2TP.</p>
                                    <p>Ze checks subscriber credentials against your RADIUS server and sends accounting records as sessions start and stop.</p>
                                </div>
                                <div class="protocol-links"><a href="guides/pppoe/">PPPoE access <span aria-hidden="true">↗</span></a><a href="guides/l2tp/">L2TP sessions <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <svg class="protocol-art" viewBox="0 0 420 180" aria-hidden="true">
                                <path d="M42 28H78C120 28 100 90 152 90M42 152H78C120 152 100 90 152 90M42 90H152"/>
                                <path class="signal" d="M180 90H334"/>
                                <rect x="11" y="13" width="54" height="30" rx="7"/><rect x="11" y="75" width="54" height="30" rx="7"/><rect x="11" y="137" width="54" height="30" rx="7"/>
                                <circle cx="180" cy="90" r="34"/><text x="180" y="97">Ze</text>
                                <rect class="end" x="292" y="59" width="116" height="62" rx="12"/><text x="350" y="96">RADIUS</text>
                                <text x="178" y="31">PPPoE</text><text x="178" y="160">L2TP</text>
                            </svg>
                        </article>
                        <article class="protocol-slide" id="protocol-services">
                            <div class="protocol-copy">
                                <span class="protocol-name">
                                    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 3h18v7H3zM3 14h18v7H3zM6 6.5h2M6 17.5h2M16 6.5h2M16 17.5h2" /></svg>
                                    <strong>Services</strong><span>DHCP · DNS · NTP</span>
                                </span>
                                <h2>Address assignment, DNS and timekeeping run inside Ze.</h2>
                                <div class="protocol-answer">
                                    <p>Allocate addresses from named DHCP pools. Ze can use separate ranges for different groups on the same subnet.</p>
                                    <p>Ze caches DNS answers for its components and synchronizes the router’s clock with your NTP servers.</p>
                                </div>
                                <div class="protocol-links"><a href="reference/plugins/dhcpserver/">DHCP <span aria-hidden="true">↗</span></a><a href="features/dns-resolver/">DNS <span aria-hidden="true">↗</span></a><a href="reference/plugins/ntp/">NTP <span aria-hidden="true">↗</span></a></div>
                            </div>
                            <svg class="protocol-art" viewBox="0 0 420 180" aria-hidden="true">
                                <path d="M70 90H142Q162 90 162 70V52Q162 32 182 32H265M142 90Q162 90 162 110V128Q162 148 182 148H265"/>
                                <path class="signal" d="M70 90H265"/>
                                <circle cx="65" cy="90" r="46"/><text x="65" y="96">DHCP</text>
                                <rect x="232" y="10" width="168" height="44" rx="10"/><rect class="end" x="232" y="68" width="168" height="44" rx="10"/><rect x="232" y="126" width="168" height="44" rx="10"/>
                                <text x="316" y="38">192.0.2.10</text><text x="316" y="96">192.0.2.11</text><text x="316" y="154">192.0.2.12</text>
                            </svg>
                        </article>
                    </div>
                    <div class="protocol-foot">
                        <p>Pre-release · <a href="reference/feature-status/">Check feature status and limits →</a></p>
                        <div class="protocol-controls" hidden>
                            <button type="button" data-rotate aria-label="Pause carousel">Pause</button>
                            <button type="button" data-prev aria-label="Previous protocol group">←</button>
                            <button type="button" data-next aria-label="Next protocol group">→</button>
                        </div>
                    </div>
                </div>
                <details class="protocol-directory">
                    <summary>
                        <span id="core-title">Capabilities and current limitations.</span>
                        <span class="directory-action">
                            <span class="when-closed">Show details</span><span class="when-open">Hide details</span>
                            <svg viewBox="0 0 20 20" aria-hidden="true"><path d="m4 7 6 6 6-6"/></svg>
                        </span>
                    </summary>
                    <div class="directory-body">
                        <p class="reference-intro">Browse features by category or check the <a href="reference/feature-status/">maturity record</a> for known gaps and the evidence behind each feature.</p>
                        <div class="reference-grid">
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
                        <div class="legend" role="group" aria-label="Browse features by category">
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
                    </div>
                </details>
            </section>

            <section class="home-section-panel" id="programmability" aria-labelledby="programmability-title">
                <div class="program-heading">
                    <p>A next-generation NOS</p>
                    <h2 id="programmability-title">Fully scriptable <span>and extensible.</span></h2>
                    <p>BGP, DNS and DHCP are plugins in Ze. You can write your own in any language.</p>
                </div>
                <div class="program-paths">
                    <article>
                        <svg viewBox="0 0 240 118" aria-hidden="true">
                            <rect class="plate" x="38" y="12" width="118" height="88" rx="10"/>
                            <path class="fine" d="M38 33h118M65 33v67"/>
                            <path class="lights" d="M50 23h.1m8 0h.1m8 0h.1"/>
                            <path d="M48 46h7m-7 10h7m-7 10h7M79 48h30"/>
                            <path class="fine" d="M79 58h57M79 67h44M79 76h24"/>
                            <rect class="badge" x="124" y="44" width="78" height="59" rx="10"/>
                            <path d="M142 63h42m-42 20h42M166 58l5 5-5 5m-6 10-5 5 5 5"/>
                            <circle class="status" cx="197" cy="45" r="13"/>
                            <path class="status" d="M191 45l4 4 8-9"/>
                        </svg>
                        <h3><a href="guides/api/">Integrate <span aria-hidden="true">↗</span></a></h3>
                        <p>Your business support system (BSS) can use Ze’s API to add BGP peers, announce routes and set up VPNs.</p>
                    </article>
                    <article>
                        <svg viewBox="0 0 240 118" aria-hidden="true">
                            <path class="plate" d="M47 14h100a10 10 0 0 1 10 10v32a10 10 0 0 1-10 10H72L51 81V66h-4a10 10 0 0 1-10-10V24a10 10 0 0 1 10-10Z"/>
                            <path d="M54 32h72M54 44h45"/>
                            <path class="badge" d="M98 49h95a10 10 0 0 1 10 10v26a10 10 0 0 1-10 10h-5v13l-18-13H98a10 10 0 0 1-10-10V59a10 10 0 0 1 10-10Z"/>
                            <path d="M104 74h13l6-12 9 21 7-14 4 5h11"/>
                            <circle class="status" cx="177" cy="72" r="12"/>
                            <path class="status" d="m172 72 4 4 7-8"/>
                            <path d="M181 9q0 14 14 14-14 0-14 14 0-14-14-14 14 0 14-14Z"/>
                        </svg>
                        <h3><a href="guides/mcp/overview/">Automate <span aria-hidden="true">↗</span></a></h3>
                        <p>Connect your AI client to Ze over <abbr title="Model Context Protocol">MCP</abbr>. On an air-gapped router, use the <a href="guides/ssh-ai-assistant/">SSH AI assistant</a> through your laptop.</p>
                    </article>
                    <article>
                        <svg viewBox="0 0 240 118" aria-hidden="true">
                            <rect class="plate" x="40" y="12" width="137" height="88" rx="10"/>
                            <path class="fine" d="M40 33h137"/>
                            <path class="lights" d="M52 23h.1m8 0h.1m8 0h.1"/>
                            <path d="m82 55-13 11 13 11m30-22 13 11-13 11m-10-29L91 84"/>
                            <rect class="badge" x="142" y="44" width="64" height="60" rx="12"/>
                            <path d="M167 56v11m14-11v11m-22 0h30m-27 0v5a12 12 0 0 0 24 0v-5m-12 17v8"/>
                        </svg>
                        <h3><a href="developers/plugins/">Extend <span aria-hidden="true">↗</span></a></h3>
                        <p>Add a protocol or service Ze doesn’t ship. Your plugin can define its own configuration and CLI commands.</p>
                    </article>
                </div>
                <div class="program-core">
                    <a href="reference/configuration/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 3h6v5H4zM7 8v11h5M7 12h5m1-2h7v4h-7zM13 17h7v4h-7z"/></svg>One YANG-defined configuration</a>
                    <p>SSH · CLI · Web UI <span>·</span> <span>REST · gRPC · gNMI · MCP</span></p>
                </div>
                <div class="program-links">
                    <a href="architecture/">Explore the architecture <span aria-hidden="true">↗</span></a>
                    <a href="developers/plugins/">Write your first plugin <span aria-hidden="true">↗</span></a>
                </div>
            </section>

            <section class="hero" aria-labelledby="lab-title">
                <div>
                    <aside class="hero-start-panel" aria-label="Start with Ze">
                        <div class="hero-start-intro hero-grid" id="browser-lab">
                            <div class="hero-start-copy hero-copy">
                                <h2 id="lab-title">Try Ze without installing it.</h2>
                                <p>Start two routers in your browser. Inspect their BGP session and see which routes each one learns.</p>
                                <div class="hero-actions">
                                    <a href="demos/terminal/#live-bgp-dashboard">Watch the BGP dashboard ↗</a>
                                    <a href="guides/quickstart/">Linux quickstart ↗</a>
                                    <a href="demos/terminal/">All demos ↗</a>
                                </div>
                                <p class="hero-status"><span>No stable release yet.</span> <a href="{nightly_builds_url}">Download it for Linux →</a></p>
                            </div>
                            <div class="hero-lab-preface">
                                <h3 id="hero-lab-title" class="sr-only">Browser lab</h3>
                                <p id="hero-lab-preface">The lab runs Ze1 and Ze2 as separate processes in one VM and opens Ze1’s CLI.</p>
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
                                        <div class="router-lab-status-content">
                                            <p id="router-lab-status" role="status"></p>
                                            <span id="router-lab-transfer" hidden>
                                                <progress aria-label="Ze archive download"></progress>
                                                <span></span>
                                            </span>
                                        </div>
                                    </div>
                                </div>
                                <script type="module" src="assets/router-lab.js?v=23"></script>
                            </div>
                            <div class="hero-lab-explanation">
                                <div id="hero-lab-explanation">
                                    <div class="lab-guide-tabs" role="tablist" aria-label="What to explore in the router lab">
                                        <button type="button" role="tab" id="lab-tab-peers" aria-controls="lab-guide-peers" aria-selected="true">BGP session</button>
                                        <button type="button" role="tab" id="lab-tab-routes" aria-controls="lab-guide-routes" aria-selected="false" tabindex="-1">Routes</button>
                                        <button type="button" role="tab" id="lab-tab-network" aria-controls="lab-guide-network" aria-selected="false" tabindex="-1">IPs &amp; ports</button>
                                        <button type="button" role="tab" id="lab-tab-access" aria-controls="lab-guide-access" aria-selected="false" tabindex="-1">Switch instance</button>
                                        <button type="button" role="tab" id="lab-tab-host" aria-controls="lab-guide-host" aria-selected="false" tabindex="-1">Host ports</button>
                                    </div>
                                    <div id="lab-guide-network" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-network" hidden>
                                        <p>Ze1 and Ze2 share a Linux kernel and loopback interface. Each has its own configuration and routing table. Both belong to AS 65001. Ze2 connects from <code>127.0.0.2</code> to <code>127.0.0.1:1179</code>.</p>
                                        <table class="lab-addresses" data-column-controls="off" aria-label="Ze instance addresses inside the guest"><thead><tr><th scope="col">In the VM</th><th scope="col">Ze1</th><th scope="col">Ze2</th></tr></thead>
                                        <tbody><tr><th scope="row">BGP IP</th><td>127.0.0.1</td><td>127.0.0.2</td></tr>
                                        <tr><th scope="row">Router ID</th><td>192.0.2.1</td><td>192.0.2.2</td></tr>
                                        <tr><th scope="row">SSH</th><td>127.0.0.1:2200</td><td>127.0.0.1:2222</td></tr>
                                        <tr><th scope="row">HTTPS</th><td>127.0.0.1:8443</td><td><span class="lab-off">Off</span></td></tr></tbody></table>
                                    </div>
                                    <div id="lab-guide-peers" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-peers">
                                        <ol><li><strong>Check the session on Ze1</strong> At the <code>ze&gt;</code> prompt, run <code>show bgp</code>. Once connected, <code>Ze2</code> shows <code>established</code>.</li>
                                        <li><strong>Inspect Ze2 by name</strong> Run <code>show bgp peer | limit name Ze2</code> or use the shortcut <code>show bgp peer Ze2</code>.</li>
                                        <li><strong>Find Ze2 by IP address</strong> Run <code>show bgp peer | limit ip 127.0.0.2</code> to see the same session’s timers and messages.</li></ol>
                                    </div>
                                    <div id="lab-guide-routes" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-routes" hidden>
                                        <ol><li><strong>Received by Ze1</strong>Run <code>show rib bgp | received</code>. Look for <code>198.51.100.0/24</code> from Ze2.</li>
                                        <li><strong>Advertised by Ze1</strong>Run <code>show rib bgp | advertised</code>. Ze1 announces <code>192.0.2.0/24</code>.</li>
                                        <li><strong>Received by Ze2</strong>Switch to Ze2 CLI and run <code>show rib bgp | received</code> to confirm the route arrived.</li></ol>
                                    </div>
                                    <div id="lab-guide-access" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-access" hidden>
                                        <ol><li><strong>Switch routers</strong>Choose Ze1 CLI or Ze2 CLI above the terminal. Each keeps its own session and scrollback.</li>
                                        <li><strong>Connect from Linux shell</strong>To open Ze2, run <code>ZE_SSH_PASSWORD=lab ze cli --remote 127.0.0.1:2222 --user lab</code>.</li>
                                        <li><strong>End a session</strong>Type <code>exit</code> in SSH to return to the Linux shell. If you close a CLI tab’s session, select it again to reconnect.</li></ol>
                                    </div>
                                    <div id="lab-guide-host" role="tabpanel" tabindex="0" aria-labelledby="lab-tab-host" hidden>
                                        <ol><li><strong>Connect your computer</strong>The browser terminal works on its own. For local SSH, start the lab and pair the Python helper below.</li>
                                        <li><strong>Sign in to Ze1</strong>Run <code>ssh -p 2200 lab@127.0.0.1</code> on your computer. The browser calls <code>vm.connect(2200)</code> inside the guest.</li>
                                        <li><strong>Local ports</strong>SSH defaults to 2200 for Ze1 and 2222 for Ze2. Ze1 uses 8443 for HTTPS. The helper listens on 8921. All four ports stay on loopback.</li></ol>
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
                            <section id="how-ze-works" aria-labelledby="how-ze-works-title">
                                <div>
                                    <h3 id="how-ze-works-title">How Ze works</h3>
                                    <p>Ze is a self-contained, scriptable OpenNOS and a platform for immutable services.</p>
                                </div>
                                <div>
                                    <p class="hero-intro">Ze is built on a <a href="architecture/">configuration and plugin engine</a>, with <a href="reference/plugins/">pre-installed plugins</a> for <a href="guides/bgp-peering/">BGP</a>, <a href="guides/ospf/">OSPF</a>, <a href="guides/isis/">IS-IS</a>, <a href="guides/ipsec/">VPNs</a>, <a href="features/interfaces/">interfaces</a>, <a href="features/dns-resolver/">DNS</a>, <a href="reference/plugins/dhcpserver/">DHCP</a> and <a href="features/">other network functions</a>. Its single <a href="reference/configuration/">YANG-defined configuration</a> can be managed through Ze’s own <a href="features/cli-commands/">SSH server, CLI</a>, <a href="features/web-interface/">web interface</a>, <a href="guides/mcp/overview/">MCP</a> and <a href="features/api-commands/">APIs</a>. You can <a href="developers/plugins/">develop your own plugins in any programming language</a> and run Ze as a <a href="guides/ubuntu-build-install/">Linux daemon</a> or an <a href="guides/appliance/">immutable OS</a>.</p>
                                    <p class="hero-project-intro"><a href="project/why-ze/">Why Ze exists →</a> · Ask questions and follow development on <a href="https://discord.gg/T8s7CjPDne" target="_blank" rel="noopener">Discord</a>.</p>
                                </div>
                            </section>
                        </div>
                        <section id="nightly" aria-labelledby="nightly-title">
                            <div>
                                <h2 id="nightly-title">Run the nightly build on Linux.</h2>
                                <p>Try the latest changes in your own lab without compiling Ze. We build both Linux binaries from <code>main</code> every night.</p>
                                <div class="nightly-downloads">
                                    <a class="button primary" href="{nightly_builds_url}#download-amd64">Linux x86-64 <span aria-hidden="true">↗</span></a>
                                    <a class="button primary" href="{nightly_builds_url}#download-arm64">Linux ARM64 <span aria-hidden="true">↗</span></a>
                                </div>
                                <small>Unsigned development builds. <a href="{nightly_builds_url}ze/#verify-and-install">Verify and install Ze →</a></small>
                            </div>
                            <svg class="nightly-sky" viewBox="0 0 480 270" aria-hidden="true" fill="none">
                                <g stroke="currentColor">
                                    <circle cx="240" cy="137" r="126" opacity=".12"/>
                                    <circle cx="240" cy="137" r="107" opacity=".38" stroke-dasharray="2 7"/>
                                    <ellipse cx="240" cy="137" rx="230" ry="55" transform="rotate(-17 240 137)" opacity=".42"/>
                                    <ellipse cx="240" cy="137" rx="196" ry="42" transform="rotate(14 240 137)" opacity=".24"/>
                                </g>
                                <path fill="currentColor" d="M240 55a82 82 0 1 0 82 99A73 73 0 0 1 240 55Z"/>
                                <g fill="var(--mint)">
                                    <path d="M303 49q2 29 29 31-27 3-29 31-3-28-30-31 27-2 30-31M361 107q1 13 14 14-13 1-14 14-1-13-14-14 13-1 14-14M109 102q1 17 18 18-17 1-18 18-2-17-18-18 16-1 18-18"/>
                                    <circle cx="66" cy="225" r="5"/><circle cx="420" cy="58" r="5"/><circle cx="352" cy="193" r="4"/>
                                </g>
                            </svg>
                        </section>
                        <section class="home-project" id="one-year" aria-labelledby="anniversary-title">
                            <div class="hero-action-row">
                                <div class="project-heading">
                                    <div>
                                        <h2 id="anniversary-title">One year in development.</h2>
                                        <p>Ze began on 19 December 2025 as a reimplementation of ExaBGP in Go and YANG. A year later, it is a programmable network OS.</p>
                                        <p>We previously listed Q4 2026, and then December, as our release target on this site. We are sorry for setting dates we could not keep. As we fix known bugs, code review keeps turning up more bugs that we want to fix and test before anyone runs Ze in production. Ze’s creator, Thomas Mangin, explains <a href="project/first-release/">why the first release is late</a>, and the <a href="#release-progress">countdown below</a> shows the remaining release tasks.</p>
                                        <div class="anniversary-links">
                                            <a href="blog/ze-is-one-year-old/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14"/></svg>What Ze can do after one year</a>
                                            <a href="blog/the-work-beneath-ze/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14"/></svg>What we fixed and added in Linux and VPP</a>
                                            <a href="project/activity/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 3v18h18M8 16v-4m5 4V5m5 11V9"/></svg>Explore the activity charts</a>
                                            <a href="https://github.com/ze-software/ze/commits/main/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M2 12h5m10 0h5M17 12a5 5 0 1 1-10 0 5 5 0 1 1 10 0"/></svg>Commit history</a>
                                            <a href="blog/a-year-of-building-ze-with-ai/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14"/></svg>A year of building Ze with AI</a>
                                        </div>
                                    </div>
                                    <div class="year-ring">
                                        {year_ring}
                                        <a class="anniversary-mascot" href="zeledon/" aria-label="Meet Zeledon, the Ze mascot, wearing a birthday hat">
                                            <img class="hero-mascot" src="assets/zeledon.svg" alt="" width="400" height="358" />
                                            <svg viewBox="0 0 320 224" fill="none" aria-hidden="true">
                                                <g stroke="currentColor">
                                                    <circle cx="160" cy="112" r="104" opacity=".28" stroke-dasharray="2 7"/>
                                                    <circle cx="160" cy="112" r="88" opacity=".2"/>
                                                    <path d="M28 72l-8-9m84-36-4-12m121 2 6-11m61 88 16-5M48 172l-14 7m212 12 8 10" stroke-width="6"/>
                                                </g>
                                                <g fill="var(--mint)">
                                                    <path d="M61 26q2 23 23 25-21 2-23 25-2-23-24-25 22-2 24-25M267 113q2 28 29 30-27 2-29 30-2-28-30-30 28-2 30-30M99 174q1 14 15 15-14 1-15 15-1-14-15-15 14-1 15-15"/>
                                                    <circle cx="274" cy="44" r="5"/><circle cx="41" cy="126" r="4"/><circle cx="195" cy="211" r="4"/>
                                                </g>
                                                <!-- The album-birthday hat follows the bird's 48% width and rotation. -->
                                                <g transform="rotate(-5 160 112) translate(160 112) scale(.384) translate(-268 -244)" stroke-linejoin="round" stroke="#12233a" stroke-width="6">
                                                    <path d="M246 151 237 18 347 88Q308 124 246 151Z" fill="#ffb342"/>
                                                    <path d="M243 64 274 45 292 56 245 85zm3 43 68-37 17 11-83 47z" fill="#008777" stroke="none"/>
                                                    <circle cx="237" cy="18" r="12" fill="#ff769c" stroke-width="4"/>
                                                </g>
                                            </svg>
                                        </a>
                                    </div>
                                </div>
                                <h3 id="figures-title">Ze by the numbers.</h3>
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
                                <a href="architecture/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2l10 5v10l-10 5-10-5V7zM2 7l10 5 10-5M12 12v10"/></svg>Core shared by all protocols</a>
                                <a href="reference/configuration/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 3h6v5H4zM7 8v11h5M7 12h5m1-2h7v4h-7zM13 17h7v4h-7z"/></svg>Configuration models in YANG</a>
                                <a href="features/#routing"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 16v-2a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v2M12 12V8M9 2h6v6H9zM3 16h6v6H3zM15 16h6v6h-6z"/></svg>BGP, interfaces, FIB</a>
                                <a href="features/cli-commands/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M2 4h20v16H2zM6 9l3 3-3 3m6 0h5"/></svg>CLI, SSH, web, API, MCP</a>
                                <a href="reference/plugins/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M9 3v5m6-5v5M5 8h14M6 8v3a6 6 0 0 0 12 0V8M12 17v4"/></svg>Compiled or external plugins</a>
                                <a href="license/"><svg class="point-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 2h9l4 4v16H6zM14 2v5h5M10 12h5m-5 4h5"/></svg>AGPLv3 source</a>
                            </div>
                        </section>
                    </aside>
                </div>
            </section>

            <section id="reasons-to-choose-ze" class="cards usp-grid reveal" aria-label="Reasons to choose Ze">
                <article class="card usp-card cat-automate">
                    <span class="cat">ExaBGP</span>
                    <h3><a href="features/exabgp-compatibility/">ExaBGP on steroids</a></h3>
                    <p>
                        Used as a controller, Ze behaves like ExaBGP and leaves the host's routing table alone.
                        The <a href="use-cases/exabgp-migration/#plugin-compatibility-bridge">ExaBGP compatibility bridge</a>
                        lets you keep your existing scripts. Its native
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
                            <pre><code><span class="term-comment"># Terminal 1 · Build Ze and start the first peer</span>
<span class="term-prompt">$</span> <span class="term-cmd">git clone</span> https://github.com/ze-software/ze.git &amp;&amp;
  cd ze &amp;&amp; ./ze version &amp;&amp;
  mkdir -p lab/r1 lab/r2 &amp;&amp;
  cp examples/quickstart/r1.conf lab/r1/ze.conf &amp;&amp;
  cp examples/quickstart/r2.conf lab/r2/ze.conf &amp;&amp;
  ./ze <span class="term-cmd">start</span> lab/r1/ze.conf</code></pre>
                            <pre><code><span class="term-comment"># Terminal 2 · Open the directory where you ran git clone</span>
<span class="term-prompt">$</span> cd ze &amp;&amp; ./ze <span class="term-cmd">start</span> lab/r2/ze.conf</code></pre>
                            <pre><code><span class="term-comment"># Terminal 3 · Start in the same parent directory</span>
<span class="term-prompt">$</span> cd ze
<span class="term-prompt">$</span> ZE_SSH_PASSWORD=lab ./ze <span class="term-cmd">cli</span> --remote 127.0.0.1:2221 --user lab -c "show rib bgp | received"
<span class="term-comment"># Look for 198.51.100.0/24 from the second peer.</span>
<span class="term-prompt">$</span> ZE_SSH_PASSWORD=lab ./ze <span class="term-cmd">cli</span> --remote 127.0.0.1:2222 --user lab -c "show rib bgp | received"
<span class="term-comment"># Look for 192.0.2.0/24 from the first peer.
# Press Ctrl+C in terminals 1 and 2 to stop both peers.</span></code></pre>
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
                    <p><strong id="build-size-title">Build Ze to fit your needs.</strong> Choose the services you need at compile time. The rest stay out of the binary.</p>
                </div>
                <div class="index4-choice-grid reveal">
{run_cards}
                </div>
                <div class="index4-other-paths">
                    <strong>Other ways to evaluate</strong>
                    <a href="{nightly_builds_url}">Download nightly builds</a>
                    <a href="guides/quickstart/">Two-peer quickstart</a>
                    <a href="guides/netlab/">netlab and containerlab</a>
                    <a href="labs/bgp-interop/">BGP interoperability labs</a>
                    <a href="guides/ai-agent/">Test with an AI agent</a>
                    <a href="reference/cli/">Explore the CLI</a>
                    <a href="guides/public-looking-glass/">Publish a looking glass</a>
                    <a href="guides/ze-install/#choose-a-deployment-path">Compare all deployment paths →</a>
                </div>
                <p class="index4-try-note">The two-peer quickstart checks BGP sessions and routes. The netlab example also checks packet forwarding.</p>
            </section>

            <section id="inside-ze" class="home-section-panel" aria-labelledby="inside-ze-title">
                <div class="section-head reveal cat-platform">
                    <h2 id="inside-ze-title">Inside Ze</h2>
                    <p>Ze is one program. This map shows the compiled code of a full build by area, down to a single source file (excluding static data and Go’s symbol tables). Optional subsystems such as the AI provider SDKs or VPP can be compiled out.</p>
                </div>
                <div class="vis-binary" data-vis-file="data/binary-map.json">
                    <nav class="vis-path" aria-label="Position in the Ze binary"></nav>
                    <div class="vis-map" role="group" aria-label="Map of the Ze binary, sized by compiled code"><canvas aria-hidden="true"></canvas></div>
                    <p class="vis-note"><span data-vis-idle>{binary_size} of compiled code. <span aria-hidden="true">Click an area to open it.</span></span><span data-vis-live hidden></span></p>
                </div>
                <h3 id="le-title">Our workshop: a separate program, le</h3>
                <p class="vis-lead"><code>le</code> is not part of Ze, and you never install it. We use it to check, test and build Ze. The area named Ze code is the part of Ze that these tools reuse.</p>
                <div class="vis-binary" data-vis-file="data/le-map.json">
                    <nav class="vis-path" aria-label="Position in the le binary"></nav>
                    <div class="vis-map" role="group" aria-label="Map of the le binary, sized by compiled code"><canvas aria-hidden="true"></canvas></div>
                    <p class="vis-note"><span data-vis-idle>{le_size} of compiled code. <span aria-hidden="true">Click an area to open it.</span></span><span data-vis-live hidden></span></p>
                </div>
            </section>

            <section id="why-ze" class="home-section-panel home-section-panel-management" aria-labelledby="management-title">
                <article class="why-lead">
                    <div class="why-lead-copy">
                        <h2 id="management-title">One configuration across the CLI, web UI and APIs.</h2>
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
                        <details class="home-background">
                            <summary>Management guides, demos and transcripts</summary>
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
                        </details>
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
                                        <p>Playback starts at the SSH introduction’s first command. The preview shows the session at {management_demo_start}. Use full screen for a closer look.</p>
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
                                    <div class="screen-toolbar"><strong>Ze / CLI configuration editor<br /><small>SSH walkthrough · Pending configuration change</small></strong><a href="assets/product-editor.webp" target="_blank" rel="noopener">Open full size ↗</a></div>
                                    <a href="assets/product-editor.webp" target="_blank" rel="noopener"><img src="assets/product-editor.webp" alt="Ze editor with a pending change to table output and show | compare at the prompt" width="1640" height="957" loading="lazy" /></a>
                                </figure>
                                <figure class="screen product-screen" id="product-dashboard" data-product-panel>
                                    <div class="screen-toolbar"><strong>Ze / CLI dashboard<br /><small>BGP monitor · Peer details for edge-b</small></strong><a href="assets/product-dashboard.webp" target="_blank" rel="noopener">Open full size ↗</a></div>
                                    <a href="assets/product-dashboard.webp" target="_blank" rel="noopener"><img src="assets/product-dashboard.webp" alt="Three BGP sessions are up. The established session with edge-b shows AS 65002, update counters and hold timers." width="1640" height="957" loading="lazy" /></a>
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
                        <div class="vis-rfc">
                            <canvas role="img" aria-label="One square for each mandatory requirement, in the colors of the test evidence listed above"></canvas>
                            <p class="vis-note"><span data-vis-idle aria-hidden="true">Each square is one of the {{ze:rfc.must_kept_display}} requirements. Point at one to see its RFC.</span><span data-vis-live hidden></span></p>
                        </div>
                        <p class="rfc-scope">The larger total includes {{ze:rfc.must_not_built_display}} requirements for features Ze has yet to build. We will test those requirements when Ze implements the features.</p>
                        <nav class="rfc-links" aria-label="RFC test evidence">
                            <a class="rfc-report" href="{{ze:rfc.report_url}}" data-ze-stat-href="rfc.report_url">See requirements and test results <span aria-hidden="true">→</span></a>
                            <a href="quality/rfc-map/">Explore the RFC coverage map</a>
                        </nav>
                        <p class="rfc-report-scope">The report lists the evidence and gaps for each of the {{ze:rfc.implemented_display}} RFCs covered here.{rfc_review_note}</p>
                        <div class="rfc-methods">
                            <details><summary>Our testing goal</summary>
                                <p>We aim to test every applicable mandatory requirement wherever testing is possible. Each test names the requirement it checks. When we write or change a test of Ze's own code, we deliberately break the behavior it checks and confirm that the test fails. When the Linux kernel or a library Ze uses performs the behavior, a test shows that it happens with the settings Ze installs.</p>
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
                                <p><strong>On 21 December,</strong> we changed when a requirement met by Linux or a library counts. A test that sees the required behavior happen is now enough. Before, that test also had to detect a deliberate fault. This new rule added 12 verified requirements by itself. Tests written the same day added the rest of that day's increase in requirements met by Linux or a library.</p>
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
                <div class="index4-role-path">
                    <div><h3>Tested with software you may already run</h3>
                        <p>Our tests connect Ze to these programs and check what each side does.</p></div>
                    <div class="index4-role-actions"><a href="quality/">How Ze is tested</a>
                        <a href="quality/rfc-compliance/profiles/">What is tested for each network role</a><a href="compare/">Compare with BIRD, FRR and VyOS</a><a href="#why-ze">Watch the configuration demo</a></div>
                </div>
                <div class="interop-strip" id="interop-targets" aria-label="Implementations Ze is tested against">
                    <span class="interop-strip-label concept-evidence">Tested against</span>
                    <div class="interop-groups">
                        <span class="interop-group"><b>BGP</b>
                            <a class="concept-software" href="labs/bgp-interop/">FRR</a>
                            <a class="concept-software" href="labs/bgp-interop/">BIRD</a>
                            <a class="concept-software" href="labs/bgp-interop/">GoBGP</a>
                            <a class="concept-software" href="labs/bgp-interop/">Teraplane</a>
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

            {release_progress}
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
