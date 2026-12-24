# Workbench Domain Pages

The workbench shell and its reusable components give the operator a table,
detail and form framework. The domain pages are the content: purpose-built Go
builders that join operational state with configuration. `web-interface.md`
covers the shell and the URL scheme, `web-components.md` covers the component
library.

<!-- source: internal/component/web/workbench_pages.go -- page dispatch -->
<!-- source: internal/component/web/page_workbench_generic.go -- generic system and service dispatch -->

## Why builders and not a generic YANG renderer

Every domain page merges data a generic renderer cannot reach: link state and
counters from the iface backend, applied firewall state from the kernel
backend, config from the YANG tree. A generic list renderer can only show one
of those sources.

Each section has a dispatch function that owns its own path stripping and its
default page, rather than one flat switch in the workbench handler.

## Interfaces and IP

<!-- source: internal/component/web/page_interfaces.go -- interface table, detail, counters, type filter -->
<!-- source: internal/component/web/page_ip_addresses.go -- cross-interface address table, NetworkFromCIDR -->
<!-- source: internal/component/web/page_ip_routes.go -- kernel route table -->
<!-- source: internal/component/web/page_ip_dns.go -- DNS form -->
<!-- source: internal/component/web/page_traffic.go -- traffic table -->

- One `buildInterfaceTableData` serves every type view through a `?type=`
  query parameter and `matchesTypeFilter`, instead of one handler per type.
  The left nav still shows a link per type.
- A VLAN is matched by `VlanID > 0`, not by a type string. A VLAN
  subinterface reports its parent's type, so the type string is never "vlan".
  Matching on a property is more reliable than matching on a name.
- `matchesTypeFilter` lists every tunnel encapsulation explicitly (gre,
  gretap, ip6gre, ip6gretap, ipip, sit, ip6tnl, wireguard). A new tunnel kind
  in the iface package must be added here, or it disappears from the Tunnel
  view.
- A configured interface has the kind of its config entry in the list, live or not.
  Only a device that the config does not have gets its kind from its kernel link type:
  the kernel reports a cross-connect port as a veth. Each port of a cross-connect is
  a row, with the MTU of the pair. The cross-connect itself has no row
  (`normalizeInterfaceInfo`, `collectConfiguredInterfaces`).
- The interface detail page shows live state. It falls back to the configured
  entry only where no live state exists: no backend is loaded, or the backend
  holds no such device (`iface.ErrInterfaceNotFound`), the same entry the list
  marks `configured`. Any other read failure, an address dump included,
  renders the error and `ze show interface <name>`, never config presented as
  live state (`interfaceDetailInfo`).
- The interface list merges live state with the configured entries. It lists
  the configured entries alone only when no backend is loaded
  (`iface.ErrNoBackendLoaded`). Any other failed live read renders the error
  and `ze show interface` instead of the table: listing the configured entries
  for it marked every one `configured` and dropped every live-only device, with
  no sign the read had failed (`interfaceListInfos`).
- Routes are capped at 1000 rows and the cap is passed to `ListKernelRoutes`,
  so the limit is applied server-side. A full-table box holds 900k routes and
  rendering them as HTML exhausts the browser.
- The routes table is that of one network instance. `?instance=<name>` names it, and
  the select in the toolbar (`WorkbenchTableChoice`) sends it and keeps the
  `protocol` and `prefix` filters. The names can be those of customers, so
  `readableInstances` asks the authorizer for `show network instance`, for
  `show route`, and for a deny entry on the full line
  `show network instance <name> route`. With no authorizer it offers none. One text
  answers a name the user may not read and a name that does not exist, and neither
  one causes a read.
- A failed route read shows its cause and a command in the table, never "No routes found", which
  would say that the router has no route.
- Counters refresh with HTMX polling (`hx-trigger="every 3s"`), not SSE. The
  refresh is a GET returning a small HTML fragment, and SSE would add
  connection management for no gain.
- DNS resolver config is one object, so it renders as a singleton form rather
  than a table. Static name servers list the `system name-server` keys in
  operator-written order whether or not `source-address` is set; each entry's
  `source-address` is edited on `/show/system/name-server/<address>/`.
