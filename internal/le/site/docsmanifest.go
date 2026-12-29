// Design: website/AI.md -- the public URL of a page is an information-architecture decision
// Detail: docs.go renders these rows.
package site

import "fmt"

// docsManifestRow names one Markdown source under docs/ that the site
// publishes, and the topic category that colors its title.
//
// The category is the only per-page fact the registry carries. A page's title
// comes from its front matter or its first heading, and its description is
// derived, so this is a category map rather than a page table.
type docsManifestRow struct {
	// Source is the path relative to docs/, extension included.
	Source string
	// Category is one of the site's seven topic hues, or empty for an
	// umbrella page that keeps the neutral heading color.
	Category string
}

// docsDestinationPrefix maps a source family to the public family it publishes
// under. The pairs are ORDERED and the first matching prefix wins.
type docsDestinationPrefix struct {
	Source string
	Public string
}

// docsDestination answers the artifact directory one docs source publishes to.
//
// The exact table is consulted first, then the prefixes in their declared
// order. There is deliberately NO docs/<stem> fallback: a source family with no
// entry in either table is refused, so a new family states its public URL
// before it can publish rather than acquiring one nobody reviewed.
func docsDestination(docPath string) (string, error) {
	if destination, named := docsDestinationExact[docPath]; named {
		return destination, nil
	}
	stem, isMarkdown := cutMarkdownSuffix(docPath)
	if !isMarkdown {
		return "", fmt.Errorf("docs source %s is not a Markdown file", docPath)
	}
	for _, prefix := range docsDestinationPrefixes {
		if len(stem) > len(prefix.Source) && stem[:len(prefix.Source)] == prefix.Source {
			return prefix.Public + stem[len(prefix.Source):], nil
		}
	}
	return "", fmt.Errorf("no public destination for docs/%s: add it to the exact table or to a prefix family", docPath)
}

// cutMarkdownSuffix answers a source path without its .md extension.
func cutMarkdownSuffix(docPath string) (string, bool) {
	const suffix = ".md"
	if len(docPath) <= len(suffix) || docPath[len(docPath)-len(suffix):] != suffix {
		return "", false
	}
	return docPath[:len(docPath)-len(suffix)], true
}

// docsLinkManifest answers every published docs source and the directory it
// publishes to, which is what a cross-document link is rewritten against.
func docsLinkManifest() (map[string]string, error) {
	manifest := make(map[string]string, len(docsManifest))
	for _, row := range docsManifest {
		destination, err := docsDestination(row.Source)
		if err != nil {
			return nil, err
		}
		manifest[row.Source] = destination
	}
	// Guides also cite pages outside docs/, including the FAQ and the
	// security policy. Resolve their repository paths from docs/ too.
	for _, page := range oneShotPages {
		manifest["../"+page.Source] = page.destinationDirectory()
	}
	return manifest, nil
}

// docsSourceRFCStatus is the one docs source another file names: docs.go
// renders the RFC status page from it.
const docsSourceRFCStatus = "features/rfc-status.md"

