# Architecture Documentation

Parent: [Ze Documentation](../README.md)

Architecture documents describe how the current implementation is wired. Prefer source-anchored documents here over historical research notes when checking behavior.

## Core Map

| Topic | Document | Code anchor |
|-------|----------|-------------|
| One-page overview | [../architecture.md](../architecture.md), [overview.md](overview.md) | `internal/component/engine/`, `cmd/ze/hub/` |
| Core design | [core-design.md](core-design.md) | BGP, plugin, config, and engine packages |
| System architecture | [system-architecture.md](system-architecture.md), [hub-architecture.md](hub-architecture.md), [hub-api-commands.md](hub-api-commands.md) | Hub startup and subsystem wiring |
| Plugin manager wiring | [plugin-manager-wiring.md](plugin-manager-wiring.md), [command-ownership.md](command-ownership.md) | `internal/component/plugin/` |
| Subsystem wiring | [subsystem-wiring.md](subsystem-wiring.md), [protocol-skeleton.md](protocol-skeleton.md) | Registered components and plugin server wiring |
| Config design | [config/](config/README.md), [storage-backends.md](storage-backends.md), [zefs-format.md](zefs-format.md) | `internal/component/config/` and YANG modules |
| API and IPC | [api/](./api/README.md), [exabgp-bridge.md](exabgp-bridge.md) | `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, command schemas |
| BGP wire format | [wire/](wire/README.md), [encoding-context.md](encoding-context.md), [update-building.md](update-building.md), [update-cache.md](update-cache.md) | `internal/core/bgp/attribute/`, `message/`, `wireu/` |
| Route and RIB behavior | [route-selection.md](route-selection.md), [route-types.md](route-types.md), [rib-transition.md](rib-transition.md), [forked-route-install.md](forked-route-install.md), [static-routes.md](static-routes.md) | `internal/core/rib/`, `internal/component/bgp/plugins/rib/` |
| Pools, buffers, and congestion | **Which pool to use: [Choosing a pool](buffer-architecture.md#choosing-a-pool).** [pool-architecture.md](pool-architecture.md), [pool-architecture-review.md](pool-architecture-review.md), [buffer-architecture.md](buffer-architecture.md), [message-buffer-design.md](message-buffer-design.md), [forward-congestion-pool.md](forward-congestion-pool.md), [congestion-industry.md](congestion-industry.md), [textbuf-string-building.md](textbuf-string-building.md) | `internal/component/bgp/attrtable/`, `internal/core/blockpool/`, `internal/core/bufpool/`, `internal/core/textbuf/` |
| Performance and density | [perf-round-3.md](perf-round-3.md), [update-density-analysis.md](update-density-analysis.md), [vpp-host-tuning.md](vpp-host-tuning.md), [vpp-direct-start.md](vpp-direct-start.md) | Hot-path benchmarks, host tuning, and starting VPP from the ze binary |
| Module tiers and references | [module-tiers.md](module-tiers.md), [design-refs-map.md](design-refs-map.md), [linux-limitations.md](linux-limitations.md), [rfc-may-decisions.md](rfc-may-decisions.md), [site-facts.md](site-facts.md), [third-party-credits.md](third-party-credits.md) | `internal/le/arch/tier/`, `internal/core/`, `internal/component/`, `internal/plugins/` |
| Web and UI | [web-interface.md](web-interface.md), [web-components.md](web-components.md), [web-workbench-pages.md](web-workbench-pages.md), [chaos-web-dashboard.md](chaos-web-dashboard.md) | `internal/component/web/` |
| Fleet management | [fleet-interface.md](fleet-interface.md), [fleet-interface-history.md](fleet-interface-history.md), [fleet-config.md](fleet-config.md), [fleet-alarms.md](fleet-alarms.md) | `internal/component/web/fleetui/`, `internal/component/managed/` |
| Testing architecture | [testing/](testing/README.md) | `internal/test/cli/*.go`, `internal/test/`, `test/` |
| Development tooling | [le-tooling.md](le-tooling.md), [le/](le/README.md) | `internal/le/` |
| Homepage router lab build | [third_party/](./third_party/README.md) | `third_party/unkernel/` |
| Session and signal behavior | [behavior/](behavior/README.md) | `internal/component/bgp/fsm/`, `internal/plugins/signal/` |
| BGP plugin behavior | [bgp/](bgp/README.md), [irr-owner.md](irr-owner.md), [address-group-owner.md](address-group-owner.md), [mrt.md](mrt.md) | `internal/component/bgp/plugins/`, `internal/component/bgp/reactor/`, `internal/plugins/addressgroup/` |
| Local RIB internals | [rib/](rib/README.md) | `internal/core/rib/locrib/`, `internal/core/bgp/nlri/nlrisplit/` |
| Protocol edge cases | [edge-cases/](edge-cases/README.md) | `internal/component/bgp/` |
| Route metadata keys | [meta/](meta/README.md) | `internal/component/bgp/plugins/role/` |
| IGP routing protocols | [isis/](isis/README.md), [ospf/](ospf/README.md), [bfd.md](bfd.md) | `internal/plugins/isis/`, `internal/plugins/ospf/`, `internal/component/bfd/` |
| MPLS label switching | [mpls/](mpls/README.md), [ldp/](ldp/README.md), [rsvpte/](rsvpte/README.md), [fib/](fib/README.md) | `internal/component/mpls/`, `internal/plugins/ldp/`, `internal/plugins/rsvpte/`, `internal/plugins/fib/` |
| First-hop redundancy | [vrrp/](vrrp/README.md) | `internal/plugins/vrrp/` |
| IKE and IPsec | [ike/](ike/README.md) | `internal/component/ike/` |
| Subscriber access | [l2tp/](l2tp/README.md) | `internal/component/l2tp/` |
| Interfaces | [iface/](iface/README.md) | `internal/component/iface/` |
| Firewall | [firewall/](firewall/README.md) | `internal/component/firewall/`, `internal/plugins/firewall/` |
| GTSM (RFC 5082) | [gtsm.md](gtsm.md) | `internal/component/gtsm/` |
| Policy routing | [policyroute/](policyroute/README.md) | `internal/plugins/policyroute/` |
| Traffic control and accounting | [traffic/](traffic/README.md), [observation-feed.md](observation-feed.md) | `internal/plugins/traffic/`, `internal/plugins/trafficusage/`, `internal/core/stats/` |
| Flow export | [flowexport/](flowexport/README.md) | `internal/plugins/flowexport/` |
| Anomaly and DDoS response | [anomaly/](anomaly/README.md), [ddos/](ddos/README.md) | `internal/plugins/anomaly/`, `internal/plugins/ddos/` |
| Containers | [container/](container/README.md) | `internal/plugins/container/` |
| DNS and external resolution | [dns/](dns/README.md), [resolve.md](resolve.md) | `internal/core/dnsserver/`, `internal/plugins/as112/`, `internal/plugins/geodns/`, `internal/component/resolve/` |
| Diagnostics and health | [diagnostics/](diagnostics/README.md), [doctor-and-health-checks.md](doctor-and-health-checks.md), [show-enricher.md](show-enricher.md) | `internal/core/crashlog/`, `internal/core/procfs/`, `internal/plugins/diag/` |
| Host hardware | [host/](host/README.md) | `internal/component/host/`, `internal/plugins/host/` |
| Storage health | [storage/](storage/README.md) | `internal/component/storage/`, `internal/core/smart/` |
| Appliance, install, and update | [appliance/](appliance/README.md), [appliance-serial-login.md](appliance-serial-login.md) | `internal/appliance/`, `internal/install/disk/`, `cmd/ze-installer/` |
| Provisioning services | [provisioning/](provisioning/README.md) | `internal/plugins/dhcpserver/`, `internal/plugins/tftpserver/`, `internal/plugins/imageserver/` |
| AAA, PKI, and SSH | [aaa-tacacs.md](aaa-tacacs.md), [pki/](pki/README.md), [ssh/](ssh/README.md) | `internal/component/aaa/`, `internal/component/pki/`, `internal/component/ssh/` |
| MCP server | [mcp/](mcp/README.md) | `internal/component/mcp/` |
| SSH AI assistant | [ai-assistant.md](ai-assistant.md) | Implemented (`ze_ai`, default-on), `internal/component/cli/sshclient/`, `internal/component/ssh/` |
| Plugin boundaries and RIB storage | [plugin/](plugin/README.md) | `internal/component/plugin/`, `pkg/ze/` |
| Plugin test tools | [debugging/](debugging/README.md) | `internal/component/plugin/cli/`, `internal/test/plugins/` |
| CLI surface | [cli/](cli/README.md) | `cmd/ze/`, `internal/component/command/` |
| Memory lifetime contracts | [memory/](memory/README.md) | `internal/core/memguard/` |
| Decisions | [decisions/](decisions/README.md) | Decision records tied to current implementation |

## Page format

A design page is any page a source file's `// Design:` header names. Thomas's
decisions about the subject such a page documents are written on that page,
in one section, and nowhere else: no separate register of decisions exists.
The header is the link an agent already follows from the file it edits, so a
decision written there is one an agent meets before the edit.

| Element | Rule |
|---------|------|
| Heading | `## Design decisions`, a whole line, at most once per page. A heading shown inside a fenced code block is not the section |
| Table | One table under the heading, its columns `Decision`, `It forbids`, `Source`, `Date`, in that order, with a separator row under them. The section ends at the next heading of level one or two |
| Decision | The decision as Thomas stated it, about this page's subject. Never empty |
| It forbids | What a design must not do because of it: the shape a reviewer checks a diff against. Never empty |
| Source | One or more entries, separated by commas: a path from the repository root of the record holding his words (never under `tmp/`), a commit id of 7 to 40 hex digits, or `ai/META-DECISIONS.md "<section heading>"`. Every entry must resolve |
| Date | The day he made the decision, `YYYY-MM-DD` |
| No decision recorded | The page carries no such section. An empty table is never written: it would claim that no decision binds the page, which nobody can know |
| Generated pages | A page a generator writes (a rendered rule) carries none; its decisions go to the page its generator reads |

A row is added freely, by the main session, in the turn Thomas states the
decision. A row is changed or removed only with him: through an approved
`departs` row of a spec, or through `./le commit create ... decision-change
"<his words>"` run from his terminal, which records
`Decision-changed: <page>: <his words>` in the commit.

A spec cites a row by its page and a few words of the row, never by a copy of
it, and quotes the row in full only where its argument needs the words, as a
departure does. The design judge, not the tooling, checks each citation
against the row as the page now writes it (`docs/contributing/spec-workflow.md`,
"The judge").

`./le doc consistency` judges the section on every page a `// Design:` header
names: a row breaking a rule above, a repeated heading, a section with no row
or the wrong columns are `design-decisions` errors naming the page and the
row, and a header naming a `.md` page that does not exist is a `design-refs`
error naming the file and its header line. Tree-wide these are reds owed at
release. The same judgment runs as a change-set check of `./le commit create`
(`docs/contributing/committing.md`), which refuses a commit for:

- a malformed row or section shape problem it adds;
- a newly added `## Design decisions` row placed on a non-design page under `docs/features/` or `docs/guide/` (the pre-edit hook and `./le spec design documents` ignore `<!-- source: -->` anchors outside `docs/architecture/`, so new rulings belong on a `docs/architecture/` design page);
- a shipped Go or YANG file (one of the product trees `shippedSourceRoots` lists: the code of the shipped programs and every tree of this repository they import, excluding `*_test.go`, `testdata/`, and generated Go files) changed in the same commit as a newly added `## Design decisions` row when that file is bound to none of those decision pages via a `// Design:` header (for Go) or a `<!-- source: -->` anchor on a `docs/architecture/` page (for Go and YANG);
- a row present at its parent that it changes or removes without Thomas's admission.

It refuses nothing the section already held; adding a well-formed, bound row on
a `docs/architecture/` page and reordering rows need nobody.
<!-- source: internal/le/doc/consistency/decisions.go -- ParseDecisions, JudgeDecisionRow, checkDesignDecisions -->
<!-- source: internal/le/doc/consistency/consistency.go -- checkDesignRefs, designHeader -->
<!-- source: internal/le/doc/consistency/decisionschange.go -- judgeDecisionRows, LostDecisions -->
<!-- source: internal/le/doc/consistency/decisionsbinding.go -- shippedSourceRoots, isNotDecisionPage, unboundDecisionSources, sourceAnchorPaths -->

A design page also holds what was observed about its subject: what a unit, a
board or an upstream program does. Such a fact is written in a section of its
own when research or design finds it, before the spec that rests on it is
judged, so implementation and later designs find it without repeating the
research. The page may carry the section before any source file's `// Design:`
header names it, because the fact comes before the code.

| Element | Rule |
|---------|------|
| Heading | `## Facts`, a whole line, at most once per page. A heading shown inside a fenced code block is not the section |
| Table | One table under the heading, its columns `Fact`, `Source`, `Status`, `Date`, in that order, with a separator row under them. The section ends at the next heading of level one or two |
| Fact | One observed statement about this page's subject. Never empty |
| Source | Where the fact was observed, one or more entries separated by commas. Each entry is one of three: an external source, written as an `http://` or `https://` URL with a host, a space, the revision read, a space, and the file or function (`https://github.com/opencomputeproject/onie 2024.08 installer/exec_installer run_installer`); a commit id of 7 to 40 hex digits that this repository holds; or a path from the repository root, optionally followed by a space and a function name, that resolves to a file or directory of the checkout and is never under `tmp/`. A bare upstream file name is none of these. Never empty |
| Status | `verified: <how it was verified>` or `unverified: <what settles it>`. The text after the colon is never empty |
| Date | The day the fact was observed or last verified, `YYYY-MM-DD` |
| No fact recorded | The page carries no such section. An empty table is never written |

A fact has no owner gate. Whoever holds new evidence corrects the row, with a
new Source and Date, or removes a row the evidence shows wrong. The citation
takes the place of the gate: a spec that rests on a fact cites it as a row of
its `## Design documents` table, Section `Facts`, with the Fact cell, whole,
as its binding statement and the verdict `agrees`. A corrected or removed fact
then equals no Fact cell of the page, `./le spec design check` reports the
spec, and the spec is revised and judged again. A cited fact whose Status is
`unverified` is quoted under the spec's `### Choices for Thomas`.

`./le doc consistency` judges the section on every page under
`docs/architecture/`, whether or not a `// Design:` header names it, and on
every other page a header names: a row breaking a rule above, a repeated
heading, a section with no row or the wrong columns are `facts` errors naming
the page and the row. The same judgment runs as a change-set check of
`./le commit create` over the pages under `docs/` a commit carries, which
refuses a commit for a malformed row it adds or changes and for a shape
problem it adds, and for nothing else: changing or
removing a well-formed row needs nobody.
<!-- source: internal/le/doc/consistency/facts.go -- ParseFacts, JudgeFactRow, checkFacts -->
<!-- source: internal/le/doc/consistency/factschange.go -- judgeFactRows -->
<!-- source: internal/le/spec/design/check.go -- judgeRow, quoteProblems -->

## Reading Order

1. Start with [../architecture.md](../architecture.md) for the current component map.
2. Read [core-design.md](core-design.md) for the detailed implementation model.
3. Move into the topic directory that matches the package you are changing.
4. Use source anchors in the document to verify claims against code.