- The counter table renders "not available" only where no live counters
  exist: no backend is loaded, or the backend holds no such device (a
  configured interface not yet created). Any other failed counter read, a
  link the kernel answered without counters included, renders the failure and
  `ze show interface <name>` instead: shown as "not available" it read as a
  device with no counters and hid the failure (`interfaceCounterStats`).

## BGP

<!-- source: internal/component/web/page_bgp_peers.go -- collectPeers, table, row tools, peerContextPath -->
<!-- source: internal/component/web/page_bgp_groups.go -- collectGroups -->
<!-- source: internal/component/web/page_bgp_families.go -- cross-peer family aggregation -->
<!-- source: internal/component/web/page_bgp_policy.go -- collectPolicies, policyFilterListNames -->
<!-- source: internal/component/web/workbench_pages.go -- renderPageContent -->
<!-- source: internal/component/web/workbench_sections.go -- selectChild -->
<!-- source: internal/component/web/page_bgp_summary.go -- summary table -->

- `collectPeers` walks both `bgp/peer` and `bgp/group/*/peer` and merges them
  into one table with a Group column. A third peer location, for example
  dynamic peers, must be added to this function explicitly.
- Row actions post `tool_id` and `context_path` to `/tools/related/run`. The
  server resolves the command from the YANG `ze:related` annotation, so the
  browser never builds a command string. A peer with a remote address gets
  two such tools. Detail runs `peer-detail` (`show bgp peer | limit name <name>`)
  with the configured peer name. The YANG annotations for Capabilities
  and Statistics use the same name, even when peers share a remote address.
  Teardown runs `peer-teardown` after the server asks for confirmation.
  The answer opens in the tool overlay.
  <!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-detail, peer-capabilities, peer-statistics, peer-teardown -->
- A peer has no detail panel of its own, unlike an interface
  (`/show/iface/detail/<name>`): `/show/bgp/peer/<name>/` is the peer's YANG
  view, where Edit leads, so the Detail tool is how the table shows a peer's
  live state.
- The filters page (`/show/policy/`) reads the top-level `policy` root, where
  filters live beside policy routing's `policy route`. It lists only the lists
  the merged schema marks `ze:filter` (`policyFilterListNames`), so a filter
  type a plugin augments in appears with its plugin and `route` never does. A
  row links to `/show/policy/<type>/<name>/`, and every deeper path, policy
  routing's included, falls through to the generic YANG view. The Policy
  section of the navigation lights up for every path under `policy`.
- The Peers and Summary pages read the lowercase session FSM in `state` from
  `show bgp peer`. `peerFlagFromState` shows a green E for Established, a red I for
  Idle and a red A for Connect, Active, OpenSent and OpenConfirm. With no
  live row, an enabled peer shows a green C for Configured. A disabled peer
  shows a grey D.
- The peer row tools send the canonical escaped schema-token path in
  `context_path` (`peerContextPath`); templ escapes its JSON attribute. Named links in peer, group,
  policy, user, sysctl and firewall tables use that same path transport, while
  firewall table and chain query filters use query escaping. Punctuation in a
  key never becomes an additional path segment or query parameter.

## Firewall

<!-- source: internal/component/web/page_firewall.go -- tables, chains, rules, sets, connections -->

- Five sub-pages sit behind a path dispatcher, not tabs on one page, which
  matches the left nav and lets a table row link into a filtered chain or rule
  view. Drill-down uses query parameters (`?table=X&chain=Y`), so the back
  button and bookmarks work.
- The tables, chains, rules and sets pages read `firewall.LastApplied()`, an
  immutable atomic snapshot, and never re-parse the config tree. That state is
  the applied one, not the operator's draft: a pending edit appears after
  commit. Display names strip
  the kernel `ze_` prefix.
- Counters are joined at collect time from `GetBackend().GetCounters()`, keyed
  by term name, and show "-" when no backend is loaded.
- `matchSummary` and `actionSummary` are exhaustive type switches over 18 match
  types and 23 action types, with a `%T` fallback. A new match or action type
  then shows its type name instead of vanishing from the rule display.
- Empty states differ by context: "no rules in chain X" against "no rules
  configured", depending on whether a filter is active.