// docsManifest names every Markdown source under docs/ that the site
// publishes, in the order the retired registry declared them.
//
// The order is kept because the docs producer renders the pages in it and
// llms.txt's documentation index lists them in it, so a reordered row reorders
// a published file. The retired registry
// named architecture/config/deprecated-options.md twice with one value and
// Python deduped it silently; the row appears once here, at its first position.
var docsManifest = []docsManifestRow{
	{Source: "ai-development.md", Category: ""},
	{Source: "architecture.md", Category: ""},
	{Source: "architecture/api/commands.md", Category: categoryAutomate},
	{Source: "architecture/config/deprecated-options.md", Category: categoryOperate},
	{Source: "architecture/testing/interop.md", Category: categoryRouting},
	{Source: "features.md", Category: ""},
	{Source: "features/ai-first.md", Category: categoryAutomate},
	{Source: "features/api-commands.md", Category: categoryAutomate},
	{Source: "features/bgp-protocol.md", Category: categoryRouting},
	{Source: docsSourceRFCStatus, Category: categoryRouting},
	{Source: "features/cli-commands.md", Category: categoryOperate},
	{Source: "features/configuration.md", Category: categoryOperate},
	{Source: "features/dns-resolver.md", Category: categoryServices},
	{Source: "features/exabgp-compatibility.md", Category: categoryAutomate},
	{Source: "features/fleet-management.md", Category: categoryAutomate},
	{Source: "features/formatting.md", Category: categoryOperate},
	{Source: "features/interfaces.md", Category: categoryServices},
	{Source: "features/interoperability-testing.md", Category: categoryObserve},
	{Source: "features/introspection.md", Category: categoryObserve},
	{Source: "features/looking-glass.md", Category: categoryOperate},
	{Source: "features/mcp-integration.md", Category: categoryAutomate},
	{Source: "features/web-interface.md", Category: categoryOperate},
	{Source: "guide/anomaly.md", Category: categorySecure},
	{Source: "guide/as112.md", Category: categoryServices},
	{Source: "guide/authentication.md", Category: categorySecure},
	{Source: "guide/authorization.md", Category: categorySecure},
	{Source: "guide/audit.md", Category: categorySecure},
	{Source: "guide/benchmarking.md", Category: categoryObserve},
	{Source: "guide/bfd.md", Category: categoryRouting},
	{Source: "guide/bmp.md", Category: categoryRouting},
	{Source: "guide/command-reference.md", Category: categoryOperate},
	{Source: "guide/config-editor.md", Category: categoryOperate},
	{Source: "guide/ddos-mitigation.md", Category: categorySecure},
	{Source: "guide/docker.md", Category: categoryPlatform},
	{Source: "guide/flowspec-protected-router.md", Category: categorySecure},
	{Source: "guide/flowspec-route-reflector.md", Category: categoryRouting},
	{Source: "guide/firewall.md", Category: categorySecure},
	{Source: "guide/flow-export.md", Category: categoryObserve},
	{Source: "guide/isis.md", Category: categoryRouting},
	{Source: "guide/ipsec.md", Category: categorySecure},
	{Source: "guide/irr-filtering.md", Category: categoryRouting},
	{Source: "guide/l2tp.md", Category: categoryServices},
	{Source: "guide/ospf.md", Category: categoryRouting},
	{Source: "guide/monitoring.md", Category: categoryObserve},
	{Source: "guide/mrt-analysis.md", Category: categoryObserve},
	{Source: "guide/netlab.md", Category: categoryObserve},
	{Source: "guide/network-instances.md", Category: categoryServices},
	{Source: "guide/policy-routing.md", Category: categoryServices},
	{Source: "guide/plugins.md", Category: categoryAutomate},
	{Source: "guide/pppoe.md", Category: categoryServices},
	{Source: "guide/production-diagnostics.md", Category: categoryObserve},
	{Source: "guide/health-checks.md", Category: categoryObserve},
	{Source: "guide/quickstart.md", Category: categoryOperate},
	{Source: "guide/radius.md", Category: categorySecure},
	{Source: "guide/route-injection.md", Category: categoryRouting},
	{Source: "guide/rpki.md", Category: categoryRouting},
	{Source: "guide/static-routes.md", Category: categoryRouting},
	{Source: "guide/looking-glass-howto.md", Category: categoryOperate},
	{Source: "guide/tacacs.md", Category: categorySecure},
	{Source: "guide/operator-access-rbac.md", Category: categorySecure},
	{Source: "guide/traffic-usage.md", Category: categoryObserve},
	{Source: "guide/terminal-demonstrations.md", Category: categoryObserve},
	{Source: "guide/vrrp.md", Category: categoryRouting},
	{Source: "guide/vpp.md", Category: categoryServices},
	{Source: "guide/dataplane-features.md", Category: categoryServices},
	{Source: "guide/appliance.md", Category: categoryPlatform},
	{Source: "guide/ze-install.md", Category: categoryPlatform},
	{Source: "guide/ubuntu-build-install.md", Category: categoryPlatform},
	{Source: "performance.md", Category: categoryObserve},
	{Source: "research/vpp-deployment-reference.md", Category: categoryServices},
	{Source: "research/bird-source-comparison.md", Category: categoryRouting},
	{Source: "research/freertr/README.md", Category: categoryPlatform},
	{Source: "research/frr-source-comparison.md", Category: categoryRouting},
	{Source: "research/osvbng-source-comparison.md", Category: categoryPlatform},
	{Source: "research/teraplane-source-comparison.md", Category: categoryPlatform},
	{Source: "research/vyos-source-comparison.md", Category: categoryPlatform},
	{Source: "architecture/command-ownership.md", Category: categoryAutomate},
	{Source: "architecture/route-selection.md", Category: categoryRouting},
	{Source: "architecture/system-architecture.md", Category: categoryPlatform},
	{Source: "architecture/testing/ci-format.md", Category: categoryObserve},
	{Source: "contributing/documentation-testing.md", Category: categoryObserve},
	{Source: "contributing/rfc-implementation-guide.md", Category: categoryRouting},
	{Source: "contributing/testing.md", Category: categoryObserve},
	{Source: "features/srv6.md", Category: categoryRouting},
	{Source: "glossary.md", Category: ""},
	{Source: "guide/add-path.md", Category: categoryRouting},
	{Source: "guide/ai-agent.md", Category: categoryAutomate},
	{Source: "guide/api.md", Category: categoryAutomate},
	{Source: "guide/bgp-peering.md", Category: categoryRouting},
	{Source: "guide/bgp-policy.md", Category: categoryRouting},
	{Source: "guide/bgp-resilience.md", Category: categoryRouting},
	{Source: "guide/bgp-role.md", Category: categoryRouting},
	{Source: "guide/chaos-testing.md", Category: categoryObserve},
	{Source: "guide/cli.md", Category: categoryOperate},
	{Source: "guide/config-archive.md", Category: categoryOperate},
	{Source: "guide/configuration.md", Category: categoryOperate},
	{Source: "guide/debugging-tools.md", Category: categoryObserve},
	{Source: "guide/developer-setup.md", Category: categoryPlatform},
	{Source: "guide/environment-variables.md", Category: categoryOperate},
	{Source: "guide/fleet-config.md", Category: categoryAutomate},
	{Source: "guide/fleet-interface.md", Category: categoryAutomate},
	{Source: "guide/gnmi.md", Category: categoryAutomate},
	{Source: "guide/graceful-restart.md", Category: categoryRouting},
	{Source: "guide/healthcheck.md", Category: categoryObserve},
	{Source: "guide/lifecycle.md", Category: categoryOperate},
	{Source: "guide/logging.md", Category: categoryObserve},
	{Source: "guide/looking-glass.md", Category: categoryOperate},
	{Source: "guide/mcp/chaos.md", Category: categoryObserve},
	{Source: "guide/mcp/elicitation.md", Category: categoryAutomate},
	{Source: "guide/mcp/overview.md", Category: categoryAutomate},
	{Source: "guide/mcp/remote-access.md", Category: categorySecure},
	{Source: "guide/mpls.md", Category: categoryRouting},
	{Source: "guide/operations.md", Category: categoryOperate},
	{Source: "guide/redistribution.md", Category: categoryRouting},
	{Source: "guide/rsvp-te.md", Category: categoryRouting},
	{Source: "guide/self-update.md", Category: categoryPlatform},
	{Source: "guide/traffic-control.md", Category: categoryServices},
	{Source: "guide/web-interface.md", Category: categoryOperate},
	{Source: "guide/config-deactivate.md", Category: categoryOperate},
	{Source: "guide/config-reload.md", Category: categoryOperate},
	{Source: "guide/container-shell.md", Category: categoryServices},
	{Source: "guide/containers.md", Category: categoryServices},
	{Source: "guide/dns-resolver.md", Category: categoryServices},
	{Source: "guide/mcp/tasks.md", Category: categoryAutomate},
	{Source: "guide/migrating-from-vyos.md", Category: categoryOperate},
	{Source: "guide/operational-reports.md", Category: categoryObserve},
	{Source: "guide/route-policy.md", Category: categoryRouting},
	{Source: "guide/route-reflection.md", Category: categoryRouting},
	{Source: "guide/source-access-lists.md", Category: categorySecure},
	{Source: "guide/ssh-ai-assistant.md", Category: categoryAutomate},
	{Source: "history.md", Category: ""},
	{Source: "plugin-development.md", Category: categoryAutomate},
	{Source: "plugin-development/commands.md", Category: categoryAutomate},
	{Source: "plugin-development/handlers.md", Category: categoryAutomate},
	{Source: "plugin-development/metrics.md", Category: categoryObserve},
	{Source: "plugin-development/protocol.md", Category: categoryAutomate},
	{Source: "plugin-development/schema.md", Category: categoryAutomate},
	{Source: "plugin-development/testing.md", Category: categoryObserve},
	{Source: "why-ze.md", Category: ""},
}

