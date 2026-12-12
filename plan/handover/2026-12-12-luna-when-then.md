# Luna’s implementation plan for packet rules using `when … then`

## Start here

Thomas asked to change “from ... then” to “when ... then”. This plan covers the two Ze packet rule types found on main at `c302de7dbb`. Research only is complete. No implementation, test run or design approval is recorded here. Start when assigned this work. Follow AGENTS.md and the checkout’s spec and approval process. If a spec now owns the rename, reconcile this plan there before editing. Keep one owning record. Do not push without an explicit order.

Read `ai/META-DECISIONS.md` (Ze is pre-release), `ai/doors/config-yang.md`, `ai/rules/config.md`, `docs/architecture/config/syntax.md` (retired keywords and schema evolution), and the firewall and policy-routing guides. Check upstream before editing and inspect the shared checkout for overlapping changes. Read the Go style guide before Go edits. Use the main checkout. Preserve concurrent work.

## What an operator should see

| Context | Current | Required |
|---|---|---|
| Firewall | `term ssh { from { protocol tcp; destination-port 22; } then { accept; } }` | `term ssh { when { protocol tcp; destination-port 22; } then { accept; } }` |
| Policy routing | `rule web { from { protocol tcp; destination-port 443; } then { table 100; } }` | `rule web { when { protocol tcp; destination-port 443; } then { table 100; } }` |
| Editor | `set firewall table wan chain input term ssh from protocol tcp` | `set firewall table wan chain input term ssh when protocol tcp` |
| Policy editor | `set policy route edge rule web from destination-port 443` | `set policy route edge rule web when destination-port 443` |

Change only the condition immediately beneath a firewall table’s chain term or a policy route’s rule. Keep names, comments supplied by operators, order, match semantics, interface scope, actions and defaults. A term named `from` remains legal. Preserve bus sender selectors, `allow-from`, BGP policy statements (`when`, `set`, `action`), ExaBGP FlowSpec input (`match`, `then`), Linux rule syntax and foreign configurations. Never globally replace a word.

## Five work packages, in order

### 1. Pin down the failure before making the rename

Extend the current tests in the packages below. Use existing setup helpers and real entry points. Record which new assertions fail on the baseline and why. Keep original assertions for unrelated behavior. Follow the independent test-judge rule for protected tests and fixtures.

* In `internal/component/firewall/contribution_replace_test.go`, reuse the authorized process setup in `TestContributionAuthorizedByCompiledIdentity`. Install a known table, then submit a replacement through `tablesReplaceHandler`. Include one valid term and one stale term. Check the error names the stale field and replacement. Read back the original table and verify neither partial installation nor withdrawal occurred. Repeat with both keys present. A refusal for an unreserved owner proves nothing about parsing.
* In `internal/component/firewall/config_test.go` and `internal/plugins/policyroute/config_test.go`, pass the corresponding JSON rule objects through the real readers. Assert the protocol, port, action and exact match count or fields. Cover old-only, mixed, malformed, empty and omitted match blocks. A successful parse alone can hide a lost condition.
* Use the native hierarchical, set and set-with-metadata readers with the linked modules. Assert both new examples load and round-trip, both old paths refuse with a useful `when` correction and a valid bus `receive from` still parses. Include a term named `from` with a `when` child.

### 2. Change the four YANG sources and their readers together

| Source | Exact change |
|---|---|
| `internal/component/firewall/yang/ze-firewall-conf.yang` | Under `list term`, change `container from` to `container when`. Rename `grouping from-block` and its `uses` to `when-block`. Update term help and descriptions, including port guidance. |
| `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` | Under `list rule`, change `container from` to `container when` and update the empty-block description. |
| `internal/component/firewall/plugins/irr/yang/ze-firewall-irr.yang` and `internal/component/firewall/plugins/domain/yang/ze-firewall-domain-group.yang` | Change both augment targets to `/fw:firewall/fw:table/fw:chain/fw:term/fw:when` and correct descriptions. |
| `internal/component/firewall/config.go` | In `parseTerm`, read `m["when"]`, rename `parseFromBlock` to `parseWhenBlock` and update references and the error prefix to `when: %w`. |
| `internal/plugins/policyroute/config.go` | In `parsePolicyRule`, read `m["when"]` and use `when: %w`. Keep `parsePolicyMatch` and the existing action logic. |
| `internal/component/firewall/plugins/irr/config.go` and `internal/component/firewall/plugins/domain/config.go` | Both `extractRefsFromConfig` functions must read `termData["when"]`. Rename the IRR helper `extractFromBlock` and its callers. Verify both source and destination references. |

In both rule readers, reject the presence of the old key even if null or accompanied by `when`. Distinguish an absent block from an invalid present value. Refuse a non-object at the raw JSON boundary. Preserve the existing representation of intentionally empty native blocks, checking the actual serializer first. Keep the empty table map withdrawal contract.

Register `from` under the schema parents `firewall/table/chain/term` and `policy/route/rule` with `config.MustRegisterMisplacedBlock` from the respective owners. Supply `when` as the replacement. Check list-entry and set diagnostics. Keep feature names out of generic parser code and the global retired-keyword table. Apply the pre-release rule of one spelling and manual correction of old files. Regenerate YANG glue through the launcher. Never edit cached compiled Go declarations.

### 3. Follow each path that bypasses ordinary file parsing