- The connections page explicitly says live connection details are unavailable.
  Ze has no shared producer for connection tuples yet, so this page cannot
  distinguish an empty table from an unobserved one. Its CLI link points to
  `/cli`; `show system conntrack` provides the existing aggregate tracking
  status. It does not provide the missing per-connection table.

<!-- source: internal/component/web/page_firewall.go -- buildFirewallConnectionsTableData -->
<!-- source: internal/component/web/component_workbench_table.templ -- workbenchTable -->

## System, services and L2TP

<!-- source: internal/component/web/page_system.go -- identity, users, resources, host, sysctl -->
<!-- source: internal/component/web/page_services.go -- seven service forms and config path helpers -->
<!-- source: internal/component/web/page_l2tp.go -- L2TP workbench tables -->

- `getConfigValue` and `getConfigListItems` read a slash-separated config path,
  so a service form is a list of field definitions and paths. The helper walks
  containers, not lists, and returns an empty string for a missing container.
  That is correct for optional config and it means a typo in a path produces
  empty values rather than an error.
- The L2TP configuration form takes the description of every field from the
  YANG node that declares it, through `schemaDescription` and the loaded
  schema. The page holds the name, the label and the field type of a leaf, and
  no description text of its own, so the web form and `ze config` give the
  operator one account of a leaf. A page rendered with no schema shows no
  description rather than an invented one. The other service forms still write
  their descriptions as literals.
- Every dropdown of a form starts with a blank choice, `not set`, which names
  the schema's default when the page gives one: `not set (default operational)`.
  An unset leaf has an empty `Value` and its default goes in `Default`, never in
  `Value`: the form submits every field, so a default or a first option selected
  for the operator would be configured by a save of any other field. The save
  reads the blank choice as it reads an emptied text field: it deletes the leaf
  when it is set and stages nothing when it is not. A configured value outside
  the schema's options stays selected (`formFieldBlankLabel`,
  `formFieldOptions`). A text or number field follows the same rule: an unset
  leaf draws an empty field.
- A toggle of a form is the same dropdown with the choices `true` and `false`,
  so it has the three states of the config editor's boolean control: true, false
  and not set. `renderConfigForm` reads the default of each toggle from the
  schema, through the lookup the save uses, so a page declares no default.
  <!-- source: internal/component/web/workbench_form.go -- formFieldBlankLabel, formFieldOptions, renderConfigForm -->
  <!-- source: internal/component/web/handler_config_form.go -- parseConfigFormFields -->
  <!-- source: internal/component/web/editor.go -- ApplyFormEdits -->
- One file per navigation section, not one file per page. These pages are small
  forms and tables with no complex logic.
- Sensitive fields (shared secrets, tokens, TLS keys) use the password field
  type, so the browser masks them. The values still come from the config tree.
- The users page reads profiles through both `GetList` and `GetListOrdered`,
  because a YANG leaf-list may be stored as a map or as an ordered list
  depending on the loader. The ordered result wins when it is non-empty.
- The service dispatch keys on the top-level path segment (`ssh`, `telemetry`),
  not on a `/services/` prefix, because the service schemas sit at different
  places in the config tree.
- The TACACS+ form (`buildTACACSFormData`) has no block-level `source-address`
  field because `source-address` belongs on each `server` entry; its server
  list description directs operators to `/show/system/authentication/tacacs/server/<address>/`.
  `TestServiceFormFieldsResolve` renders every workbench form and verifies each
  posted `field:` name resolves in the compiled schema.
- The MCP form (`buildMCPFormData`) includes `oauth-source-address`
  (`<ip | auto | listener>`) and `oauth-source-listener` beside
  `oauth-authorization-server` for the authorization server's outbound source.
- The resources page reads `runtime.ReadMemStats` directly, because the page
  runs in the web server process.

## L2TP management UI

<!-- source: internal/component/web/handler_l2tp.go -- session list, detail, CQM samples, SSE, disconnect -->

