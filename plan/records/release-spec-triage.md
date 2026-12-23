# Release spec triage

One verdict per spec under `plan/release/`, so that nobody reads them all again
to answer "is this needed for the first release?". These are an agent's
recommendations from each spec's release reason and, where that was generic, the
opening of its Task. An independent agent then tried to refute every `later` fix,
every `drop` and twelve `later` validation specs, reading code where the verdict
turned on it. The `needed` rows were not checked against the code, so a fault
there can already be fixed. Thomas has not approved the verdicts, and no spec was
moved or removed because of this page.

Judged at: 617c2880ff

**Keeping it current.** Read only what changed since that commit, judge those
rows, then update the line above:

```
git diff --name-status <judged-at commit> HEAD -- plan/release
```

**The question.** Would an operator running Ze normally, a peer speaking the
protocol, or an attacker plausibly meet the problem?

| Verdict | Meaning |
|---------|---------|
| needed | Somebody would meet it, or it becomes hard to change once people run the release |
| later | Real, but rare, minor, a new capability, or proof of something no one has seen fail |
| drop | No work left, or nobody would meet it |
| umbrella | No work of its own: it closes with its children |

## Fixes

| Spec | Verdict | Why |
|------|---------|-----|
| api-config-session-commit-conflicts | needed | One session silently overwrites another's commit |
| bgp-add-peer-listener-defects | needed | A dynamic group can end with no listener |
| bgp-dynamic-group-md5-listener | needed | A neighbour without the password is accepted |
| bgp-graceful-restart-rfc-defects | needed | Communities lost on the shipped restart path, against the RFC |
| bgp-graceful-restart-rfc-defects-1-deferral-forwarding | needed | A restart loses forwarding it must keep |
| bgp-labeled-unicast-labels | needed | Traffic lost, in one case with the default setting |
| bgp-link-local-only-next-hop | needed | Ze advertises a capability it only partly provides |
| bgp-otc-internet-facing-edge | needed | A broken RFC 9234 MUST NOT; ready to implement |
| bgp-received-update-counter-counts-wire-messages | needed | The received-update count reads low by default, so an operator sees a loss that never happened |
| bgp-rib-state-subtree-has-no-producer | needed | gNMI declares state it never answers; do it with improve-2-gnmi-state |
| bgp-rs-replay-reaches-the-cut | needed | A route-server client keeps a withdrawn route |
| bgp-selected-path-replay-ordering | needed | A late replay can bring back an old route |
| bgp-session-write-wedge-fast-path-holds-source | needed | One stuck client can take down another peer's session |
| bgp-session-write-wedge-plugin-parked-writer | needed | A stuck plugin stops a BGP session from recovering |
| bgp-validation-change-nlri-keyed-consumers | needed | VPN and EVPN routes that became invalid stay in use |
| bgp-withdraw-only-exported-routes | needed | Peers keep routes Ze must withdraw |
| bmp-late-attach-and-forked | needed | A collector misses peers that were already up |
| bmp-sflow-export-rfc-defects | needed | Session closes reported wrongly, against the RFC |
| bridge-member-removal-never-detaches-port | needed | A removed port keeps forwarding |
| config-bound-authority | needed | A ring size the card refuses is only logged, so the setting does nothing |
| config-restore-filter-inputs | needed | A restore can change what the filters and firewall accept |
| config-verify-rejects-unknown-keys | needed | A mistyped setting is accepted in silence |
| config-yang-accepted-input-correctness | needed | Accepted configuration with the wrong effect |
| config-yang-list-key-leaf-list | needed | Thomas ruled it, and a new refusal is easiest before release |
| config-yang-one-definer-per-node | needed | Required-setting checks vanish in shipped builds |
| config-yang-rpc-mandatory-defaults | needed | A missing mandatory field is read as zero |
| config-yang-when-unique-choice | needed | Declared configuration rules are not enforced |
| crash-capture | needed | Accepted crash-dump configuration is not proven to work |
| daemon-runtime-one-off-defects | umbrella | |
| daemon-runtime-one-off-defects-1-core | needed | Log levels stop applying; the buffer item can wait |
| daemon-runtime-one-off-defects-2-config-plugin-map | needed | All peers can silently fail to load |
| daemon-runtime-one-off-defects-3-plugin-infra | needed | Pressing Tab can run a command |
| daemon-runtime-one-off-defects-4-hub-runtime | needed | Reloads dropped behind staged changes |
| daemon-runtime-one-off-defects-5-api-surfaces | needed | Seven looking-glass, BMP and RIB tests recorded red, six never diagnosed; later if they now pass |
| daemon-runtime-one-off-defects-6-provision-ipxe | needed | Network install serves files that cannot boot |
| declared-commands-without-leaves | needed | Fourteen commands do not work from web, MCP or REST |
| editor-pipe-chain-partitioned-by-the-daemon | later | The same pipes work in the normal CLI |
| editor-refusal-names-the-active-entry | needed | config-yang-accepted-input-correctness waits on it for one criterion |
| every-binder-root-stops-and-starts-around-an-address-move | needed | Services must survive an address change |
| fib-lfa-backup-takeover | needed | Fast reroute is accepted and never switches over |
| gnu-option-syntax-across-every-program | needed | Command syntax is hard to change after release |
| iface-address-reorder-moves-primary | later | Only on reordering addresses; a restart fixes it |
| iface-apply-on-device-appear | needed | A late or replaced network card stays unconfigured |
| iface-delete-parent-before-vlan-rolls-back | needed | Deleting an interface with a VLAN fails at random |
| iface-ethernet-speed-duplex | needed | Its Task records that Thomas wants it before the first release |
| iface-offload-failure-surfaced | needed | The commit succeeds and the setting does nothing; only a log line says so |
| iface-resolution-across-the-plugin-boundary | needed | A plugin can bind the wrong interface in silence |
| iface-route-arbitration | needed | Two uplinks can install competing default routes |
| iface-tunnel-identity-collision | later | The commit already fails |
| improve-2-gnmi-state | needed | gNMI returns configuration when asked for state |
| interface-monitor-container-names-no-behavior | needed | A setting that does nothing; removing it is small |
| ipsec-local-address-explicit | needed | Thomas ruled it, and the configuration form changes |
| irr-policy-per-session-evaluation-crosses-commit | needed | A commit can let in a route no configuration accepts |
| names-never-through-resolv-conf | needed | Thomas ruled it, and it is a security matter |
| netlink-receive-buffer-ceiling | later | Only bursts on a host with stock kernel limits |
| network-services-1-iface-dataplane-defects | needed | Interface routes and DHCP leases go wrong; its VPP part waits |
| network-services-one-off-defects | needed | DHCP and DNS serving defects |
| no-built-in-servers | needed | Thomas ruled it, and defaults are hard to remove later |
| one-owner-per-domain-fact | umbrella | |
| one-owner-per-domain-fact-1-bgp | needed | Best path can treat an AS migration session as external |
| one-owner-per-domain-fact-2-non-bgp | needed | Item 3 only: VRRP turns off the kernel source check the firewall turns on; the rest can wait |
| outbound-source-address-explicit | needed | Thomas ruled it, and the configuration form changes |
| peer-deactivate-and-bulk-route-purge | needed | Deleting a peer leaves the daemon and file in disagreement |
| peer-leaves-the-peer-parser-never-reads | needed | Accepted peer settings are ignored |
| pki-certificate-issuance-rfc5280 | needed | Strict clients refuse Ze's certificates |
| plugin-declaration-names-a-path-it-serves | later | Needs a faulty third-party plugin |
| plugin-event-bus-across-the-process-boundary | needed | redistribution-producer-exit-withdrawal waits on it |
| plugin-startup-stall-covers-stage-work | later | Needs a plugin that hangs during start |
| radius-failed-send-uses-no-retry | needed | One lost packet can refuse a login |
| reactor-tuning-leaves-reach-no-reader | needed | Accepted tuning settings are ignored |
| redistribution-producer-exit-withdrawal | needed | Routes stay installed after their source is gone |
| review-sdk-boundary-versioning | needed | The plugin contract is hard to change after release |
| review-typed-config-decode | needed | A reload can check one configuration and apply another |
| rfc4861-ze-owned-must-gaps | needed | RFC requirements of a shipped capability |
| rpki-invalid-accepted-and-state-policy | needed | Origin validation must follow the policy |
| shell-reaches-every-daemon-command | needed | 33 commands missing from the shell; part of the command tree |
| show-bgp-one-name-for-the-peer-address | needed | Output field names are hard to change after release |
| show-bgp-operators-over-identity-keyed-rows | later | Extra address details missing in some views |
| show-bgp-rib-best-row-top-level-fields | needed | Output shape is hard to change after release |
| single-owner-reload-reconcile | umbrella | |
| single-owner-reload-reconcile-1-tx-conformance | needed | A reload can start a plugin on an unchecked configuration |
| single-owner-reload-reconcile-2-iface-reconcile | needed | A link flap can be taken for a duplicate address |
| single-owner-reload-reconcile-4-web-form-atomic-save | needed | A refused web form is half saved |
| software-version-mode-implements-two-of-four | needed | Two accepted values do not do what they say, and the fix changes the plugin contract |
| srv6-evpn-label-width | needed | Valid EVPN routes over SRv6 are left out, and an RFC 9252 MUST is skipped |
| standalone-pipe-enrichment-and-chaining | later | Convenience of a standalone tool |
| start-from-an-accepted-configuration | needed | One bad value leaves the router unreachable |
| start-survives-a-refused-value | needed | One bad value stops the start, or a peer loses its password check |
| startup-deferred-reapply-idempotency | needed | An unrelated commit closes every RPKI session |
| tombstone-forwarding-policy | needed | Wrong behaviour towards external peers by default |
| typed-identity-keys | needed | Peer key only: a peer address written in another spelling misses its role policy |
| update-block-name-is-the-list-key | needed | Thomas ruled it, and it removes a configuration form |
| validation-walks-every-schema-section | needed | Declared checks never run |
| web-field-save-loses-typed-value | needed | The web editor can lose the last value typed |
| wire-or-delete-unreached-code | needed | Only features the documentation promises; dead code can wait |
| yang-command-arguments-by-leaf-name | needed | Commands cannot run from web or MCP |
| yang-defaults-applied-once | needed | Ze shows a default it does not use |
| yang-feature-opt-in-missing-build-refusal | needed | It changes the configuration form |
| yang-single-source-of-truth | needed | Accepted settings do nothing |

