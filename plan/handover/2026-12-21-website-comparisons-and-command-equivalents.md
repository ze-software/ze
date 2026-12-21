## Handoff

**Spec:** none
**Branch:** main, in the shared main checkout
**Goal:** Correct the website's command equivalents page, whose vendor pairings are often wrong, and land the comparison page changes Thomas is reviewing.

### What Thomas said

His words, as typed on 2026-12-21:

- "we have a problem with the commands", pointing at the row that printed `clear interface name counters`
- "if you look at the details you will see that we do not present our command properly and I assume this is the same for otheres"
- "also our create command are not the same as junos set command (we also have set command) create is different !"
- "so there is many mistakes in that page"
- "BNG Capabilities under BGP !?", "OSPF under BGP ?", "You probably want a page called IGP, not OSPF and include ISIS"

He has ordered no push and no publication of the site. He was told that nothing from this round is committed yet.

### Status

- **Done, uncommitted, rendered in the local site: commands shown as typed.** `catalogCommand.Typed` in `internal/le/site/catalog.go` answers the usage line without its optional parts. The equivalents index, its detail pages, the CLI reference and their Markdown mirrors use it in place of the registry path. 230 of 550 commands were shown without a value they need.
- **Done, uncommitted, rendered: comparison pages.** The IGP page is new (OSPF against FRR and BIRD, IS-IS against FRR). The OSPF and BNG sections left the BGP page. The RADIUS attribute tables moved to `docs/guide/l2tp.md`. FRR's BGP-LS cell became Yes (FRR 10.7.1 has `bgpd/bgp_ls.c`). A note under the policy table says which Ze protocols have import and export filters.
- **Done, not merged: the audit of the 144 entries of `website/data/command-equivalents.json`.** Four agents rewrote them as 234 entries with one Ze command each, in `tmp/command-equivalents-audit/` (`eq-out-1.json` to `eq-out-4.json`, untracked). Nobody has reviewed their work. The mapping file itself is unchanged.
- **Remaining: merge the audit, change the page layout, add the configuration table, test, commit.** See "Edits" and "After the edits".
- **Not done, and the spec that owns each item:** IS-IS never reads or sets the attached bit. `plan/post-release/features/spec-ospf-isis-bfd-vrrp-one-off-defects.md` owns it as AC-32.

### Why the pairings are wrong

1. An entry holds a list of Ze commands and one pool of vendor commands, and `equivalentMapping.rows` prints the whole pool beside each Ze command. 43 entries hold more than one Ze command, so `show l2tp tunnel` stands beside `clear services l2tp tunnel`.
2. Runtime commands are paired with configuration statements. `create interface`, `request peer disable` and `set sysctl` act at once and save nothing. Junos and VyOS `set`, IOS XR `interface` and SR OS `configure` only change a configuration. The affected entries are `bgp-peer-admin-shutdown`, `interface-vlan-create`, `interface-address-add`, `interface-bridge-create`, `interface-dummy-create` and `sysctl-set`.
3. A command with several views is listed without its pipe. `show rib` and `show bgp peer` collect the vendor commands of about a dozen different tasks.

### The audit rules, for the four parts and for any part done again

One entry is one task, with exactly one Ze command: the registry path as the command catalogue heads it, then the pipe stages the task needs (`show rib | limit protocol bgp | hidden`). Use only pipes and `limit` keys the catalogue or the command reference documents. An entry with no Ze command stays if that is still true.

A vendor command stays only when the vendor's documentation has it, when it does the same thing to the same object (a show for a show, a clear for a clear), and when it acts as typed. A dash is better than a wrong command. `mode` is `operational`, or `configuration-mode` for a command typed in configuration mode that acts at once (`commit`, `compare`, `save`, `commit check`). `verified` needs a page that shows exactly that command. Notes state only a difference the reader must know.

Each output file is one object: `entries`, `documentation` (new sources for each vendor) and `statements` (the configuration statements taken out, each with `task`, `vendor`, `command`, `source-refs`).

The parts, by position in the committed mapping file: 1 is entries 0 to 27, 2 is 28 to 52, 3 is 53 to 98, 4 is 99 to 143. Parts 1 and 2 are the oldest entries, and their Junos, IOS XR and SR OS commands were never checked.