The workbench L2TP tables at `/show/l2tp/` do not replace `handler_l2tp.go` at
`/l2tp/`, which serves JSON content negotiation, SSE streaming and the
disconnect action. Both read `l2tp.LookupService().Snapshot()`, and the
workbench session rows link to the original detail path because that page holds
the richer view.
Both lists display the bound listener beside the tunnel/session coordinates.
Their detail links retain those coordinates and the snapshot's immutable
reference as escaped `tunnel-id`, `listener` and `expected-id` query values.
Workbench row keys use those complete links, keeping equal wire coordinates
on different listeners distinct. Its Disconnect action opens that same
original's reason/cause form, rather than posting an incomplete request.

The detail handler captures one original session and uses that capture for
both its snapshot and event history. It rejects an ambiguous numeric SID and
does not perform a second SID lookup that could select a replacement. Event
JSON carries the complete original `subscriber-id`; an absent formatting
reference remains omitted. Login sample/SSE views keep their existing login
scope.
Recognized detail filters are parsed once before capture: the local tunnel
ID, bound listener endpoint and immutable original reference. Missing optional
filters preserve a unique interactive SID lookup. Malformed, repeated and
empty filters refuse before any capture or history read. An old list link
naming an ended original refuses instead of displaying a same-label successor.

<!-- source: internal/component/web/handler_l2tp.go -- handleL2TPDetail -->
<!-- source: internal/component/l2tp/session_capture.go -- SessionEvents -->

- The CQM chart feed is a per-connection `time.Ticker` at the bucket interval,
  not an EventBroker broadcast. A CQM feed is per login, so broadcasting it
  would leak one subscriber's data to another and waste bandwidth.
- Disconnect submits `clear l2tp session id <sid> expected-id <birth> actor
  <user> reason <text> cause <code>` through the existing command dispatcher.
  The form retains its snapshot's canonical immutable Birth in `expected-id`;
  a page without that reference disables its button and asks for a refresh.
  The HTTP boundary refuses missing or malformed references before dispatch.
  The command owner parses that reference into its typed Birth filter, captures
  the original row, and uses it for both audit and physical teardown. A stale
  guard refuses before either action; local success requires the original
  cleanup receipt. Authorization is enforced
  once at the CLI layer, and the `clear` prefix is already denied to the
  read-only profile, so the web path needed no authorization change.
- The destructive L2TP commands were moved from a top-level `l2tp` noun to an
  augment of the `clear` verb. ze CLI grammar puts the verb first and the noun
  second.
- The arguments are keyword-prefixed (`reason <text...>`, `cause <code>`), not
  positional, so a later argument does not break an existing caller.
- Chart colors are CSS custom properties read through `getComputedStyle`, so a
  theme change reaches the charts with no JavaScript change.

## Tools, logs and dashboard

<!-- source: internal/component/web/page_tools.go -- ping, BGP decode, metrics, capture forms -->
<!-- source: internal/component/web/page_logs.go -- live log, warnings, errors -->
<!-- source: internal/component/web/page_dashboard.go -- health and events sub-pages -->

- One handler per tool, not a generic tool page with a parameter. Each tool has
  its own fields, validation and command construction, so the shared code would
  be an abstraction over one case.
- GET renders the form and POST validates and dispatches, at one URL per tool,
  so HTMX can replace the result area alone.
- Every data read goes through the command dispatcher
  (`func(command, username, remoteAddr string) (string, error)`), so the web
  surface has the same authorization as the CLI and the API. No handler calls
  an RPC directly.
- Input is bounded before dispatch: ping count 1 to 100, timeout 1 to 30
  seconds, capture count 1 to 10000, hex-only for BGP decode, and the
  Prometheus name pattern for a metric query. Invalid input never reaches the
  dispatcher.
- All output passes through `normalizeOutput` (ANSI stripping and a 4 MiB cap)
  and then HTML escaping.
- The live log SSE handler delegates to `broker.ServeHTTP`, inheriting the
  connection limit of 100 and the per-client buffer of 16 events.
- Warnings, errors and events are parsed as JSON with a plain-text fallback per
  line. A change to the RPC response format degrades to line rendering instead
  of breaking the page.
- Dashboard health uses a registered live probe when it returns a known status.
  With no known probe status, `AlwaysUp` shows "Running"; otherwise config
  presence selects "Configured" or "Not configured". Unknown probe statuses
  use the same fallback. `knownComponents` declares the dashboard rows.
  <!-- source: internal/component/web/page_dashboard.go -- componentHealthRow, knownComponents -->