const (
	architectureDirectory = "architecture"
	performanceDirectory  = "performance"
)

// docsDestinationExact names the pages whose public role differs from their
// source family, so neither the source path nor a prefix answers their URL.
var docsDestinationExact = map[string]string{
	"ai-development.md":                         "project/ai-development",
	"architecture.md":                           architectureDirectory,
	"architecture/config/deprecated-options.md": "reference/deprecations",
	"contributing/testing.md":                   "contribute/testing",
	"features.md":                               "reference/feature-status",
	"features/configuration.md":                 "features/bgp-configuration",
	"features/rfc-status.md":                    "reference/rfcs",
	"glossary.md":                               "reference/glossary",
	"guide/developer-setup.md":                  "contribute/developer-setup",
	"guide/configuration.md":                    "guides/configuration-model",
	"guide/health-checks.md":                    "guides/system-readiness",
	"guide/healthcheck.md":                      "guides/bgp-healthcheck",
	"guide/looking-glass-howto.md":              "guides/public-looking-glass",
	"guide/terminal-demonstrations.md":          "demos/terminal",
	"history.md":                                "project/history",
	"performance.md":                            "performance/bgp",
	"plugin-development.md":                     "developers/plugins",
	"research/bird-source-comparison.md":        "compare/source/bird",
	"research/freertr/README.md":                "compare/source/freertr",
	"research/frr-source-comparison.md":         "compare/source/frr",
	"research/osvbng-source-comparison.md":      "compare/source/osvbng",
	"research/teraplane-source-comparison.md":   "compare/source/teraplane",
	"research/vpp-deployment-reference.md":      "architecture/vpp-deployment",
	"research/vyos-source-comparison.md":        "compare/source/vyos",
	"why-ze.md":                                 "project/why-ze",
}

