# BGP Policy

Ze applies ordered import and export filter chains to BGP updates. Define named policy objects once, attach them globally, to a group, or to one peer, then verify both accepted routes and the routes sent onward.

## Reject one prefix on r1

Start the [local two-peer lab](../quickstart/index.md#local-two-peer-lab) if needed.
[Check both routes](../quickstart/index.md#verify-a-session-and-received-routes) before
you change anything. Keep that shell open for the checks. Use terminal 3
if you started the peers by hand from the homepage.
<!-- source: internal/le/site/homebody.go -- homeTemplate -->

In the **original shell**, record three counters for r2 on r1.
Look for `updates-received`, `connections-established` and `connections-dropped`.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show bgp peer | limit name r2 | json"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- buildPeerRow, addSummarySessionFields -->

Open a **new terminal** in the repository root for the r1 editor.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab
```
<!-- source: internal/component/cli/client/main.go -- runInteractiveCLI, runLocalInteractiveSession -->

At the Ze prompt, enter `configure`. Add a rule that denies exactly
`198.51.100.0/24`, the prefix that r2 advertises.

```ze
set policy statement lab-in rule block-r2 when prefix 198.51.100.0/24 le 24
set policy statement lab-in rule block-r2 action deny
```
<!-- source: examples/quickstart/r2.conf -- advertised prefix -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- statement rule when prefix, action -->
<!-- source: internal/component/bgp/policychain/statement.go -- runStatementDirect -->

In the **r1 editor**, enter `set bgp filter import filters lab-in`.
This attaches the rule to the lab's existing import policy. Leave
`final accept` in place for other prefixes. Run `show | compare`.
If the only changes are the statement and its attachment, enter
`commit now`. Wait for the commit to succeed. Keep the editor open.
<!-- source: examples/quickstart/r1.conf -- global import policy -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->
<!-- source: internal/component/cli/model_commands_edit.go -- cmdSet -->
<!-- source: internal/component/cli/model_commands_commit.go -- cmdCommitRequest -->
<!-- source: internal/component/cli/model_commands_show.go -- compareView -->

### Send the route again

The import rule applies to the next update. If you missed the commit
result, check r1 in the **original shell**. Look for `last-outcome`
of `applied` and a `last-reload-at` time that matches this commit.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show system reload | status"
```
<!-- source: internal/component/cmd/show/reload_status.go -- reloadStatusData -->

In the **original shell**, ask r2 (port 2222) to send its IPv4 routes to r1 again.
The address in the command is r1's BGP address.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2222 --user lab -c "clear bgp rib out 127.0.0.1 family ipv4/unicast"
```
<!-- source: examples/quickstart/r2.conf -- management port and remote address -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- outboundResend, clearOutFamilyArg -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- requestLocalRefresh -->

In this lab, `peers 1` with `resent 0` is normal. Ze queues the refresh
and can reply before r2 sends the update. Check `updates-received` on r1
and compare the two routing tables. Repeat these checks if the counter
has not yet increased.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show bgp peer | limit name r2 | json"
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show rib bgp | received"
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2222 --user lab -c "show rib bgp | received"
```
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderViews -->

Look for a higher `updates-received` count on r1. The session stays
established and both connection counters stay unchanged.
With the rule in place, `198.51.100.0/24` disappears from r1's received
routes. On r2, `192.0.2.0/24` remains. If the result differs, check
[the import policy on r1](../production-diagnostics/index.md#3-bgp-routes-not-received).
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- hotSwappableSettings, peerSettingsSwapPlan -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyOneMessage, enqueueFilteredIngress -->
<!-- source: examples/quickstart/r1.conf -- advertised prefix -->

### Restore the import policy

In the **r1 editor**, remove the lab's only import filter and its statement.
Use these commands only on the original lab configuration.

```console
delete bgp filter import filters
delete policy statement lab-in
show | compare
```
<!-- source: internal/component/cli/model_commands_edit.go -- cmdDelete -->

Check that the changes reverse the first edit. Enter `commit now`.
After the commit succeeds, [send the route again](#send-the-route-again).
Repeat the three checks. The route `198.51.100.0/24` must return on r1.
The route on r2 and the connection counters must stay unchanged.
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- runIngressPolicyChainMeta -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- outboundResend -->

Enter `exit` to leave the editor and `exit` again to close the CLI.
Next, [stop and restore the BGP session](../bgp-peering/index.md#stop-and-restore-the-lab-session)
or [stop both daemons](../quickstart/index.md#stop-and-keep-or-remove-the-lab).
<!-- source: internal/component/cli/model_keys.go -- handleEnter, exitSession -->

## Policy model

Policy has two parts:

1. Named policy objects under the top-level `policy { ... }` root (`statement` blocks, pure-data `prefix-list`/`as-path-list`/`community-match` sets, `loop-detection`, `reject-asn`, `as-path-length`, `family-filter`, and external plugin filters).
2. Direction policies under `filter`, each with ordered `filters` and a required `final accept` or `final deny`.

```ze
policy {
    loop-detection no-self-as {
        allow-own-as 0
    }
    prefix-list customer-prefixes {
        entry cust-net { prefix 198.51.100.0/24; }
    }
    statement customer-export {
        rule allow-customer {
            when { prefix-list customer-prefixes; }
            action accept;
        }
    }
    prefix-list private-space {
        entry ten { prefix 10.0.0.0/8; le 32; }
    }
    statement reject-private {
        rule drop {
            when { prefix-list private-space; }
            action deny;
        }
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }

    filter {
        import { filters [ no-self-as ]; final accept; }
    }

    group customers {
        filter {
            import { filters [ reject-private ]; final accept; }
            export { filters [ customer-export ]; final deny; }
        }
        peer customer-a {
            connection {
                local { ip 192.0.2.1; }
                remote { ip 192.0.2.2; }
            }
            session {
                asn { remote 65001; }
                family { ipv4/unicast { prefix { maximum 100; } } }
            }
        }
    }
}
```

`customer-a` is an external peer. RFC 8212 rejects every route in a direction
that has no explicit policy, so the group states both directions. A chain that
names a filter of a plugin that is not running also rejects every route. RPKI
origin validation is not a chain member: configure it under `bgp { rpki { } }`
([RPKI](../rpki/index.md)).
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->
<!-- source: internal/component/plugin/server/server.go -- FilterOnError -->

The `policy` root is shared by every protocol, and policy routing's
`policy route` list lives in it too. A filter type is a list the YANG schema
marks `ze:filter`; `route` carries no marker, so a filter chain cannot name a
`policy route` entry.
<!-- source: internal/component/policy/registry.go -- BuildRegistry, ValidateName -->

The effective references are cumulative: automatic import safety filters
(`loop-detection` and plugin-declared insertions) run first, followed by global,
group, and peer references, and on export Ze appends built-in `next-hop:auto` at
the tail unless an unconditional `next-hop:self`, `next-hop:unchanged`, or
`next-hop:auto` is already present. All auto-inserted chain members (built-in
steps and plugin insertions alike) are exposed through `Policy.Implied` for
`| implied`, and `show bgp peer` shows the effective
`export-policy` list including `next-hop:auto`.
The most-specific configured direction supplies its final decision; references
inherited from less-specific levels are not replaced. Each configured direction
must state its own final, even if it has no references. Use `insert` in the
editor when order matters.

For example, `filter { import { filters [ name ]; final accept; } export {
final deny; } }` runs `name` on import and denies every export that reaches
the policy final. With no explicit policy at any level, EBGP rejects routes
in that direction (RFC 8212 Section 3). On IBGP, ordinary selected output needs
an export policy for a learned route. Explicit local announcements and routes
sent through an attached route-server or reflector role keep their accepting
default, including sessions using the migration AS. Automatic references
(including trailing `next-hop:auto`) and inactive references do not count as an
explicit policy. The engine records the output kind independently of source-peer
facts or route metadata.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd, Policy.Append, ImpliedFilter -->
<!-- source: internal/component/bgp/config/peers.go -- appendDefaultExportFilters -->
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->
<!-- source: internal/component/bgp/reactor/export_kind.go -- forwardSourceInfo.exportKind, fwdItem.exportKind -->

A non-required automatic reference you deactivate stays disabled after a plugin
restart or an unrelated declaration rebuild. A reload uses its current
deactivation settings, not the settings from boot. Required automatic
references still cannot be overridden.
<!-- source: internal/component/bgp/reactor/reload_tree.go -- RebuildRunningPeers -->
<!-- source: internal/component/bgp/config/filter_insertion.go -- requiredInsertionRefusal -->

Named `loop-detection` instances remain visible in the effective import policy,
including when the direction has no operator `final`. Plain `no-self-as`,
`loop-detection:no-self-as`, and canonical `loop:no-self-as` references select
the same instance. Its settings control the existing protocol-stage loop check;
the instance is not an external plugin and is not executed a second time in
the policy RPC chain. Deactivating its import reference disables that check
for the peer. Earlier named automatic references could incorrectly attempt an
RPC to the instance name and fail with `unknown plugin`.
An active named internal reference on export is refused: these instances
configure ingress checks, not an export policy. The refusal names the location
where the reference was written and prints the exact editor command to
deactivate it. Use that original location and spelling, not the effective
peer's canonical reference. For example, a reference written on `group customers`
as `loop-detection:no-self-as` is corrected in the configuration editor with:

```text
top
deactivate bgp group customers filter export filters loop-detection:no-self-as
commit now
```

Deactivation keeps that member as a deliberate no-check decision; it does not
remove other filters or change the final. Removing the reference at its original
location is also an option. Automatic import references never populate export.
A dynamic group's export reference that names the instance through a config
variable (`loop:AUTO-$remote_as`) is known only when a peer connects, so it is
refused then: that peer rejects every route it would send, and the log names
the peer and the reference to remove or deactivate.

A reload compares the whole effective policy. Changing the export `final`
reconciles the affected route kinds on the existing session without a source
UPDATE. For an ordinary destination, the configured selecting owner reoffers
its current learned selections and waits for their final output receipts.
This uses neither optional receive-store replay nor losing received candidates.
On IBGP, adding an accepting policy restores learned selections; removing it
withdraws the recorded learned output. A learned-only transition neither
withdraws nor resends local/API/static/default/plugin origins.
<!-- source: internal/component/bgp/reactor/policy_final_kinds.go -- reconcileSelectedExport -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds -->

When the local disposition also changes, rejection withdraws the session's
recorded advertisements and acceptance regenerates configured static, default
and plugin routes. An API original retained by an opted-in selecting provider
keeps its receipt. Ze also keeps the record of a route that an API program sent
directly to the neighbor. A policy that rejects it withdraws it from the neighbor,
and a reload that makes the policy accept it offers it again, so the program does
not have to announce it twice. The record ends when the program withdraws the route,
or when it stops, unless Ze is configured to keep its routes on exit.
Removing the last explicit export policy rejects on EBGP. Routes removed in
the same reload are still withdrawn.
<!-- source: internal/component/bgp/reactor/origin_direct.go -- offerWithheldOrigins -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds -->
<!-- source: internal/component/bgp/reactor/origin_grants.go -- replayPeerOrigins -->

Explicit RS/RR destinations keep the legacy authorized replay path, as does
Adj-RIB-In self-replay when it has the destination's send grant. Non-FlowSpec
families on that path require `bgp-adj-rib-in` attached to their sources.
FlowSpec restoration reads the selecting RIB's currently authorized paths
through the same owner's grant, so a FlowSpec-only destination needs no optional
receive store. A failed required reconciliation returns an error and rolls back
the policy. Explicit withdrawals remain effective under `final deny`.

Committed non-`final` export-policy edits (filter chains, built-in `next-hop:*`
steps, compiled conditions, `policy address-group` membership edits referenced
by an export `prefix-list` or `statement`, or `defaults attribute`) and
external egress filter-definition edits reconcile previously advertised routes
on affected established peers asynchronously and keep sessions up.
Reconciliation covers configured local routes, ordinary selected destinations
(`bgp-rib`), non-selected RS/RR destinations (`bgp-adj-rib-in` for ordinary
families plus FlowSpec), and non-selected local `bgp-rib` `ribOut` entries.
Import-policy edits — including editing a `policy address-group` referenced by
an import `prefix-list` or `statement` — still apply only to routes received on
the next UPDATE after the reload, leaving earlier import decisions intact until
then. When a reload is rolled back, these edits send no UPDATEs or withdrawals.
Unaffected peers stay silent.

A route server or route reflector client can still get routes after a rollback,
when the same reload changed two things: it set `final deny` in the export policy
of the client, and it changed the import policy of another neighbor. The
rollback accepts routes for the client again, and sends it the stored ones. If
the import policy of that neighbor is not restored yet, its routes are left out
at first. Ze sends them when the rollback has ended.
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds, replayNonSelectedRoutes, policyReplayOwner -->
<!-- source: internal/component/bgp/reactor/policy_final_kinds.go -- exportFinalDisposition, reconcileSelectedExport -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- runExportReconcileWorker, reconcilePeerExportPolicy, oweExportReconcile, CompleteExportReconcileTx -->
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- onFilterDefinitionChanged -->
<!-- source: internal/component/bgp/reactor/origin_grants.go -- replayPeerOrigins -->

## A chain that names a plugin filter

A chain member written `<plugin>:<filter>` names a filter that plugin declares
when it starts. The qualifier also controls execution: a local policy instance
with the same filter name cannot replace a reference qualified by another
plugin. Ze checks the reference against that declaration: the plugin must
declare a filter of that name (or a name pattern it matches). Its declared
direction must allow the attachment: an import-only filter cannot run on
export, an export-only filter cannot run on import, and `both` allows either.
The fields the filter declares it reads and sets must be ones the attachment
carries and lets a filter set. Ze checks the direction of a plugin's declared
auto-insertions too.

A plugin compiled into Ze can also be named alone. `filters [ acme ]` runs the
filter that plugin declares under the exact name `default`, the same filter as
`filters [ acme:default ]`, and the config keeps the name you wrote. Three rules
apply:

- A policy statement, or any other filter instance under `policy`, that has the
  plugin's name wins. The chain runs the instance. To run the plugin in that
  case, write `acme:default`. Ze uses that spelling in its suggested fix too.
- A plugin that declares no filter named `default` cannot be named alone. A
  name pattern that happens to match the word does not count.
- A plugin that is not compiled into Ze is always written `<plugin>:<filter>`,
  because it declares its filters only when it starts, after the config is
  checked.

Tab on a BGP chain offers the plugins that can be named alone in that direction.

```text
peer upstream import filters: chain names plugin "acme" alone, and that plugin has no filter named "default"
a plugin named alone runs its filter named "default", so this entry would run nothing; remove the entry, or write it as acme:<filter> with a filter the plugin declares: scrub
fix: ze config edit
```
<!-- source: internal/component/bgp/config/external_filters.go -- defaultFilterRef, defaultFilterPlugins, refusePluginAlone -->
<!-- source: internal/component/bgp/config/redistribution.go -- canonicalizeFilterRefs -->

Ze checks a reference to a compiled-in plugin when it reads the config, so
`ze config validate` and a commit refuse a wrong one with no daemon running. A
reference to any other plugin is checked when that plugin declares its filters.
When the check fails, the config is not applied:

- **At startup, with a plugin compiled into Ze,** the peer or group whose chain
  holds the reference is not started. Ze reports it with the fix, in the log and
  in `ze doctor`, and runs the others. When the chain of the `bgp` block itself
  holds it, Ze runs the earlier configuration recorded on this router under
  `doctor-config-rescue`, or exits 1 when no earlier accepted version can run.
- **At startup, with any other plugin,** ze does not start. The plugin is refused
  at its first stage, whatever its failure policy, and ze exits with the reason
  and the fix.
- **On a reload, the reload is refused and the running config stays in
  force.** Nothing of the new config is applied.

For a plugin compiled into Ze, the message names the chain, the forms the plugin
takes, and the commands that replace the entry. A running external plugin that
declares `default` on import suggests `<plugin>:default` with the same `set` and
`delete` commands, and `ze doctor` reports the same chain-scoped fixes:

```text
bgp peer upstream filter import filters: chain names "bgp-filter-irr:65001", and plugin "bgp-filter-irr" declares no filter of that name
the entry would run nothing: remove it, or replace it with bgp-filter-irr alone, which runs its filter named "default", or with bgp-filter-irr:<name>, where <name> is an AS-SET name, such as AS-TEST or AS64500:AS-CUSTOMERS; also remove the old entry, with `delete bgp peer upstream filter import filters bgp-filter-irr:65001`
fix: set bgp peer upstream filter import filters bgp-filter-irr
```

A name holding a variable, such as `bgp-filter-irr:$remote_as` in a dynamic
group, gets the same forms and commands when the plugin's filter names take none.
Its first line then ends with `takes no configuration variable in a filter name`.

The message offers only the filters that run in that chain. When every filter of
the plugin runs in the other direction, no name is right there, so the fix deletes
the entry:

```text
bgp peer upstream filter export filters: chain names "bgp-filter-irr:65001", and every filter of plugin "bgp-filter-irr" declares direction import, so it runs on import only and cannot run at this attachment
the entry would run nothing: remove it from this chain, and name the filter you want in an import chain
fix: delete bgp peer upstream filter export filters bgp-filter-irr:65001
```
<!-- source: internal/component/bgp/config/external_filters.go -- undeclaredFilterError, wrongDirectionError, nameChainPath, chainForm, judgeExternalChainTemplate -->
<!-- source: internal/component/bgp/filterapi/name_form.go -- MustRegisterFilterNameForm, FilterNameForm, MustRegisterFilterNamesTakeNoVariable -->

For any other plugin, it names the chain and what the plugin declares for it:

```text
peer upstream import filters: chain names "acme:clean", and plugin "acme" declares no filter of that name; it declares scrub for bgp import
```

or the field the attachment refuses:

```text
peer upstream import filters: bgp import filter "acme:clean" reads <field>, which bgp import routes do not carry; remove it from this chain or use a filter that reads only <fields>
peer upstream import filters: bgp import filter "acme:clean" sets <field>, which a filter at bgp import may not set; remove it from this chain
```

When the refusal comes at the plugin's first stage, ze adds more. At startup, it
adds `; ze does not start with a config whose filter chain names a filter its
plugin refuses: correct the chain reference in the config, or the plugin's
filter declaration, then start ze again`. On a reload that starts the plugin, it adds `; the reload is refused and the running config
stays in force: correct the chain reference in the config, or the plugin's
filter declaration, then reload again`. Fix the chain reference, or the
plugin's declaration, and start or reload again.
<!-- source: internal/component/bgp/config/external_filters.go -- checkExternalChainRefWith, judgeExternalChainRef, checkFilterDeclarations -->
<!-- source: internal/component/policy/declared_fields.go -- CheckDeclaredFilter -->
<!-- source: internal/component/plugin/server/startup.go -- refuseStartupOnLoadedChain -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- reloadChainRefusal -->
<!-- source: internal/component/plugin/registry/filter_declaration.go -- ErrLoadedChainRefused -->
<!-- source: internal/component/plugin/registry/filter_insertion.go -- CheckFilterInsertions -->
<!-- source: internal/component/bgp/config/library_chains.go -- compileLibraryChain -->

A dynamic group may name an external filter through `$remote_as`, `$local_as`
or `$remote_ip`, for example `acme:asn-$remote_as`. A member that announces
AS 65010 then runs `acme:asn-65010`. `bgp-filter-irr` takes no variable: named
alone, it already filters each member by its own AS
([listen ranges](../irr-filtering/index.md#listen-ranges)). At config load and Stage 1, Ze requires a declaration whose direction, reads and sets fit the
attachment. An exactly declared name must match the template; a declared name
pattern is checked against the concrete name after the peer's variables are
resolved. Ze does not compare the literal `$remote_as` token with an ASN pattern.
Each peer's resolved name is checked again against the actual declaration,
with an exact name taking precedence over a pattern. Its direction, reads
and sets must still fit. A resolved name the plugin does not serve fails
closed: that peer's chain rejects every route in that direction. Static peers
cannot use these variables, and an unknown variable is refused at load.
<!-- source: internal/component/bgp/config/templated_chain.go -- checkTemplatedMember, templatedChain.CompileResolved -->
<!-- source: internal/component/bgp/config/external_filters.go -- judgeExternalChainTemplate, judgeExternalChainDeclaration -->

## Policy statements and multi-prefix UPDATE grouping

A `policy { statement <name> }` block holds ordered `rule <name>` entries that
evaluate in process over BGP import and export chains. Each rule pairs optional
`when` conditions (including inline `prefix <cidr> { ge; le; }` alongside
pure-data `prefix-list`, `as-path-list`, `community-match`, inline BGP
communities, `as-path-length`, `reject-asn`, and `rpki-validation-state`) with
optional `set`/`del`/`increment`/`decrement` edits and a mandatory `action`:

- `accept`: apply the rule's edits and accept immediately across the chain. On
  export, trailing auto-appended `next-hop:auto`, RFC 4271 Section 5 attribute
  rules, RFC 9494 `llgr-egress` final judges, and RFC 8893 post-policy RPKI
  validation still run after acceptance. The
  [well-known communities](#well-known-communities-rfc-1997) are judged before
  the export policy, so accepting a route here does not advertise one they hold back.
- `deny`: drop the route immediately across the chain.
- `next`: apply the rule's edits (making them visible to later rules in the
  same statement through the route overlay) and step to the next rule, or into
  the statement's `default` after the last rule.
- `continue`: apply the rule's edits, exit the statement past `default`, and
  advance to the next member in `filters [ ... ]`.

An omitted `default` defaults to `continue`, so global safety guards, group
taggers, and peer allow statements compose without boilerplate:

```ze
policy {
    prefix-list BOGONS {
        entry rfc1918-10 { prefix 10.0.0.0/8; le 32; }
        entry doc-net { prefix 192.0.2.0/24; }
    }
    statement SAFETY-IN {
        rule drop-bogons {
            when { prefix-list BOGONS; }
            action deny;
        }
    }
    statement ISP1-IN {
        rule default-route {
            when { prefix 0.0.0.0/0; }
            set { local-preference 200; }
            action accept;
        }
        rule regional {
            when { prefix 198.51.100.0/22 { le 24; } }
            set {
                local-preference 150;
                community-add [ 65001:100 ];
            }
            action accept;
        }
        default deny;
    }
}
```

When a single received or forwarded BGP UPDATE carries multiple CIDR prefixes
(IPv4 legacy NLRI and/or `MP_REACH_NLRI`) and a prefix-reading statement
produces distinct folded attribute edits across them, Ze partitions accepted
prefixes by identical attribute delta (`Sets.Equal`) and emits one rewritten
UPDATE per distinct group (capped strictly to the received UPDATE's prefix
count):

- Prefixes that produce identical folded edits collapse into one UPDATE; a
  single-prefix or single-outcome UPDATE stays on the zero-allocation fast path.
- Explicit withdrawals (`Withdrawn Routes` / `MP_UNREACH_NLRI`) travel once on
  the first emitted group and are stripped from additional split groups so
  withdrawals are never duplicated.
- Denied prefixes on import are extracted once into the pre-policy denied
  withdrawal/retention rail (`deniedPayload`).
- When the received UPDATE carries `ATOMIC_AGGREGATE`, every split group is
  checked for marker preservation (`atomicAggregatePolicyAllowed`) and only
  omitted source prefixes absent from every accepted group are retired
  (`atomicAggregatePolicyRemovalsMulti`).
- Each statement still writes one decision line per UPDATE, counting the
  prefixes that reached it (`route-policy.md`, "Decision lines on a BGP
  chain").
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember -->
<!-- source: internal/component/bgp/policychain/statement_group.go -- Chain.NeedsPrefixSplit, Chain.RunGrouped -->
<!-- source: internal/component/bgp/policychain/sets.go -- Sets.Equal -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, materializeGroupedLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_subset.go -- atomicAggregatePolicyRemovalsMulti -->

## Filter outcomes

An in-process `policy { statement }` rule can return `accept` (apply edits and
accept immediately across the chain, while post-policy RFC egress guards and
trailing `next-hop:auto` still run), `deny` (drop immediately across the chain),
`next` (apply edits and step to the next rule or `default`), or `continue`
(apply edits and advance past `default` to the next member in `filters [ ... ]`).

An external `<plugin>:<filter>` member over `filter-update` RPC can:

- accept the update unchanged (maps to `continue`, advancing to the next chain member);
- reject it and stop the chain immediately;
- modify selected attributes and pass the changed update onward.

For external plugin filters, `accept` means continue, not bypass the remaining
policy; use a `statement` rule's `action accept` when you want immediate chain
acceptance. After the last active reference continues, Ze applies `final`
(`final accept` or `final deny`). An empty policy, or one whose references are
all inactive, still applies `final`. A raw full-UPDATE rewrite stops later
filters, but still receives the policy final. An earlier `deny`/reject,
fail-closed error, or teardown cannot be turned into acceptance by `final accept`.

If a chain's original input carries ATOMIC_AGGREGATE, these restrictions apply
to modified results. A result that still announces routes must keep that marker
and retain only original native route keys, including received ADD-PATH identifiers.
Attribute changes, reordering and route removal remain supported. Ze refuses
new marked destinations and marker removal on both import and export.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->

This release restriction also disables
less-specific and disjoint raw rewrites of marked routes, which the RFC alone
does not forbid. Unmarked input keeps the existing raw rewrite facility.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->

A refused result requests removal of the original source routes through the
existing ownership and routing-table decision. Explicit withdrawals and EOR still work. The
diagnostic `doctor-bgp-atomic-aggregate-policy` in `ze show doctor` or
`ze show errors` identifies the refusal. Open `ze config edit`, correct the
filter to keep the marker and only original routes, then run `commit now`.
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- runIngressPolicyChainMeta, runEgressPolicyChainASN4ForPeer -->
<!-- source: internal/component/bgp/reactor/filter_atomic_diagnostic.go -- reportAtomicAggregatePolicyRefusal -->

Keeping only part of a marked update preserves the chosen routes and requests
removal of the source routes left out. These removals include any original
withdrawal that a raw answer omitted. For example, a filter changes a marked
update containing A and B to keep only B. Ze admits A's removal before B
with the policy's chosen attributes.
<!-- source: internal/component/bgp/reactor/filter_atomic_subset.go -- atomicAggregatePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- writePolicyRemovals -->

Where the RIB owns the next route decision, that decision can finish later by
withdrawing A or installing a permitted replacement. B or an EOR alone does
not prove it complete. Immediate withdrawals keep their order. The final
effective result decides which source routes are left out.
<!-- source: internal/component/bgp/reactor/filter_atomic_subset.go -- atomicAggregatePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor, run, decide -->

A `statement` rule naming a `prefix-list` (or inline `prefix`) judges each
prefix the UPDATE announces: an UPDATE that announces no prefix passes
unmatched, one whose every announced prefix is denied is rejected, and when
different prefixes match different rules the denied prefixes are dropped while
accepted prefixes are grouped by identical folded edits. A FlowSpec rule is
judged by its destination prefix, and a denied or absent destination rejects
the whole UPDATE.

**A statement never judges a withdrawal.** The prefixes an UPDATE withdraws
pass every statement unjudged: no rule matches them, no line counts them, and
no verdict drops them. A rule reads the path attributes of the UPDATE, which
describe the announced prefixes only, and a withdrawal that a policy dropped
would leave the peer's earlier route in place (RFC 4271 Section 9). An UPDATE a
statement rejects still withdraws every route it names.
<!-- source: internal/component/bgp/policychain/statement.go -- runStatementPerPrefix, singlePrefixEntry, runStatementMultiPrefix -->
<!-- source: internal/component/bgp/policychain/statement_group.go -- collectAnnouncedCIDREntries, buildWithdrawalOnlyGroup -->
<!-- test: internal/component/bgp/policychain/statement_withdrawn_test.go TestStatementJudgesNoWithdrawnPrefix, TestRunGroupedAndRunAgreeBesideWithdrawals -->

```ze
policy {
    address-group customers {
        cidr [ 203.0.113.0/24 2001:d00::/24 ];
    }
    prefix-list CUSTOMERS {
        entry cust-block {
            prefix 10.0.0.0/8;
            ge 16;
            le 24;
        }
        entry cust-group {
            prefix @customers;
            le 26;
        }
    }
    statement customers-only {
        rule allow-customers {
            when {
                prefix-list CUSTOMERS;
            }
            action accept;
        }
    }
}
bgp {
    router-id 192.0.2.1;
    peer p1 {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session { asn { local 65000; remote 65001; } }
        filter {
            import {
                filters [ customers-only ];
                final deny;
            }
            export { final deny; }
        }
    }
}
```

A `prefix-list` entry's `prefix` leaf accepts a canonical CIDR prefix, a bare
host address (normalized to `/32` or `/128`), `@<address-group>`, or literal
`none`. When an entry names `@<address-group>`, Ze expands every member across
both IPv4 and IPv6 (including every complement prefix produced by `invert yes`)
and validates each expanded prefix against that entry's own `ge` and `le`
bounds. Omitting both bounds matches each member's exact length. If any member
or complement prefix cannot satisfy the entry's bounds (for example `le 26`
with a `/48` member, or `le 24` against an inverted `/32` whose complement
produces prefixes up to `/32`), Ze refuses the entire candidate even when the
prefix-list is unused. Reversed bounds (`ge > le`) are refused even when
`none`, a group holding `cidr [ none ]`, or an empty complement
(`Resolution.EmptyComplements`) yields zero prefixes. Prefixes with host bits
set and sole empty placeholder groups in an entry are refused.

<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember -->
<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -- parsePrefixLists, parsePrefixListEntries, parseOneEntry -->
<!-- source: internal/component/bgp/plugins/filter_prefix/condition.go -- compileBGPCondition -->
<!-- source: internal/component/policy/match_prefix.go -- ParsePrefixBounds, ExpandPrefixBounds, validateRawPrefixBounds -->

Each plugin declares whether an internal error fails open or closed. Security filters should normally reject on failure. Operational policy should make that choice explicit rather than depending on an unavailable external service.

### Conditional defaults and stale readvertisement

`default-originate-filter` is a condition, not an attribute policy for the
default route. It judges the encoded default route through the named filter
and the export policy's final. Valid attribute sets participate in that
evaluation but do not change the emitted default. An eligible default then
runs the full export policy separately. A rejected condition, a fail-closed
evaluation error or an unsupported raw condition withholds the default; use
a filter that reads declared route fields rather than raw bytes.

A stale readvertisement runs only export members whose declarations opt into
`readvertise`. Its result goes to the already-filtered writer: ordinary export
members do not run again, and a non-idempotent set such as AS-path prepend is
not doubled. A withdrawal decision remains a withdrawal. Writer ownership,
message-size limits and origination admission still apply.

The exception is a route sent before the peer's export policy last changed,
whether by a reload that changed it, by an external filter plugin emitting
`bgp:filter-definition-changed` for a member the peer's export chain runs, or
by the peer being restarted, and a route whose earlier send cannot be
identified. During apply and rollback, filter plugins emit
`bgp:filter-definition-changed` with `phase: "apply"` or `"rollback"`
synchronously. That notice advances matching peers' export watermarks and sends
no UPDATEs. Once the reload commits, those plugins emit `phase: "commit"`
(optionally narrowed to affected peers or groups) to enqueue post-commit export
reconciliation on affected established peers. A bare legacy notice with no
`phase` does both.

On a stale readvertisement pass, a route older than the watermark runs the
whole export policy and its final once over its recorded pre-policy export
input rather than over already-sent bytes. The members that opted in run last,
and additive edits such as AS-path prepend never double. A reload that leaves
the export policy as it was does not trigger this. A rejection withdraws the
route from the peer when a sent receipt identifies the held route, since
leaving it would keep a copy with no LLGR_STALE mark until the purge. A stale
route whose earlier send cannot be identified (`SentOwnerMessage == 0`) fails
closed and emits no withdrawal, sparing whatever route holds the prefix
(received, selected local, or originated).
<!-- source: internal/component/bgp/filterapi/definition_notice.go -- DefinitionPublisher.Publish, DefinitionPublisher.Committed -->
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- Reactor.onFilterDefinitionChanged -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- runExportReconcileWorker, reconcilePeerExportPolicy -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- staleChainForBatch, evaluateStaleForwardWholeChain -->

No filter takes LLGR_STALE (65535:6) off a route that carries it, whichever
neighbor sent the route: "The LLGR_STALE community MUST NOT be removed when the
route is further advertised" (RFC 9494 Section 4.3). A `community` strip, a
`community-remove`, a `send-community` setting and a filter that sets the whole
list each apply to the other communities and leave this one. A plugin filter that
answers a whole UPDATE without it gets it put back, on import and on export. The
configuration is accepted, with no warning.

The required `llgr-egress` member of `bgp-gr` also answers again over a body the
export chain rewrote, on each route Ze holds as long-lived stale. A plugin filter
that declares `judges-final` runs in the same pass, and one behind `llgr-egress`
can still undo the LOCAL_PREF 0 that member set. On a live forward nothing takes
off its NO_EXPORT, which Ze attaches when it builds the UPDATE: no later filter,
and no `send-community` setting. When Ze sends a stale route again, no
`send-community` setting removes it, but such a filter behind it still can.

`llgr-egress` asks for that NO_EXPORT with the set `attach-no-export`. Only a
filter of `bgp-gr` may use it. A route on which another plugin's filter sets it
is decided by that filter's `on-error`, and the log line names the owner.
<!-- source: internal/component/bgp/policychain/sets_treatment.go -- applyExternalTreatment -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyTreatmentCommunities -->
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- isPreservedValue, keepPreservedValues, genericCommunityHandler -->
<!-- source: internal/component/bgp/plugins/filter_community/config.go -- newCommunityDef -->
<!-- source: internal/component/bgp/reactor/filter_raw_preserve.go -- restorePreservedCommunities -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- defaultOriginateFilterAccepts, sendDefaultOriginateRoutes -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendStaleReadvertiseUnit, decideStaleReadvertise -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- staleChainFor, runStaleChain -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runFinalJudges -->
<!-- source: internal/component/bgp/plugins/gr/gr_filter.go -- evaluateLLGREgress, lacksLLGRStale -->


## Common policy building blocks

Ze ships filters for:

- AS path matching and length;
- rejection of a path through listed ASNs, by position (`reject-asn`);
- prefix lists;
- standard, large, and extended communities;
- route attribute modification;
- private AS removal;
- address-family filtering;
- RPKI and IRR validation;
- RFC 4271 AS loop and RFC 4456 cluster-list loop detection.

The [plugin guide](../plugins/index.md) documents the registered filter types and their current configuration. The generated [plugin catalogue](https://ze-software.net/release/master/reference/plugins/) shows which plugin owns each filter.

### Removing an address family

A `family-filter` instance with `action remove` checks every reachability
section of the UPDATE: the legacy IPv4 announcements and withdrawals, and the
families named by MP_REACH_NLRI and MP_UNREACH_NLRI. A mixed UPDATE loses only
the configured family's sections; announcements and withdrawals of other
families remain. If no other family remains, the whole UPDATE is suppressed.
An UPDATE without the configured family passes unchanged.

With `action tear-down`, a match in any of those sections closes the session
on import. This action is forbidden in export chains.

<!-- source: internal/component/bgp/plugins/filter_family/handler.go -- judgeFamily -->
<!-- source: internal/component/bgp/plugins/filter_family/match.go -- familyMatch -->

## Rejecting a path through a transit provider

A `reject-asn` list names the ASNs that must not appear in a path exchanged with
a peer, and states WHERE in the AS_PATH each one is unacceptable. A peer that
leaks its transit sends paths that run through its upstream, and this list drops
those routes while the session stays up.

```ze
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 701 3356 ];
    }
    statement reject-asn-NO-TRANSIT {
        rule allow-clean {
            when { reject-asn NO-TRANSIT; }
            action continue;
        }
        default deny;
    }
}
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer ix-member {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session { asn { remote 65001; } }
        role   { import peer; }
        filter {
            import { filters [ reject-asn-NO-TRANSIT ]; final accept; }
            export { filters [ reject-asn-NO-TRANSIT ]; final accept; }
        }
    }
}
```

Seven keywords say where: `direct`, `indirect`, `transit`, `origin`, `anywhere`,
`nth <n>` and `regex`. `indirect` is the one most operators want, because it
excludes the sending peer's own leading run and catches the ASN everywhere else.
The [configuration reference](https://github.com/ze-software/ze/blob/main/docs/config-reference.md) carries the whole table.

A peer that declares an RFC 9234 role needs no list for its upstream
providers: `bgp-role` inserts `bgp-role:upstream-asn` in the chains that role
binds and rejects a path through the remote ASN of every `role import
customer` peer, plus any `role transit-asns` set. A `reject-asn` list is for
the ASNs you choose beyond that. See [BGP roles](../bgp-role/index.md), "The Upstream
Check a Role Inserts".

`show bgp reject-asn` prints every list with the effective position set per ASN.
`show bgp reject-asn known transit-free` prints a pasteable block of well-known
transit ASNs; Ze suggests them and never applies them on its own.

## IRR and RPKI

IRR filters build allowed prefix sets from routing registry data. RPKI validates route origin against ROAs. They answer different questions and can be used together:

- IRR: is this prefix documented for this network or AS-SET?
- RPKI: is the origin AS authorised by a cryptographically validated ROA?

Use the [IRR filtering](../irr-filtering/index.md) and [RPKI](../rpki/index.md) guides for cache configuration, refresh, failure behaviour, and operator commands.

## Attribute changes

Attribute modification runs in process inside `policy { statement }` rules via
`set`, `del`, `increment`, and `decrement` blocks attached to an explicit import
or export chain. Typical operations include setting or adjusting `local-preference`,
`med`, or `aigp`, deleting `med` on import (RFC 4271 Section 5.1.4), setting
`origin` or `next-hop`, prepending `as-path`, and adding or removing standard,
large, or extended communities.

Attribute ranges, attachment restrictions, and missing-attribute defaults
(`bgp defaults attribute local-preference` and `med`) are validated at config
load. See [Configuration guide](../configuration-model/index.md#policy-statements) for the full
operation table.

### Egress and ingress next-hop policy

All BGP egress next-hop rewriting lives in the export filter chain (`session { next-hop }` is removed so there is only one place that modifies outbound routes). Two authoring forms drive the same `policychain.NextHopIntent`:

1. **Built-in peer-wide references** (`next-hop:self`, `next-hop:unchanged`, `next-hop:auto`) written directly in an export `filters` list with no `statement` wrapper block and zero RPC overhead:

```ze
bgp {
    router-id 198.51.100.1;
    peer internal-b {
        connection {
            local { ip 198.51.100.1; }
            remote { ip 198.51.100.2; }
        }
        session { asn { local 65000; remote 65000; } }
        filter {
            export { filters [ next-hop:self ]; final accept; }
        }
    }
    peer external-b {
        connection {
            local { ip 203.0.113.1; }
            remote { ip 203.0.113.2; }
        }
        session { asn { local 65000; remote 65002; } }
        filter {
            export { filters [ next-hop:unchanged ]; final accept; }
        }
    }
}
```

2. **Conditional or explicit `policy { statement }` rules**, accepting `self`, `unchanged`, `auto`, an IPv4 address, or a global IPv6 address (validated via `attribute.ValidateGlobalNextHop`):

```ze
policy {
    statement rtbh-v4 {
        rule set-nh {
            when { community [ 65000:666 ]; }
            set { next-hop 192.0.2.66; }
            action continue;
        }
    }
    statement rtbh-v6 {
        rule set-nh {
            when { community [ 65000:666 ]; }
            set { next-hop 2001:db8::66; }
            action continue;
        }
    }
}
```

Key rules:

- **Auto-appended `next-hop:auto`:** When an export chain does not already contain an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto`, Ze appends `next-hop:auto` at the tail (`appendDefaultExportFilters`). On ordinary eBGP it rewrites to this speaker's session address (RFC 4271 Section 5.1.3); on iBGP and route-server clients it preserves the received next hop. Use `next-hop:unchanged` to keep third-party next hops on eBGP; `inactive:next-hop:auto` is refused at config load.
- **Precedence:** Explicit next-hop actions use last-write-wins folding. The auto-appended trailing `next-hop:auto` fills only when no earlier member set a next hop — including after a statement rule's immediate `action accept` — so a conditional rule (such as `rtbh-v4` above) wins for matching routes while unmatched routes on the same eBGP peer still rewrite to self.
- **Raw override provenance:** When a raw full-UPDATE export filter returns replacement bytes, trailing `next-hop:auto` compares each emitted next-hop field (`NEXT_HOP` and `MP_REACH_NLRI`) against the received UPDATE (matching MED provenance). Trailing `auto` skips only fields whose next-hop bytes the raw override changed (or when an earlier member already selected `unchanged`, `self`, or an explicit address).
- **Originated vs. forwarded routes:** Auto-appended trailing `next-hop:auto` applies only to forwarded routes, preserving explicit next hops on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `statement { rule { set { next-hop ... } } }`) apply uniformly to both forwarded and originated routes.
- **Import-chain rules:** Explicit IPv4 and global IPv6 addresses in `policy { statement { rule { set { next-hop <ip>; } } } }` work on both import and export chains. Egress-only modes (`self`, `unchanged`, `auto`) — whether written as built-in `next-hop:*` refs or inside `policy { statement }` — are refused on import chains at config load.
<!-- source: internal/component/bgp/policychain/nexthop.go -- BuiltinNextHopMode, NextHopIntent, foldNextHopIntent -->
<!-- source: internal/component/bgp/config/peers.go -- appendDefaultExportFilters, validateBuiltinNextHopRef -->
<!-- source: internal/component/bgp/config/statement_checks.go -- checkImportStatementNextHop -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- parseStatementNextHop -->

## Well-known communities (RFC 1997)

Ze honors three community values on egress with no configuration, for every peer and every deployment:

| Community | Value | Ze sends the route to |
|-----------|-------|-----------------------|
| `NO_EXPORT` | 0xFFFFFF01 | internal peers only |
| `NO_ADVERTISE` | 0xFFFFFF02 | no peer at all |
| `NO_EXPORT_SUBCONFED` | 0xFFFFFF03 | internal peers only |

The rule applies to a route ze RECEIVED from a peer. A route ze originates and tags itself is still advertised, because tagging your own route is how the community is meant to be used.

Two properties are worth knowing before you write policy around this.

**The check runs before the export policy, so an egress policy that strips these values does not restore advertisement.** The value ze reads is the one the route holds after the import chain and before the export chain. A value that the import chain removes is not seen, and one that the import chain adds is honored. Removing `NO_EXPORT` in an export chain changes the bytes on the wire. It does not change what the peer asked for, and RFC 1997 states the prohibition as a MUST NOT. FRR and BIRD also check these communities before the export policy by default, so a strip in the export policy does not restore advertisement there either. An export policy cannot grant what the RFC refuses. If a route must leave the AS, ask the peer to stop tagging it.

**Withdrawals are not affected.** All three clauses forbid ADVERTISING the route. One UPDATE can carry withdrawn routes and an announcement together. A peer refused the announcement still receives the withdrawals, so it never keeps a prefix ze can no longer take back.

A refused announcement becomes a withdrawal of its destinations as well, so a
newly restricted route does not stay usable at the peer. The session writer knows
what it advertised to each peer. It drops the withdrawal for a peer that was never
sent the route, or that holds a route from another source. A withdrawal is not an
advertisement: wire assertions must distinguish reachable NLRI from Withdrawn
Routes and MP_UNREACH_NLRI, rather than reject a prefix anywhere in an UPDATE.
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateCore -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- adjOutWrite.allow -->

Each suppression increments `ze_bgp_wellknown_community_suppressed_total` with the community as its label. Nothing else reports it: there is no per-route log line and no configuration switch, because a switch here would be a switch to violate the RFC.

<!-- source: internal/component/bgp/wireu/wellknown.go — ScanWellKnown, WellKnown.AllowsEgressTo -->
<!-- source: internal/component/bgp/reactor/forward_wellknown.go — wellKnownAllowsEgress -->

## Ingress community rules

The `bgp-filter-community` plugin adds three RFC-derived rules to the ingress
direction, beside the named `tag` and `strip` sets. Each one is a leaf under
`filter { ingress { community { } } }`, and the container is available at the
`bgp`, group, group-peer, and standalone-peer levels.

The settings run only where the peer's filter chain names the member that
runs them: `bgp-filter-community:ingress` in the import chain for the
`ingress` settings, `bgp-filter-community:relation` for `relation-tag`, and
`bgp-filter-community:egress` in the export chain for the `egress` settings.
A member named at the `bgp` or group level runs for every peer below it. Ze
refuses a peer whose settings no member runs, and the refusal names the line
to add. The protocol procedures other plugins insert (LLGR, the RFC 9234
roles) always run before these members, so a strip or tag cannot hide a
route from them. Toward every eBGP destination that is not a route-server
client, the plugin itself inserts the RFC 7999 Section 3.1 BLACKHOLE
agreement check; it runs whether or not the operator names any member.

| Leaf | Type | Default | Meaning |
|------|------|---------|---------|
| `relation-tag` | boolean | `false` | Write the RFC 8195 Section 3.2 relation-to-origin large community on each route this peer sends. |
| `relation-function` | uint32 | `3` | Function number of that large community. RFC 8195 leaves the number to each AS and gives 3 as its example. |
| `scrub-own-ga` | boolean | `false` | Remove inbound communities whose Global Administrator is the local AS. RFC 7454 Section 11. |
| `scrub-keep-function` | leaf-list (uint32) | empty | Function numbers a peer is allowed to send with the local AS as the Global Administrator. |
| `blackhole-propagation` | enum | `none` | Add `no-export` or `no-advertise` to a route that carries BLACKHOLE. RFC 7999 Section 3.2. |

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    group customers {
        filter {
            import {
                filters [ bgp-filter-community:ingress bgp-filter-community:relation ];
                final accept;
            }
            ingress {
                community {
                    scrub-own-ga        true;
                    scrub-keep-function [ 100 200 ];
                    relation-tag        true;
                    blackhole-propagation no-export;
                }
            }
        }
    }
}
```

The four steps run in one fixed order on each received route: the named `strip`
sets, then the scrub, then the blackhole guard, then the named `tag` sets. The
order is load-bearing. The guard adds a well-known community, so a scrub running
after it would delete what it just added.

**The scrub is a keep-list, not a denylist.** RFC 7454 Section 11 asks an
operator to scrub inbound communities carrying their own AS number and to allow
only the ones customers and peers use for signaling. An empty
`scrub-keep-function` list therefore keeps nothing. It does not mean "keep
everything". The scrub covers standard and large communities, and it runs on
eBGP sessions only: on an iBGP session an own-AS value is this network's own
signal to itself. Well-known communities are never reached, so `NO_EXPORT`,
`NO_ADVERTISE` and `BLACKHOLE` always survive. On a session with `rs-client
true`, the scrub keeps the route-server control communities the client sends
to the route server: `RS:X` and `RS:0` in the standard form, and
`RS:101:X` to `RS:103:X` in the large form (see "Route-server control
communities" below). They are the signalling Section 11 tells you to allow, and
the route server reads them after the ingress filters, so scrubbing them would
silently cancel every announce, do-not-announce and prepend request. The route
server removes them before any client receives the route. `RS` is the route
server's AS: the router's global `session asn local`, never a per-peer
local-as override, because that is the AS the route server reads and removes
them by. On a client session with a local-as override the scrub's own AS is the
override, so a value under it shaped like a control is no request the route
server reads, and it is scrubbed. The real controls carry the global AS and are
outside the scrub's reach. Every other own-AS value from that client is still
scrubbed. The `relation-function` number is
never kept, whatever the list says, because a kept relation function would let a
peer state its own relation to this AS.

**The relation tag reads the resolved peer role.** The parameter says what the
peer IS to this AS: 2 for a customer, 3 for a peer, 4 for a provider. It comes
from the role the `bgp-role` plugin resolved, which prefers a Role capability the
peer announced over the local configuration. A session whose role does not
resolve gets no tag. An iBGP session gets none, because its sender is inside the
local AS. A route-server or route-server-client session gets none, because RFC
7947 requires transparency there. The value is a large community
`<local-AS>:<function>:<parameter>`. Any own-AS large community already carrying
that function number is removed first, so a peer cannot state its own relation to
you.

**The blackhole guard adds a community. It does not discard traffic.** RFC 7999
Section 3.2 asks a receiver to stop a BLACKHOLE-tagged prefix propagating outside
the local AS, and leaves the choice between `NO_EXPORT` and `NO_ADVERTISE` to the
operator. Discarding the traffic is a different feature: see [blackhole
honoring](../configuration-model/index.md#blackhole-honoring-rfc-7999). RFC 7999 Section 3.1
makes ignoring the community conformant, so `none` is a supported state.

**A BLACKHOLE route (received or tagged on export) reaches an eBGP peer only if that peer agreed.**
RFC 7999 Section 3.1: "In a bilateral peering relationship, use of the BLACKHOLE
community MUST be agreed upon by the two networks before advertising it." The
agreement is the peer's `blackhole` container listing `blackhole` (65535:666).
On egress, a route whose transmitted COMMUNITIES will carry BLACKHOLE — whether
learned from a peer or added by an export `policy { statement }` or egress
community tag — is withheld from an eBGP peer whose container does not list it,
and when the peer held an earlier generation of the route it is withdrawn. iBGP
sessions (an RFC 7705 migration session included) and route-server clients still
receive it: an iBGP session is one network, and Section 3.1 hands the
multilateral case to the operator's policy.

When a committed reload edits a peer's or dynamic group's `blackhole`
container — or edits a `policy address-group` referenced by
`blackhole prefixes @<group>` — `bgp-filter-community` and `bgp-rib`
re-resolve the blackhole authorizations from the updated `policy` section
(both plugins read `policy` through `ConfigReads`). `bgp-filter-community`
emits a scoped `bgp:filter-definition-changed` (`phase: "commit"`) notice (or
an unscoped notice for a global `bgp`-level `blackhole` or policy-group edit).
The reactor then re-judges what affected established peers already hold. It
withdraws BLACKHOLE routes when agreement is removed and advertises eligible
routes when agreement is added. A rolled-back reload advances watermarks on
apply and rollback and sends no UPDATEs or withdrawals.

Each `blackhole prefixes` list (at the `bgp`, `group`, or `peer` level)
resolves `@<group>` members before cumulative merging across levels. Literal
`none`, a group holding `cidr [ none ]`, or an empty complement adds zero
authorizations and does not erase prefixes inherited from an enclosing level or
create a default `65535:666` agreement on its own. Prefixes with host bits set
are refused at validation and commit.

<!-- source: internal/component/bgp/blackholecfg/blackholecfg.go -- Extract, Raw.Resolve, Parse -->
<!-- source: internal/component/bgp/plugins/filter_community/blackhole.go -- blackholeReadvertiseRefused, blackholeCommunitiesRefused, blackholeEgressRefused -->
<!-- source: internal/component/bgp/plugins/filter_community/community_filter.go -- communityFilterDecls, evaluateCommunityFilter -->
<!-- source: internal/component/bgp/plugins/filter_community/filter_community.go -- egressFilter, egressFilterWithCommunities, newCommunityConfigTx, publishCommunityConfig, changedCommunityExports -->
<!-- source: internal/component/bgp/plugins/filter_community/yang/ze-filter-community.yang -- community-filter-fields -->
<!-- source: internal/component/bgp/plugins/filter_community/filter.go -- applyIngressFilter, applyRelationTagInInstance -->
<!-- source: internal/component/bgp/plugins/filter_community/scrub.go -- scrubOwnGACommunities -->
<!-- source: internal/component/bgp/plugins/filter_community/blackhole.go -- blackholePropagationGuard -->

## Suppressing communities on egress

`session { community { send ... } }` selects which community attribute types
leave on a session. The list takes `standard`, `large`, `extended`, `all`, or
`none`. Unset is `all`.

```ze
policy {
    prefix-list own-prefixes {
        entry own-net { prefix 198.51.100.0/24; }
    }
    statement own-export {
        rule allow-own {
            when { prefix-list own-prefixes; }
            action accept;
        }
    }
}
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer transit-a {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn { remote 65001; }
            community { send [ standard ]; }
        }
        filter {
            import { final accept; }
            export { filters [ own-export ]; final deny; }
        }
    }
}
```

A type that is not selected is removed from every UPDATE sent to that peer, on
both forward rails. Two attributes are the exception and they are refused out
loud rather than silently: `OTC` (RFC 9234 Section 5) and `ORIGINATOR_ID` (RFC
4456 Section 8) must be preserved unchanged once set, so a suppression of either
is logged and not applied.

Two standard communities also stay when `standard` is not selected: LLGR_STALE on
any route that carries it, and the NO_EXPORT that Ze attaches to a long-lived stale
route for an internal neighbor without LLGR.

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- session/community/send -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyFactsSendCommunity, applyTreatmentCommunities -->
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- isPreservedValue, keepPreservedValues -->

## Route-server control communities

When ze runs as a route server, a client can steer its own routes by tagging them with communities the route server reads and then removes. A peer becomes a route-server client with `rs-client true` under its `session` block; the communities below are only interpreted for such peers.

| Community | Meaning |
|-----------|---------|
| `0:<asn>` | Do not advertise this route to `<asn>`. |
| `<rs-asn>:<asn>` | Advertise this route ONLY to the listed ASNs. |
| `<rs-asn>:0` | Do not advertise this route to any client. |
| `<rs-asn>:101:<asn>` | Large community. Prepend the route server's ASN once to the AS_PATH sent to `<asn>`. |
| `<rs-asn>:102:<asn>`, `<rs-asn>:103:<asn>` | Large community. The same, two or three times. |

A whitelist wins over a blacklist: if a route carries any `<rs-asn>:<asn>` tag, only the listed ASNs receive it and `0:<asn>` tags on the same route are not consulted.

A prepend request whose `<asn>` is `0` applies to every client. When a route carries a request for a client and one for every client, the client's own wins; when it carries two for the same client, the larger count wins.

Without a prepend request a client receives the AS_PATH exactly as the route server received it, as RFC 7947 Section 2.2.2.1 recommends. That section makes the rule a SHOULD NOT rather than a MUST NOT only to stay compatible with older clients that still reject a route whose first AS is not the route server's. A route that carries the request is its sender asking for the change, so the prepend is applied only to such a route, and only toward the client it names.

These are control tags, not attributes to pass on. The route server strips every one of them from the route before forwarding it, and with them every large community whose first field (the Global Administrator) is its own ASN, whatever the other two fields hold, so a client never sees another client's steering instructions or the route server's own. A route carrying several control communities has all of them removed, not the first one. Communities the route server does not recognise are forwarded untouched and in their original order, so a client's own tagging survives.

`65535:666` is NOT one of these. RFC 7999 BLACKHOLE steers no route-server forwarding and is never stripped, so a client's blackhole request reaches the other clients as the client wrote it. Ze's own answer to a received BLACKHOLE is the per-session `blackhole` container and the ingress `blackhole-propagation` leaf, both above.

```
# Client tags a route: keep it away from AS 64998, and let AS 65002 have it.
# The route server removes both tags; 65001:100 reaches AS 65002 unchanged.
community [ 0:64998 65000:65002 65001:100 ]
```

A control community decides about a ROUTE, not about a MESSAGE. One UPDATE can carry withdrawn routes and an announcement together. The withdrawn routes carry no attribute and were tagged by nobody, so a client the announcement excludes still receives the withdrawals in that UPDATE. Without that, an excluded client would keep a prefix an earlier UPDATE did advertise to it, and ze could not take it back until the session reset.

Two limits are worth knowing:

- A standard community's high half is 16 bits (RFC 1997), so a route server with a 4-octet ASN matches `<rs-asn>:<asn>` on the low 16 bits of its ASN only. Large communities match the full ASN, but only the prepend requests have a large form today: there is no large-community spelling of `0:<asn>`, `<rs-asn>:<asn>` or `<rs-asn>:0`.
- Stripping is ze's own forwarding behaviour. RFC 7947 expects per-client import and export policy but prescribes no mechanism for it (Section 2.3.2.1 offers per-client RIBs as "the most portable method"), so a different route-server implementation may leave these tags in place.

Behaviour change: earlier versions of ze read the prepend requests and then ignored them, and forwarded the route server's large communities to every client. A route that carries a prepend request now has the prepend applied, which changes path selection at the client it names, and a client policy that matched the route server's large communities no longer sees them.

`ze_bgp_attr_mod_remove_buffer_refused_total{attribute}` counts removal buffers a
handler refused because they were not a whole number of wire values. The refusal
is silent on the wire, so a non-zero value is the one signal that a producer is
violating the arity contract and that an attribute went out unchanged.

<!-- source: internal/component/bgp/wireu/community.go — ParseCommunityPolicy, ShouldForwardTo, StripControlCommunities, StripLargeControlCommunities, RSPrepend -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go — general forwarding rail; forward_rs.go — route-server fast path -->

## Redistribution

The top-level `redistribute` block moves selected routes between protocol RIBs. Redistribution is separate from ordinary per-peer BGP filtering, but the resulting routes still pass through the destination protocol's policy and loop-prevention rules.

Use named destinations and specify the source protocols deliberately. Avoid broad two-way redistribution unless the topology and loop controls have been proven. Connected, static, kernel, OSPF, IS-IS, and BGP route sources have different ownership and withdrawal behaviour.

See [Route filters and redistribution](../redistribution/index.md) for the current chain rules and configuration syntax.

## Verify policy

For r1 and r2, use the [lab checks before and after a policy change](#reject-one-prefix-on-r1).
The examples here use transit peers.

`show policy chain [import|export] | limit peer <selector>` reports each effective direction as an object containing
`filters` and `final`, including a configured direction with no filters.
Peer detail reports the same policy under `import-policy` and `export-policy`,
and `show policy test` reports it under `policy`. The `final` is the one the
session applies when the chain ends:

| Policy and session | `final` | `final-source` |
|--------------------|---------|----------------|
| Configured policy | the configured `accept` or `deny` | omitted |
| No policy, EBGP session | `deny` | `rfc8212` |
| No policy, ordinary learned export on IBGP | `deny` | `learned-export-policy` |
| No policy, other IBGP direction or explicit role output | omitted; the direction is omitted when it has no automatic filters | omitted |
| No policy, dynamic peer not yet established | `undetermined` | omitted |

`final-source: rfc8212` marks the reject RFC 8212 Section 3 applies to an EBGP
direction nobody configured, so it never reads as a reject you wrote. Add
`final accept` (or a filter chain) to that direction to let routes through.
A dynamic peer's session type is known only once its OPEN arrives, so its
absent direction stays `undetermined` until then.

When an EBGP session reaches Established, Ze logs one warning for each
direction RFC 8212 closes on it. The warning names the peer, the direction, and
the editor command that adds an explicit policy at the level where the peer is
configured:

```text
level=WARN msg="RFC 8212: this EBGP peer has no import policy, so Ze uses none of the routes it receives from it" subsystem=bgp.peer peer=transit-a address=192.0.2.1 direction=import fix="set bgp peer transit-a filter import final accept" then="commit now"
level=WARN msg="RFC 8212: this EBGP peer has no export policy, so Ze sends it no routes" subsystem=bgp.peer peer=transit-a address=192.0.2.1 direction=export fix="set bgp peer transit-a filter export final accept" then="commit now"
```

A peer in a group gets `set bgp group <group> peer <name> ...`. A dynamic peer
gets `set bgp group <group> ...`, because it exists only through its group.
`final accept` passes every route: write the filters you want in front of it,
or use `final deny` when that direction must stay closed, which also stops
the warning. Every new session warns again while the direction stays absent.
An internal peer with an eligible ordinary selecting owner and no export policy
gets a distinct warning: Ze sends it no routes learned from other peers, while
local announcements remain permitted. Its code is
`doctor-bgp-learned-export-no-policy`, separate from RFC8212. An eligible explicit
role, an unattached internal peer and a configured direction raise no such warning.
`ze config validate` reports the same directions before the daemon starts,
as warnings with the same words and the same fix command, so a config whose
sessions would withhold routes is visible without bringing one up
([`ze config validate`](../command-reference/index.md#ze-config-validate)).
<!-- source: internal/component/bgp/reactor/rfc8212_warning.go -- warnRFC8212AbsentPolicy, RFC8212Absences, rfc8212Fix -->
<!-- source: internal/component/config/cli/cmd_validate.go -- addRFC8212Warning -->
<!-- source: internal/component/bgp/reactor/policy_absence.go -- PolicyAbsences, learnedExportAbsences, learnedExportAbsencesForWarning -->

`ze doctor` reports the same absences for the saved configuration supplied to
its config phase. It names each peer or group and its editor fix. Repeating it
with a configuration that has an explicit policy clears the finding, including
an explicit rejecting policy. This check reports configuration, not live
OPEN state or external declarations.
<!-- source: internal/component/bgp/config/policy_absence_doctor.go -- doctorCheckBGPPolicyAbsences -->
An export dry-run simulates a learned route by default. Add `route-kind local`
to predict a local announcement instead, or `route-kind learned` to state the
default explicitly. This choice changes only the prediction: it installs no
route and grants no permission to a live writer. An internal destination with
no export policy rejects the learned simulation and accepts the local one.
A destination served by an explicit role uses that role's existing default
for either choice; an external session rejects both without export policy.
The result names its `simulated-route-kind` and marks `role-default` when the
role determines the answer. The argument is refused on import, and any value
other than `learned` or `local` is refused. Import keeps its existing default.

With a rejecting final, a pure withdrawal remains `accept` with unchanged resulting
text. On export, a mixed announcement and withdrawal reports `modify`, with only
its explicit withdrawals in the resulting text, and a filter execution failure
reports `reject` without resulting text. On import, the dry-run shows what the
session does with a denied UPDATE: the UPDATE replaces the routes the peer sent
before, so any UPDATE that announces a route, mixed or not, reports `withdraw`,
and its resulting text withdraws every route it names, its explicit withdrawals
first (`nlri del 10.82.200.0/24 10.82.1.0/24`). A filter execution failure on
import is such a denial too. A teardown reports `reject` without resulting text
in both directions; it is not a successful withdrawal.

A chain that names a library filter instance runs in the dry-run exactly as on
the session, without counting or logging a failure: a member's trace entry
shows what it set in `delta` (for example `local-preference 200`), and why it
failed in `error`. A single-filter override on such a chain runs that one
filter the same way, followed by the policy's final. A filter reading a
session fact (`peer-name`, `peer-as`, `rs-client`, ...) sees the peer you
named, on import as the sender and on export as the destination. The pasted
UPDATE came from no peer, so on export the `source-*` facts are absent, and
a metadata set on import lasts only for the test.

The dry-run covers the per-peer external-policy stage, not the full ingress
protocol pipeline. An active named in-process check appears in `trace` with
`action: not-evaluated` and empty `text-after`; it is not an accepting filter
invocation. The overall `action` describes the external-policy stage and its
final only, not whether that unevaluated guard would pass on a live session.
A single-filter override selecting an in-process check is refused with an
explanation; exercise it with an UPDATE on the peer session instead. Inactive
references do not execute and have no trace entry.

If a path attribute cannot be displayed, `reason` names it and explains why.
For example, a malformed AS4_PATH leaves the encoded AS_PATH visible in the
route text. The `action` field still gives the policy decision.

When the remote AS is unresolved, the overall action is `undetermined` and
`reason` tells you to wait for establishment and repeat `show policy test`.
No filter executes, including a single-filter override. Trace and text are empty.
`policy` reports the simulated class's final, with `undetermined` for an absent
final whose session type is unresolved. A known internal learned-route rejection
uses `final-source: learned-export-policy`, distinct from `rfc8212`.
<!-- source: internal/component/bgp/reactor/policy_dryrun.go -- PolicyDryRun -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- policyInfo, absentPolicyInfo -->

Use the same route at each boundary:

```console
ze cli -c "show rib bgp | limit peer transit-a"
ze cli -c "show rib bgp | best"
ze cli -c "show bgp irr check transit-a 192.0.2.0/24"
ze cli -c "show rib bgp | limit peer transit-b"
```

Confirm:

1. The route is present or absent at the expected import boundary.
2. The best-path result carries the intended local attributes.
3. Exported attributes match the destination peer's policy.
4. A rejected route does not reappear through redistribution.
5. A policy reload completes without warnings or partial application.

## Related guides

- [BGP peering](../bgp-peering/index.md)
- [BGP resilience](../bgp-resilience/index.md)
- [IRR filtering](../irr-filtering/index.md)
- [RPKI origin validation](../rpki/index.md)
- [Route injection](../route-injection/index.md)


## Related tasks

- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.
- [Set peer roles](https://ze-software.net/release/master/guides/bgp-role/) — Use RFC 9234 roles to prevent route leaks.
- [No routes received](https://ze-software.net/release/master/guides/production-diagnostics/#3-bgp-routes-not-received) — Check the sender and the import policy.
- [No routes advertised](https://ze-software.net/release/master/guides/production-diagnostics/#4-bgp-routes-not-advertised) — Check route selection and export policy.
- [Validate origins](https://ze-software.net/release/master/guides/rpki/) — Choose how to handle an invalid route.
- [Blackhole policy](https://ze-software.net/release/master/guides/configuration-model/#blackhole-honoring-rfc-7999) — Configure which community a peer may use.


## Feature overview

- [BGP Policy and Communities](https://ze-software.net/release/master/features/#feature-bgp-policy) — Control what neighbours receive using BGP community policy.


## Implementation evidence

- [BGP Protocol](https://ze-software.net/release/master/reference/feature-status/#feature-bgp-protocol) — This status and test coverage apply to the whole feature.
- [RFC 1997 well-known community suppression](https://ze-software.net/release/master/reference/feature-status/#feature-rfc-1997-well-known-community-suppression) — Check support, known limits and tests.
- [RFC 7999 BLACKHOLE](https://ze-software.net/release/master/reference/feature-status/#feature-rfc-7999-blackhole) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