If an output file is missing, audit that part again under these rules. Agent reports are claims: sample each part against the vendor pages before merging.

### What the agents reported, to settle in the merge

- **Ze commands that do not do what the page implied, read in the code or catalogue.** `request commit` queues BGP updates and commits no configuration. `request halt` and `request shutdown` stop only the daemon. `clear ospf counters` and `clear isis counters` clear only the SPF history. `show uptime`, `show system cpu` and `show system memory` describe the Ze process, and `show host | get host`, `| cpu` and `| memory` describe the machine.
- **Overlaps between parts.** `config-history` (part 2) and `config-commit-history` (part 4) hold the same vendor commands. `bgp-router-overview` (part 3) may repeat `bgp-summary` (part 1). `ospf-opaque-lsas` (part 3) may repeat a split of `ospf-database` (part 2).
- **Part 2 put `commit` and `compare` in `statements`**, because their Ze equivalents are the editor commands `commit now` and `show | compare`, which the live catalog does not hold. They belong in the configuration table with the `set` lines.
- **Weak evidence.** VyOS `restart all`, `show system commit file`, the certificate fingerprint, the bare `show route-map` and `show ip route forward` rest on the VyOS source or its coverage list. IOS XR `show mpls traffic-eng tunnels` rests on a search summary. `admin save` comes from an older SR OS reference.
- **Not rechecked in part 4.** IOS XR `show context`, `show processes`, `process restart`, `show running-config`, `show crypto ca certificates`, QoS, NetFlow and socket commands; Junos `telnet`, `monitor traffic`, `traceroute monitor`, core dumps, `show system commit`, `show interfaces queue` and the L2TP clears.
- **Route rows in part 1.** `show route` is the kernel table in Ze, so the vendors' `show route` now stands beside `show rib | best`. "Routes received from a peer" uses `| pre-policy`, because `| received` lists accepted routes only. Check that `show route` and `show fib kernel` (part 4) do not claim the same vendor commands.
- **Weak evidence in part 1.** Search excerpts only: IOS XR `show bgp neighbors <peer> received routes`, `show bgp bmp summary` and `show object-group`. Existence only: the VyOS commands that cite `vyos-coverage`. Unsettled: whether SR OS `received-routes` shows routes before the import policy.
- **juniper.net redirects to networkingdocs.hpe.com.** New Junos sources use the new host. The old addresses still redirect.
- **Not checked in code.** The notes say `create interface` writes nothing to the configuration. The previous session took that from the command descriptions.

### Files Already Handled (don't re-read)

- `internal/le/site/equivalents.go`: loads and validates the mapping, joins it with the catalog in `rows`, writes the index (`equivalentSpotlight` is the top table, `equivalentIndexGroup` the full catalog) and its mirror.
- `internal/le/site/equivalentdetail.go`: one page for each command, already uses `Typed`.
- `internal/le/site/facts.go`: counts the page's figures through the same `rows`, so a layout change must keep both on one function.
- `internal/le/cli/catalog/render.go`: writes the command catalogue. Its index table still prints the registry path, the same defect, seen on GitHub and not on the site.

### Edits

None of this code has been compiled. Make edits 1 and 2 only together with the merged mapping file: the current data breaks both rules.

EDIT 1: `internal/le/site/equivalents.go`, in `validate`
- Add, directly before `for _, spelling := range entry.Ze {`:

```go
		// One entry is one task and one Ze command. A second command would be
		// printed beside vendor commands that answer the first.
		if len(entry.Ze) > 1 {
			return fmt.Errorf("vendor map entry %s names %d Ze commands (%s); give each its own entry, "+
				"with the vendor commands that do the same task",
				entry.ID, len(entry.Ze), strings.Join(entry.Ze, ", "))
		}
```

EDIT 2: `internal/le/site/equivalents.go`, in `validate`
- Add, directly before `if _, known := confidenceOrder[row.Confidence]; !known {`:

```go
				if row.Mode != "operational" && row.Mode != "configuration-mode" {
					return fmt.Errorf("vendor map entry %s: %s command %q states the mode %q; a configuration "+
						"statement is no equivalent of a command that acts at once, so move it to the "+
						"configuration table", entry.ID, vendor, row.Command, row.Mode)
				}
```

EDIT 3: `internal/le/site/equivalents.go`, `equivalentSpotlight` and the matching table of `equivalentIndexMirror`
- Replace the one row for each command with one row for each entry that has a vendor command. Its columns are the task (`entry.Intent`), the Ze command (`Typed()` of the row's command, then the entry's pipe stages), the vendors and the details link. `show rib` then appears once for each task, with the filter that answers it. In the full catalog, list only the vendor commands of entries with no pipe stage.

EDIT 4: `website/data/command-equivalents.json`, with its type and rendering in `internal/le/site/equivalents.go`
- Add a top-level `configuration` list, rendered as its own "Configuration statements" table: a task, Ze's own configuration line, and the vendor statements from the four `statements` lists. Two Ze lines are documented: `set interface ethernet <interface> unit <vlan-id> vlan-id <vlan-id>` (`docs/guide/pppoe.md`) and `set sysctl setting <key> value <value>` (`docs/guide/ipsec.md`). Take the interface address, bridge member, dummy and BGP peer shutdown lines from their YANG modules, and prove each with `ze config validate`.

EDIT 5: `internal/le/site/equivalents_test.go`
- Correct the comment of `TestTheEquivalentIndexRowNamesTheCommandAndItsDetailPage`, which still says the cell holds the registry path. Add a test for `Typed` (a value in the middle, a nested optional group, a command with no usage) and one refusal test for each of edits 1 and 2.

### After the edits

1. Render only the pages, then give Thomas the links. He reviews before anything is tested or committed (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design"). `--name session` is required, because a plain `./le` is built from committed code:

   `./le --name session site build producer docs producer command-equivalents producer cli-reference producer search`

2. Correct the index table of the command catalogue the same way, in `internal/le/cli/catalog/render.go`. Its expected-output files change, so the change goes to the test judge.
3. When he is happy, run lint and the tests below, then commit in two pieces.
   - **Comparison pages:** `docs/comparison.md`, `docs/guide/l2tp.md`, the four changed pages in `website/compare/` (`bgp.md`, `comparison.md`, `nos.md` and the new, untracked `igp.md`), `website/data/page-links.json`, `internal/le/site/docsmanifest.go`, `internal/le/site/paths.go`.
   - **Command pages:** `internal/le/site/catalog.go`, `commands.go`, `equivalents.go`, `equivalentdetail.go`, their tests and the mapping file.
4. Run a full `./le site build` after the commits, then `./le site check`.

Lint has not run on `internal/le/site` since these changes: the edit hook's run timed out each time. No Go test has run on them either. The link check passed on the comparison changes. Other modified files in the checkout belong to other sessions.

### Questions Thomas has not answered

1. 11 rows of the BGP page's Operations table are not about BGP: firewall, containers, IPv6 router advertisements, policy-based routing, sysctl management, sysctl profiles, SMART disks, IPv6 home router (RFC 7084), and three rows on path and tunnel MTU. Recommended: take them off, and add the last six to the VyOS and freeRtr page after checking both products. The answers for FRR, BIRD and the other daemons would be lost.
2. A comparison cell that starts with Yes, No or Partial is drawn as a symbol and loses the rest of its text (`colorCodeCells` in `internal/le/site/doctransform.go`): 33 cells on the BGP page and 16 on the VyOS page. "Yes (Linux only, not part of the first release)" reads as a plain tick. Recommended: keep the symbol and show the text after it.
3. He was asked to look at two entries: Containers says Yes although it is outside the first release, and Bonding says "Partial, in development". Bonding work has been committed since, so check that cell again.

Also known: the IGP page covers BIRD 2.19.2 and 3.3.2, while 2.20.1 and 3.4.1 are out. The Project Status guide is held off the site because it is out of date.

### Then

Timeout 10 minutes for each:

    ./le job run label site-lint quiet command ./le go lint run scope "./internal/le/site/..."
    ./le job run label site-unit quiet command ./le --name session test unit pkg path internal/le/site/