// docsDestinationPrefixes maps a coherent source family to its public family.
// The first match wins, so the order is part of the answer.
var docsDestinationPrefixes = []docsDestinationPrefix{
	{Source: "architecture/", Public: "architecture/"},
	{Source: "contributing/", Public: "contribute/"},
	{Source: sectionFeatures, Public: sectionFeatures},
	{Source: "guide/", Public: "guides/"},
	{Source: "plugin-development/", Public: "developers/plugins/"},
}

// hubPages are the curated collection landing pages, whose sources live
// in the website tree rather than in docs/.
var hubPages = []sitePage{
	{Source: "website/guides/index.md", Dest: "guides/index.html", Desc: "Task-oriented installation, configuration, operation, and troubleshooting guides.", Category: categoryOperate},
	{Source: "website/reference/index.md", Dest: "reference/index.html", Desc: "Generated and lookup-oriented command, configuration, plugin, standards, and feature data."},
	{Source: "website/developers/index.md", Dest: "developers/index.html", Desc: "Plugin SDK documentation and contributor development workflows.", Category: categoryAutomate},
	{Source: "website/demos/index.md", Dest: "demos/index.html", Desc: "Recorded workflows, runnable labs, netlab topologies, and deployment examples.", Category: categoryObserve},
}

// useCasePages are the deployment examples. Their overview is a drawn page
// (drawn_use_cases.go). Each one takes the same eyebrow,
// so the label is stated rather than derived from the destination.
var useCasePages = []sitePage{
	{Source: "website/use-cases/as112/index.md", Dest: "use-cases/as112/index.html", Desc: "Use Ze as an AS112 anycast DNS node inside a network, with peer configs for FRR, BIRD, VyOS, Junos, and Cisco IOS XR.", Category: categoryServices, Journey: journeyUseCase},
	{Source: "website/use-cases/exabgp-migration/index.md", Dest: "use-cases/exabgp-migration/index.html", Desc: "Convert an ExaBGP config and run existing process scripts with Ze.", Category: categoryAutomate, Journey: journeyUseCase},
	{Source: "website/use-cases/bgp-performance/index.md", Dest: "use-cases/bgp-performance/index.html", Desc: "Route-server performance tests with le perf sender, receiver, and JSON reports.", Category: categoryAutomate, Journey: journeyUseCase},
	{Source: "website/use-cases/route-server/index.md", Dest: "use-cases/route-server/index.html", Desc: "Deploy Ze as an IXP route server with member policy, validation, and checks.", Category: categoryRouting, Journey: journeyUseCase},
	{Source: "website/use-cases/transit-edge-rpki/index.md", Dest: "use-cases/transit-edge-rpki/index.html", Desc: "Build a dual-transit Internet edge with RPKI origin validation and tested failover.", Category: categoryRouting, Journey: journeyUseCase},
	{Source: "website/use-cases/flowspec-injection/index.md", Dest: "use-cases/flowspec-injection/index.html", Desc: "Inject and withdraw FlowSpec rules through an authorized workflow with visible state and logs.", Category: categorySecure, Journey: journeyUseCase},
	{Source: "website/use-cases/chaos-tested-peering/index.md", Dest: "use-cases/chaos-tested-peering/index.html", Desc: "Check BGP convergence and recovery with deterministic chaos scenarios.", Category: categoryObserve, Journey: journeyUseCase},
	{Source: "website/use-cases/as-path-topology/index.md", Dest: "use-cases/as-path-topology/index.html", Desc: "Use the Looking Glass AS-path graph to investigate routing visibility and changes.", Category: categoryObserve, Journey: journeyUseCase},
	{Source: "website/use-cases/fttp-cpe/index.md", Dest: "use-cases/fttp-cpe/index.html", Desc: "Deploy Ze as a Linux FTTP CPE with PPPoE, DHCPv6-PD, Router Advertisements, DHCPv4, LAN DNS forwarding, and nftables NAT.", Category: categoryServices, Journey: journeyUseCase},
	{Source: "website/use-cases/site-to-site-vpn/index.md", Dest: "use-cases/site-to-site-vpn/index.html", Desc: "Connect sites with native IKEv2 IPsec over Linux XFRM VTI interfaces or WireGuard tunnels and static routing.", Category: categorySecure, Journey: journeyUseCase},
	{Source: "website/use-cases/igp-edge/index.md", Dest: "use-cases/igp-edge/index.html", Desc: "Run OSPFv2 with BFD or dual-stack IS-IS alongside VRRPv3 first-hop redundancy and uplink tracking.", Category: categoryRouting, Journey: journeyUseCase},
	{Source: "website/use-cases/fleet-management/index.md", Dest: "use-cases/fleet-management/index.html", Desc: "Enroll managed Ze devices to a central TLS hub, push live config changes, and resolve local divergence with audit logs.", Category: categoryAutomate, Journey: journeyUseCase},
	{Source: "website/use-cases/appliance-lifecycle/index.md", Dest: "use-cases/appliance-lifecycle/index.html", Desc: "Build immutable gokrazy Ze appliances, push A/B testboot updates, guard edits with commit confirmed, and back up live ZeFS state.", Category: categoryOperate, Journey: journeyUseCase},
}

