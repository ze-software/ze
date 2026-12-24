# FlowSpec Injection

Use Ze to inject or relay BGP FlowSpec rules when an automation system must distribute traffic filters to routers. Keep the route source, policy, and withdrawal path explicit because a stale FlowSpec rule can affect live traffic.

**RFC completion:** the [DDoS detection and mitigation by sending FlowSpec upstream coverage page](../../quality/rfc-compliance/profiles/ddos-flowspec/) shows which requirements have passed the recorded test checks for this use case.

## Choose the router's role

The router can take either of these roles:

1. A FlowSpec route reflector receives rules from an authorized controller and reflects them to clients.
2. A protected router receives FlowSpec and translates accepted rules into local firewall actions.
<!-- source: internal/plugins/flowspec-firewall/translate.go -- translateFlowSpec -->

The existing [FlowSpec route-reflector](../../guides/flowspec-route-reflector/) and [protected-router](../../guides/flowspec-protected-router/) guides cover those complete roles. This page explains how an automation system sends and withdraws rules.

## Complete injection lab

The destination peer must negotiate the FlowSpec family. Save this minimal
sender configuration as `flowspec-sender.conf`; configure the remote router as
AS 64501 at `192.0.2.20`.

```ze
bgp {
    router-id 192.0.2.10;
    session { asn { local 64500; } }
    filter {
        import { final deny; }
        export { final accept; }
    }

    peer flowspec-client {
        connection {
            local { ip 192.0.2.10; }
            remote { ip 192.0.2.20; }
        }
        session {
            asn { remote 64501; }
            family {
                ipv4/flow { prefix { maximum 1000; } }
            }
        }
    }
}
```

Validate and start the sender, then confirm family negotiation:

```console
ze config validate flowspec-sender.conf
ze start flowspec-sender.conf
ze cli -c "show bgp peer | limit name flowspec-client | capabilities"
```

In a lab, inject a discard rule for TCP destination port 443:

```console
ze cli -c "send bgp flowspec-client update text extended-community [rate-limit:0] nhop self mp ipv4/flow add destination-ipv4 203.0.113.0/24 protocol tcp destination-port =443"
```

The command uses the same registered dispatcher through CLI, REST, gRPC, and
MCP. Confirm the remote router installed the rule, then withdraw the exact NLRI:
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- handleUpdate, ParseUpdateText -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text_flowspec.go -- parseFlowSpecSection -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/plugin_encode_text.go -- EncodeFlowSpecComponents -->

```console
ze cli -c "send bgp flowspec-client update text mp ipv4/flow del destination-ipv4 203.0.113.0/24 protocol tcp destination-port =443"
```

## Send related rules together

When several rules form one mitigation, stage and inspect them before release:

```console
ze cli -c "request commit start mitigation-42"
ze cli -c "request commit announce mitigation-42 peer flowspec-client text extended-community [rate-limit:0] nhop self mp ipv4/flow add destination-ipv4 203.0.113.0/24 protocol tcp destination-port =443"
ze cli -c "request commit announce mitigation-42 peer flowspec-client text extended-community [rate-limit:9600] nhop self mp ipv4/flow add destination-ipv4 203.0.113.0/24 protocol udp destination-port =53"
ze cli -c "request commit show mitigation-42"
ze cli -c "request commit end mitigation-42"
```

Ze checks each rule when you stage it and sends nothing until `end`. If the
review fails, use `request commit rollback mitigation-42` in place of `end`. No
rule is sent.
<!-- source: internal/component/bgp/plugins/cmd/commit/announce.go -- handleNamedCommitAnnounce -->
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- handleNamedCommitShow, handleNamedCommitRollback -->

`end` sends the rules one after another, so a client can hold the first for a
moment before the second arrives. `send bgp` always sends at once, even while a
commit is open.
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- handleNamedCommitEnd -->

## Authorization and policy

Treat route injection as a privileged operation:

- restrict it with Ze authorization profiles;
- bind the controller to only the intended peers and families;
- validate component ranges, actions, and traffic rates;
- reject rules outside the protected address space;
- record the actor and request in the audit trail;
- arrange for another service or an operator to withdraw temporary rules when they expire.
<!-- source: internal/component/authz/register.go -- StoreAuthorizer.AuthorizeCommandArgs -->

A controller must be able to withdraw every rule it installs. Do not rely on process exit as cleanup.

## Verification

After injection:

```console
ze cli -c "show bgp peer | limit name flowspec-client | capabilities"
ze cli -c "show rib bgp | status"
ze cli -c "show warnings"
ze cli -c "show errors"
```

Then verify the destination appropriate to the deployment:

- On a reflector, confirm the rule is present in the client's received FlowSpec RIB.
- On a protected router, confirm the translated firewall rule and counters.
- In both cases, withdraw the rule and confirm the destination state disappears.
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- flowSpecAuthorized -->
<!-- source: internal/plugins/flowspec-firewall/selected.go -- bridge.handleSelected -->

Test rule replacement as well as add and withdraw. A mitigation controller often changes rate or match criteria while an incident is active.

## Failure cases

- The peer did not negotiate the FlowSpec family.
- Import policy rejected the rule.
- The controller targeted the wrong peer selector.
- The commit was ended before all its rules were staged.
- The protected router cannot translate one component or action.
- The controller restarted without recovering its installed-rule inventory.
- The BGP withdrawal succeeded but local firewall cleanup failed.
<!-- source: internal/plugins/flowspec-firewall/translate.go -- componentToMatch, unperformableAction -->

Monitor both BGP state and the enforcement backend. One without the other is incomplete evidence.
