# Observability, diagnostics and testing

## Observability, diagnostics, and testing matrix

<!-- comparison:observability -->

<!-- source: internal/component/telemetry/exporter/server.go -- server.start -->
<!-- source: internal/component/gnmi/subscribe.go -- handleSubscribeStream -->
<!-- source: internal/component/cmd/show/show.go -- handleShowHealth -->
<!-- source: internal/core/diagnostic/doctor_registry.go -- RegisterDoctorCheck -->
<!-- source: internal/core/crashlog/crashlog.go -- HandlePanic -->
<!-- source: internal/component/support/support.go -- Answer -->

## Evidence appendix: observability, diagnostics, and testing

<details>
<summary>Show evidence tables and source citations</summary>

### Feature inventory

<!-- comparison:observability-evidence -->

<!-- source: internal/core/slogutil/slogutil.go -- Logger -->
<!-- source: internal/analyze/export_bmp.go -- newExportDispatcher -->
<!-- source: internal/component/support/sanitize.go -- sanitizeConfig -->
<!-- source: internal/le/test/functional/suites.go -- Suites -->
<!-- source: internal/le/test/integration/gates.go -- Table -->

### Path MTU measurements

Ze can send a fixed-size probe with `show ping` or `show traceroute` and
`do-not-fragment`. To find a suitable tunnel MTU, [show mtu](../../../guides/command-reference/#show-mtu)
probes the path, subtracts the tunnel overhead and suggests a setting. For
IPsec it can measure the path with padded IKE INFORMATIONAL exchanges over
an established security association.
<!-- source: internal/component/mtu/cmd/run.go -- runMTU, measureByIKE -->

[VyOS ping](https://docs.vyos.io/en/1.6/troubleshooting/connectivity.html)
accepts a packet size and `do-not-fragment`. The
[VyOS tunnel guide](https://docs.vyos.io/en/rolling/configuration/interfaces/tunnel.html)
documents how to set the MTU. The
[freeRtr feature report](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.ftr)
lists path MTU discovery tests. The [freeRtr probe](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/clnt/clntPmtud.java#L125) reports the path size. The [VyOS command](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/op_mode/force_mtu_host.sh#L17-L48) takes a host and optional interface.
Neither probe selects a live IKE association or calculates a tunnel setting from the encapsulation overhead.

### Gaps and unclear items

- Ze support bundle: present ([internal/component/support](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/internal/component/support)). No upload to a remote server and no core-dump collection was found.
- [Ze gNMI STREAM](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/gnmi/subscribe.go#L78-L108) sends configuration changes to subscribers. The service carries no operational metrics and [refuses POLL](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/gnmi/subscribe.go#L142-L149) subscriptions.
- VyOS collects [system diagnostics](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/src/op_mode/tech_support.py#L29). The [IPsec guide](https://docs.vyos.io/en/rolling/configuration/vpn/ipsec/troubleshooting_ipsec.html#viewing-logs-for-debugging) recommends `show log ipsec` when a security association is down. The operator chooses the check.
- VyOS benchmark framework: not found in inspected sources beyond `iperf` operational bandwidth test and VPP/smoketest jobs.
- The [FRR version selected by VyOS](https://github.com/FRRouting/frr/blob/9d7b378b80fed4e5f8cb9107a3c806e367379383/bgpd/bgp_dump.c#L729-L772) can dump the BGP table to an MRT file. We could not verify a VyOS command for this operation or for MRT replay.
- freeRtr provides [platform reports](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/cfg/cfgInit.java#L420). No built-in command collects a support archive with logs and configuration.
- [freeRtr CodeQL](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/.github/workflows/codeql.yml#L4) runs on a schedule and for pull requests. The [standard scenario runner](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/t.sh#L1) tests a single build. Required merge checks remain unconfirmed.
- The [freeRtr HTTP command API](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/serv/servHttpUtil.java#L1287) can run a [named check](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/user/userShow.java#L1403). Inspect the body for mismatches. A successful HTTP response alone does not indicate that the check passed.
- At the reviewed commit, freeRtr has 27 top-level `src/t*.sh` scripts and 4,288 [scenario files](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg) matching `cfg/*.tst`. File counts tell us which scenarios exist. The [results](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.csv) record upstream outcomes.
- VyOS documents [BGP peering with Azure](https://docs.vyos.io/en/rolling/configexamples/azure-vpn-dual-bgp.html). The [migration test](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/smoketest/bin/vyos-configtest#L84-L100) checks [configuration commands](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/smoketest/configs/assert/bgp-azure-ipsec-gateway#L46-L49). In a separate netlab run, [three peers](https://release.netlab.tools/vyos/clab/bgp/04-originate.yml-validate.log) received the expected BGP prefix. The [lab](https://release.netlab.tools/vyos/clab/bgp/04-originate.yml-up.log) used FRR peers and [VyOS uses FRR](https://docs.vyos.io/en/rolling/configuration/system/frr.html) too. VyOS smoke tests check the generated configuration on a single image. We could not verify a [VyOS CI scenario](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/.github/workflows/package-smoketest.yml#L472-L504) that checks route exchange with a different implementation.

</details>