// labDetailPages publish two docs/ sources that the manifest does not name,
// under the lab whose architecture they describe. Setting DocRel lets
// rewriteDocLinks resolve relative repository links to published site pages
// or the code host instead of leaving broken relative paths.
var labDetailPages = []sitePage{
	{Source: "docs/labs/l2tp-interop.md", Dest: "labs/l2tp-interop/architecture/index.html", Desc: "Peer-isolated Docker lab details for L2TP, PPP, NCP, and kernel dataplane checks.", Category: categoryServices, Journey: "Lab details", DocRel: "labs/l2tp-interop.md"},
	{Source: "docs/labs/pppoe-interop.md", Dest: "labs/pppoe-interop/architecture/index.html", Desc: "Peer-isolated Docker lab details for Ze PPPoE client interop with accel-ppp.", Category: categoryServices, Journey: "Lab details", DocRel: "labs/pppoe-interop.md"},
}

// comparePages are the comparison pages, whose evidence tables carry the
// citation cells relayoutEvidenceCells lifts onto their own lines.
//
// This is the one declaration of the comparisons, their pages and their order.
// The first row of a Comparison is its entry page, and every later row with the
// same Comparison is one section, in reading order. The links between the
// pages, their labels, the previous and next page and the tables and headings
// each page holds are derived from these rows and their sources
// (comparisonpages.go). Keep Source and Comparison literal in each row: the
// news gate reads them from this file (internal/le/doc/reach/comparison.go).
var comparePages = []sitePage{
	{Source: "website/compare/comparison.md", Dest: "compare/index.html", Desc: "Comparisons between Ze, BGP daemons, and router network operating systems.", Category: categoryRouting},
	{Source: "website/compare/nos.md", Comparison: comparisonNOS, Tab: "Network OS", Dest: "compare/nos/index.html", Desc: "How Ze compares to VyOS, freeRtr, osvbng and Teraplane as router operating systems.", Category: categoryPlatform},
	{Source: "website/compare/nos/routing.md", Comparison: comparisonNOS, Tab: "Routing", Dest: "compare/nos/routing/index.html", Desc: "Routing protocols, VRFs, MPLS and policy routing in Ze, VyOS, freeRtr, osvbng and Teraplane, with the evidence for each finding.", Category: categoryPlatform},
	{Source: "website/compare/nos/interfaces.md", Comparison: comparisonNOS, Tab: "Interfaces", Dest: "compare/nos/interfaces/index.html", Desc: "Interfaces, bridges, bonds, tunnels and data planes in Ze, VyOS, freeRtr, osvbng and Teraplane.", Category: categoryPlatform},
	{Source: "website/compare/nos/security.md", Comparison: comparisonNOS, Tab: labelSecurity, Dest: "compare/nos/security/index.html", Desc: "Firewall, NAT, VPN, authentication and authorization in Ze, VyOS, freeRtr, osvbng and Teraplane, with the evidence for each finding.", Category: categoryPlatform},
	{Source: "website/compare/nos/services.md", Comparison: comparisonNOS, Tab: "Services", Dest: "compare/nos/services/index.html", Desc: "DHCP, DNS, NTP, flow export and other network services in Ze, VyOS, freeRtr, osvbng and Teraplane, with the evidence for each finding.", Category: categoryPlatform},
	{Source: "website/compare/nos/management.md", Comparison: comparisonNOS, Tab: "Management", Dest: "compare/nos/management/index.html", Desc: "CLI, web UI, APIs, commits and rollback in Ze, VyOS, freeRtr, osvbng and Teraplane, with the evidence for each finding.", Category: categoryPlatform},
	{Source: "website/compare/nos/platform.md", Comparison: comparisonNOS, Tab: "Platform", Dest: "compare/nos/platform/index.html", Desc: "Packages, images, updates and appliances of Ze, VyOS, freeRtr, osvbng and Teraplane, with the evidence for each finding.", Category: categoryPlatform},
	{Source: "website/compare/nos/observability.md", Comparison: comparisonNOS, Tab: "Observability", Dest: "compare/nos/observability/index.html", Desc: "Metrics, logs, diagnostics and tests of Ze, VyOS, freeRtr, osvbng and Teraplane, with the evidence for each finding.", Category: categoryPlatform},
	{Source: "website/compare/nos/architecture.md", Comparison: comparisonNOS, Tab: "Architecture", Dest: "compare/nos/architecture/index.html", Desc: "How Ze, VyOS, freeRtr, osvbng and Teraplane are built and extended, with the evidence for each finding.", Category: categoryPlatform},
	{Source: "website/compare/nos/products.md", Comparison: comparisonNOS, Tab: "Products", Dest: "compare/nos/products/index.html", Desc: "Ze, VyOS, freeRtr, osvbng and Teraplane in words, and the source trees this comparison read.", Category: categoryPlatform},
	{Source: "website/compare/bgp.md", Comparison: comparisonBGP, Tab: "BGP daemons", Dest: "compare/bgp/index.html", Desc: "How Ze compares to mature BGP daemons, including current gaps.", Category: categoryRouting},
	{Source: "website/compare/bgp/address-families.md", Comparison: comparisonBGP, Tab: "Address families", Dest: "compare/bgp/address-families/index.html", Desc: "The address families that Ze and other BGP implementations exchange.", Category: categoryRouting},
	{Source: "website/compare/bgp/core.md", Comparison: comparisonBGP, Tab: "Core protocol", Dest: "compare/bgp/core/index.html", Desc: "BGP capabilities, timers, graceful restart and session handling across implementations.", Category: categoryRouting},
	{Source: "website/compare/bgp/policy.md", Comparison: comparisonBGP, Tab: "Policy", Dest: "compare/bgp/policy/index.html", Desc: "Route filters, attribute changes and redistribution across BGP implementations.", Category: categoryRouting},
	{Source: "website/compare/bgp/selection.md", Comparison: comparisonBGP, Tab: "Best path", Dest: "compare/bgp/selection/index.html", Desc: "The criteria each BGP implementation uses to choose a best path.", Category: categoryRouting},
	{Source: "website/compare/bgp/security.md", Comparison: comparisonBGP, Tab: labelSecurity, Dest: "compare/bgp/security/index.html", Desc: "TCP MD5, TCP-AO, GTSM, RPKI and privilege separation across BGP implementations.", Category: categoryRouting},
	{Source: "website/compare/bgp/monitoring.md", Comparison: comparisonBGP, Tab: "Monitoring", Dest: "compare/bgp/monitoring/index.html", Desc: "BMP, MRT, metrics and session status across BGP implementations.", Category: categoryRouting},
	{Source: "website/compare/bgp/api.md", Comparison: comparisonBGP, Tab: "API", Dest: "compare/bgp/api/index.html", Desc: "Command, gRPC, REST and gNMI interfaces of BGP implementations.", Category: categoryRouting},
	{Source: "website/compare/bgp/operations.md", Comparison: comparisonBGP, Tab: "Operations", Dest: "compare/bgp/operations/index.html", Desc: "Route servers, dynamic peers, BFD and shutdown across BGP implementations.", Category: categoryRouting},
	{Source: "website/compare/bgp/management.md", Comparison: comparisonBGP, Tab: "Management", Dest: "compare/bgp/management/index.html", Desc: "Configuration checks, rollback and extensions across BGP implementations.", Category: categoryRouting},
	{Source: "website/compare/bgp/projects.md", Comparison: comparisonBGP, Tab: "Projects", Dest: "compare/bgp/projects/index.html", Desc: "The BGP projects in words, with their test evidence and what each one is for.", Category: categoryRouting},
	{Source: "website/compare/igp.md", Comparison: comparisonIGP, Tab: "OSPF and IS-IS", Dest: "compare/igp/index.html", Desc: "How OSPF and IS-IS in Ze compare with FRR, BIRD, freeRtr, OpenBSD and Holo.", Category: categoryRouting},
	{Source: "website/compare/igp/ospf.md", Comparison: comparisonIGP, Tab: "OSPF", Dest: "compare/igp/ospf/index.html", Desc: "OSPFv2 and OSPFv3 areas, routes, authentication and timers in Ze and five other projects.", Category: categoryRouting},
	{Source: "website/compare/igp/ospf-extensions.md", Comparison: comparisonIGP, Tab: "OSPF extensions", Dest: "compare/igp/ospf-extensions/index.html", Desc: "Segment routing, traffic engineering and other OSPF extensions, with the evidence for each finding.", Category: categoryRouting},
	{Source: "website/compare/igp/isis.md", Comparison: comparisonIGP, Tab: "IS-IS", Dest: "compare/igp/isis/index.html", Desc: "IS-IS levels, metrics, authentication and timers in Ze and five other projects.", Category: categoryRouting},
	{Source: "website/compare/igp/isis-extensions.md", Comparison: comparisonIGP, Tab: "IS-IS extensions", Dest: "compare/igp/isis-extensions/index.html", Desc: "Segment routing, SRv6 and traffic engineering in IS-IS, with the evidence for each finding.", Category: categoryRouting},
	{Source: "website/compare/igp/operations.md", Comparison: comparisonIGP, Tab: "Operation", Dest: "compare/igp/operations/index.html", Desc: "Commands, metrics, SNMP and logs for OSPF and IS-IS in Ze and five other projects.", Category: categoryRouting},
	{Source: "website/compare/igp/projects.md", Comparison: comparisonIGP, Tab: "Projects", Dest: "compare/igp/projects/index.html", Desc: "Licenses, languages and releases of the OSPF and IS-IS projects.", Category: categoryRouting},
}

