# Service source access lists

Use the [LAN DNS resolver](dns-resolver.md) to answer queries from a network
except for one host. Put the network in a group if you want to change it
without editing the resolver.

```
policy {
    address-group lan {
        cidr [ 192.0.2.0/24 2001:db8:1::/64 ]
    }
}
service {
    dns-resolver {
        enabled true
        listener lan { ip 192.0.2.1 }
        allow-from [ @lan ]
        deny-from [ 192.0.2.9 ]
        forward { server 198.51.100.53 }
    }
}
```

A query from 192.0.2.8 can use the resolver. A query from 192.0.2.9 gets
REFUSED, even if the answer is in the cache. The resolver also refuses
198.51.100.9 because it matches no allowed network.

## How the resolver decides

Ze checks both lists for each query. The longest prefix that matches the
source wins. A single host matches more closely than a network. For example,
an allowed host inside a denied network can query the resolver. If the same
prefix appears in both lists, the resolver denies it. List order has no effect.
<!-- source: internal/core/sourceaccess/policy.go -- Build, checkLists.lookup -->
<!-- test: internal/core/sourceaccess/policy_test.go TestPolicyLongestMatchAndDenyTies -->

Write a host as an address or a full-length prefix. Write a network with
its network address, such as `192.0.2.0/24`. Ze refuses `192.0.2.9/24`.
A source address identifies where a query came from. It does not authenticate
the client.

## Change a list

A group name starts with `@` in a list. The group must exist. Remove the
reference before you delete the group. A group with no members contributes
nothing and can sit beside a host or network. Ze refuses a list that contains
only empty groups.

Write `none` alone to match nobody. For example, `deny-from [ none ]`
denies no client. An enabled resolver needs at least one address in
`allow-from` before Ze applies `deny-from`. You can deny that address
explicitly, even when this prevents every client from using the resolver.
Ze refuses a missing allow list, `allow-from [ none ]`, or an allow list
whose only group has `cidr [ none ]`.
<!-- source: internal/plugins/dnsresolver/source_access.go -- requireAddress -->

When you commit a change to the group, the resolver checks the next query
against the new addresses. You do not need to restart the resolver.

If a file names an unknown group at startup, Ze leaves the resolver down.
Run `ze doctor` to see the cause. Correct the file, check it with
`ze config validate <file>`, then restart Ze.

<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- address-member, source-access -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->
<!-- source: internal/plugins/dnsresolver/server.go -- resolver.admit -->
