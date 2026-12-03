# Schema omits a leaf the backend supports

The backend can set the value, the kernel has a field for it, and the YANG
declares no leaf. So the operator cannot choose it and cannot read which value
applies: the kernel's own default decides, silently and invisibly, and no
`show`, no diff and no completion row names it.

This is not an unwired feature. An unwired feature is reachable in the config
and reaches nothing. Here nothing is reachable at all, so there is no wrong
value to find and no error to read. It surfaces only when somebody compares the
schema against a reference implementation, or against the kernel's own
parameter list.

The tell is a config container that declares fewer leaves than its sibling
containers, for a kind whose backend code path is otherwise identical.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-09-14 | the-fix-pass-for-restated-registries | `environment/log/backend` (`ze-hub-conf.yang`) vs `slogutil` `validBackends` | `ze.log.backend=kmsg` worked by env var, but YANG omitted `kmsg` so config files rejected it | fixed: added `enum kmsg` to `ze-hub-conf.yang`, mapped `slogutil` backend constants and `validBackends` with `// enumeration: yang`, dropped the `kmsg` exclusion in `log_backend_yang_test.go`, and added `test/parse/log-backend-kmsg.ci` |
| 2026-09-11 | - | ADD-PATH `direction` (`ze-bgp-conf.yang`) vs `parseAddPathDirection` (`config_capabilities.go`) | parser accepted `receive/send` while YANG declared only `send`, `receive`, `send/receive`, leaving a dead arm | fixed: removed the dead `receive/send` arm in `parseAddPathDirection`, extracted shared `typedef add-path-direction` in `ze-bgp-conf.yang`, and bound the switch with `// enumeration: yang` |
| 2026-09-05 | tunnel-ttl-default | the `vxlan` encapsulation case (`internal/component/iface/yang/ze-iface-conf.yang`) | The vxlan case declares `vni` and `port` and nothing else, so a vxlan tunnel has no `ttl` leaf and its outer TTL is whatever the kernel picks. Every sibling IPv4-underlay kind (gre, gretap, ipip, sit) declares one and now defaults it to 64. VyOS, the closest reference CLI, declares the leaf for vxlan too and defaults it to 64: `interfaces_vxlan.xml.in` includes `parameters-ttl.xml.i` (whose own default is 0, "Inherit") and then overrides it with `defaultValue` 64, exactly as `interfaces_tunnel.xml.in` does for the gre and ipip family. Found by reading that file while settling R-3 of this spec | open: not fixed, and deliberately not: it is a missing leaf rather than a defect in the leaf this spec changed, so folding it into the same commit would cost that commit its single focus. It is small work with a decision inside it, because adding the leaf means choosing the default, and 64 is only obviously right if Ze follows VyOS here as it did for the other four kinds |
| 2026-11-20 | ppp-ncp-independent-lifetime | PPPoE NCP timeout (`ze-pppoe-conf.yang`) vs `ppp.StartSession.IPTimeout` | L2TP sets `IPTimeout` from its `ncp timeout` leaf; PPPoE has no leaf and never sets it, so it waits a fixed 30 s, against RFC 1661 Section 3.6's SHOULD on fixed NCP timeouts (RFC1661-3.6-4) | open: owned by spec-pppoe-ncp-timeout-leaf |
| 2026-09-14 | the-fix-pass-for-restated-registries | `show/capture/raw/protocol` (`ze-diag-cmd.yang`) vs `internal/plugins/diag/cmd/` | leaf offered `l2tp` and `bgp` while Go also handled `bfd`, below the gate's floor of 3 | fixed: added `enum bfd` to `ze-diag-cmd.yang`, bound `captureRawProtocols` and `captureProtocols` in `capture_common.go` with `// enumeration: yang`, and added `TestDiagCaptureRawProtocolAcceptsBFD` |
| 2026-11-29 | spec-yang-enum-vocabulary-agreement-gate | redistribution admission: `family` of `origin-admission-identity` (`ze-plugin-callback.yang`), its Go validator, the reactor prefix decoder | In `forward-mpreach-nexthop-self-two-peer` the L2TP source offers `224.1.1.0/24` and neither BGP peer receives it. The leaf allows only `ipv[46]/unicast` and the validator and decoder admit unicast only, though IPv4 multicast (SAFI 2) is registered and the record key carries the family | open: admit the registered multicast family; prove unicast and multicast records of one prefix stay distinct |