// qualityPages describe how Ze checks itself.
var qualityPages = []sitePage{
	{Source: "website/quality/quality.md", Dest: "quality/index.html", Desc: "How Ze checks code quality with unit tests, functional scenarios, QEMU, fuzzing, gomu mutation testing, and release checks.", Category: categoryObserve},
	{Source: "website/quality/functional-ci.md", Dest: "quality/functional-ci/index.html", Desc: "How to write and run Ze functional .ci tests.", Category: categoryObserve},
	{Source: "website/quality/browser-editor.md", Dest: "quality/browser-editor/index.html", Desc: "How to write and run Ze browser .wb tests and editor .et tests.", Category: categoryObserve},
	{Source: "website/quality/unit-fuzz-mutation.md", Dest: "quality/unit-fuzz-mutation/index.html", Desc: "How to write and run Ze unit tests, fuzz targets, and gomu mutation checks.", Category: categoryObserve},
	{Source: "website/quality/qemu-interop-release.md", Dest: "quality/qemu-interop-release/index.html", Desc: "How to run Ze QEMU tests, interop labs, deployment checks, performance tests, and release checks.", Category: categoryObserve},
	{Source: "website/quality/verify-debugging.md", Dest: "quality/verify-debugging/index.html", Desc: "How ze verify, failure routing, traces, and debug logging work.", Category: categoryObserve},
}