* `internal/plugins/container/network/tables.go` — rename `leafFrom` to `leafWhen` with value `"when"` in outbound, bridge and published-port terms. In the same package’s `policy.go`, change `forwardAccepts` and `acceptingTerm` to use it. Feed generated JSON to the firewall reader. Assert the actual prefixes, interfaces, translated ports and protocols survive.
* `internal/component/firewall/register_contribution.go` — verify `tablesReplaceHandler` rejects stale payloads through the shared parser before `replaceContributedTables`. The RPC envelope stays the same. A separate parser here would duplicate the rule.
* `internal/component/firewall/cmd/show.go` — in `formatTerm`, print `when {` for terms with matches. Exercise `ze firewall show`. In `internal/component/ike/engine/doctor_esp_form_fast_path.go`, change the fix from `from protocol esp` to `when protocol esp`. Parse both container and IPsec doctor suggestions in the editor with a suitable base configuration.
* Check CLI completion, web editing, gNMI paths, plugin sections and the schema-derived backend checks. These follow the schema. Investigate any stale result at its producer before adding special cases.

### 4. Convert repository inputs and current documentation

Use these searches as discovery aids before and after editing. Inspect the parent of each match. For programmatic config transformations use Ze’s parsed tree or set commands. Never infer structure from a search hit.

```sh
rg -n 'container (from|when)|fw:term/fw:from|from-block|from/then' internal -g '*.yang'
rg -l '(^|[[:space:]{])from[[:space:]]*\{|term/from/|rule/from/|(term|rule) [^ ]+ from |"from"[[:space:]]*:|from protocol esp|leafFrom|parseFromBlock|extractFromBlock' internal cmd pkg test docs features website demos examples deploy -g '!compiled.go'
rg -n '"from"|from: %w|from block|from-block|from/then' internal/component/firewall internal/plugins/policyroute internal/plugins/container/network -g '!compiled.go' -g '!*.json'
```

* Include Go literals, split strings, JSON map keys, expected output, inline shell generators, negative fixtures, package-local smoke cases, benchmarks and lab configs. Inspect `internal/test/fixture/` especially `firewall_prefix_reload.go`, `storage_restore_filters.go`, `netfilter_fixture_domain_group_restart.go` and `plugin_fixture_07_irr.go`. Check `internal/le/test/deployment/vppevidencescenarios.go`, IRR completion, firewall YANG grouping tests and model enum paths.
* Review `test/{firewall,policy,parse,plugin,container,reload,ui,editor,web}`, IPsec, PPPoE, topology and VLAN/QoS lab inputs. Preserve the intended failure of every negative test. For example, an invalid prefix must still reach prefix validation. An unknown-key error would invalidate that proof.
* Update the firewall, policy-routing, IPsec and VyOS migration guides, firewall feature source, website AS112 and FTTP CPE examples and current home-router commands. Check outstanding plans for examples that would generate stale config. Preserve historical quotes and foreign input. Review the frozen site schema and mirror fixtures as a pair. Their historical comparison is separate from generating the live reference.
* Regenerate the backend matrix and current reference from their owning sources. Confirm connection-mark and hop-limit now appear beneath `/firewall/table/chain/term/when/`. Explain that old files, scripts, saved edits, backups and rollback revisions with those paths need correction before reuse. Leave operator storage alone.

### 5. Prove the behavior and report the result

Main thread runs jobs serially from the checkout. Use the checkout’s named build for uncommitted changes. Read the log for actual test names and skips. Use the registered runner timeouts. On a failure, correct the cause and rerun the affected check.

```sh
./le job report
./le --name session yang glue update
./le --name session yang glue check
./le --name session test unit pkg path ./internal/component/firewall/... path ./internal/plugins/policyroute/... path ./internal/plugins/container/network/
./le --name session test unit pkg path ./internal/component/config/... path ./internal/component/cli/ path ./internal/component/web/ path ./internal/component/gnmi/
./le --name session test unit pkg path ./internal/component/ike/engine/ path ./internal/plugins/irr/ path ./internal/plugins/firewall/...
./le --name session test functional firewall
./le --name session test functional policy
./le --name session test functional parse
./le --name session test functional container
./le --name session test functional plugin
./le --name session test functional reload
./le --name session test functional editor
./le --name session test functional web
./le --name session doc yang-contract update
./le --name session doc check all
git diff --check
```

Run other changed packages and reached UI and lab scenarios through their registered runners. Inspect `./le --name session test functional list` for current suite names. Use the appropriate Linux test environment for kernel behavior. Keep the work open if required coverage is unavailable. Record the missing test, reason and next command. Never use a whole-tree verification run.

| Evidence required | Pass condition |
|---|---|
| Firewall with default drop | TCP to port 22 matches the SSH term. TCP to port 23 and UDP to port 22 miss it. Reversing two overlapping terms changes the winner according to configured order. |
| Policy route bound to one interface | TCP to 443 on that interface selects table 100. A different port or interface misses the rule. Existing rule order and tie-breaking still hold. |
| Omitted or empty conditions | An intentional catch-all retains its scope, including any policy interface restriction. A stale or malformed input never becomes a catch-all. |
| Reload and restore | A valid edit changes only the intended match. A refused reload retains the previous active rules. A saved new-format config reloads with identical matches. |
| Dynamic and generated rules | IRR, DNS groups, NAT and published-port terms retain all conditions. A refused contribution leaves the previous owner state intact. |
| Operator interfaces | New paths complete, edit, serialize and read back. Old paths fail clearly. Both doctor fixes parse. Existing bus and route-policy syntax still works. |

Review the final diff against the inventory. Classify remaining hits as unrelated syntax, intentional rejection tests, diagnostics or historical evidence. Resolve every unexplained hit. Obtain an independent review focused on silent loss of conditions and weakened negative tests. Report paths changed, named passing checks, actual failures and skips, and compatibility impact. Follow the repository commit workflow. Remove this handover through that workflow when its items have landed or moved into their owning spec.