## Validation

| Spec | Verdict | Why |
|------|---------|-----|
| a-gate-reports-the-population-it-judged | needed | The release check can pass without testing everything |
| a-test-passes-at-any-concurrency | later | Test timing; no operator meets it |
| as4path-same-update-proof | later | Extra proof; unit evidence exists |
| bcp194-0-umbrella | umbrella | |
| bgp-mp-attribute-first-wire-proof | later | Attribute order on raw and generic routes only |
| bgp-pcap-decode-real-capture-fixture | later | Extra test of a reader that exists |
| bgp-reload-rich-peer-no-bounce | needed | Peers must survive a reload; one test |
| config-leaf-consumption-gate | later | Tooling; the known ignored settings have their own fixes |
| excluded-requirement-owes-an-observable-test | later | RFC bookkeeping |
| feature-maturity-declared | later | Website and documentation labels |
| finish-report-bus | later | An old observation nobody has reproduced |
| followup-pki-chain | drop | The spec says no work is left; close it |
| followup-rfc-enrollment | later | RFC bookkeeping |
| gr-fixtures-bypass-config-loading | later | Test construction |
| home-cpe-lab-guide-construct-coverage | later | Wider coverage of a migration guide |
| inherited-functional-proof | needed | Forwarding and IPsec recovery still lack an end-to-end test |
| installed-count-memory-magnitude-undisclosed | later | One missing figure in a guide |
| interop-checkers-cannot-pass-on-an-empty-read | needed | Tests against other routers can pass without checking anything |
| interop-suite-red | needed | Failures against other routers must be understood |
| kernel-capability-gate | needed | Built; only a boot proof and closure remain |
| lab-containers-least-privilege | later | Protects the test machine, not the product |
| osx-interface-listing-check | later | macOS is not a release target |
| policy-existing-actions-proof | later | Extra proof of existing actions |
| prefix-count-installed-proven-against-a-real-peer | later | Extra proof of a non-default mode |
| qemu-nightly-guests-run-ze-system | needed | Five labs test a system Ze does not ship; ready |
| registry-run-engine-test-seam | later | Test construction |
| release-audit-0-umbrella | umbrella | |
| release-audit-1-surface-inventory | needed | The list of what the release exposes |
| release-audit-2-bgp-protocol | later | An open-ended search for problems |
| release-audit-3-config-cli | later | An open-ended search for problems |
| release-audit-4-web-lg-api | later | An open-ended search for problems |
| release-audit-5-plugins-rib | later | An open-ended search for problems |
| release-audit-6-system-linux | later | An open-ended search for problems |
| release-audit-7-resilience-security | needed | Attackers look for what normal use never shows |
| release-audit-8-docs-onboarding | needed | A new user meets this first |
| release-evidence-gate | needed | Decides what must be green to release; ready |
| restore-path-exceeds-create-path | drop | A hunt for a kind of bug, with none observed |
| rfc-clause-scoped-proof | later | RFC bookkeeping |
| rfc-evidence-strength-0-umbrella | umbrella | |
| rfc-evidence-strength-1-targeted-mutant-ratchet | later | Stronger proof of tests that exist |
| rfc-evidence-strength-2-revert-upgrade-burndown | later | Stronger proof of tests that exist |
| rfc-evidence-strength-3-owed-musts-and-enrolment | needed | AC-9 only: a published RFC 1334 figure may claim too much; the missing tests can wait |
| rfc-evidence-strength-4-prose-second-walk | later | RFC bookkeeping |
| rfc-external-program-verification | later | How the public figure is counted |
| rfc-ledger-rows-for-the-thirty-two-undeclared | later | RFC bookkeeping |
| rfc-requirement-reattribution | later | RFC bookkeeping |
| rfc-scheduled-debt-marker | later | RFC bookkeeping |
| rfc-weak-verdict-proof-gaps | needed | Its first criterion only; the spec says the second can wait |
| rfc4861-rfc8106-enrolment | later | RFC bookkeeping; the faults are in rfc4861-ze-owned-must-gaps |
| rfcgate-6-supported-extraction-signoff | later | RFC bookkeeping |
| showcase-live-config-proof | later | Extra proof of a repaired fault |
| site-rfc-recorded-data | later | Website graphs |
| stress-sweeps-abandoned-namespaces | drop | Leftovers of a killed test; no operator meets it |
| test-children-run-in-the-checkout-root | later | Test construction |
| test-synchronisation-is-a-fence-never-a-clock | later | Test timing |
| validated-construction-phase1-proof | later | Extra proof of delivered code |
| wire-edit-2-deferred-ci-substitution | drop | Holds one question for Thomas and no work: answer it and close |
| wire-edit-5-fanout-dedup-deferred-fanout-ci | later | Extra proof of delivered code |

## Delivery

| Spec | Verdict | Why |
|------|---------|-----|
| appliance-console-log-level | needed | Every appliance waits on a slow debug console |
| appliance-image-third-party-notices | needed | The image ships other people's software without their notices |
| finish-appliance-qemu-evidence | needed | The appliance must be shown to boot |
| first-release-rehearsal | needed | Signing and publishing must work once before the day |
| release-distribution | needed | The release files themselves; ready |
| release-documentation-data | needed | Cannot be recovered after the release; ready |