// oneShotPages are the pages the retired build rendered one call each, rather
// than through a family list. Two of them read the repository's own root
// documents, which is why the source paths here are not all under website/.
var oneShotPages = []sitePage{
	{
		Source:  "website/contribute/contribute.md",
		Dest:    "contribute/index.html",
		Desc:    "How to contribute to Ze: the CLA, how the project is funded, and where to start.",
		Journey: journeyCommunity,
	},
	{
		Source: "website/contribute/guide.md",
		Dest:   "contribute/guide/index.html",
		Desc:   "The practical side of contributing to Ze: how work gets in, how to build, and what a good change looks like.",
	},
	{
		Source: "website/docs/docs.md",
		Dest:   "docs/index.html",
		Desc:   "All Ze documentation, organized by what you are trying to do: learn, do, look up, and understand.",
	},
	{
		Source:  "website/faq/faq.md",
		Dest:    "faq/index.html",
		Desc:    "The questions people ask before they spend time on Ze, answered honestly.",
		Journey: labelFAQ,
	},
	{
		Source: "website/license/license.md",
		Dest:   "license/index.html",
		Desc:   "Ze is free software under the GNU Affero General Public License v3.",
	},
	{
		Source: "website/legal/legal.md",
		Dest:   "legal/index.html",
		Desc:   "Who owns Ze and runs this website, and how to contact him.",
	},
	{
		Source: "CODE_OF_CONDUCT.md",
		Dest:   "code-of-conduct/index.html",
		Desc:   "The code of conduct for the Ze community.",
	},
	{
		Source:   "SECURITY.md",
		Dest:     "security/index.html",
		Desc:     "How to report a security vulnerability in Ze, what is in scope, and what to expect.",
		Category: categorySecure,
	},
}
