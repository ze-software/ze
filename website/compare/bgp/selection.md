# Best-path selection

## Best-Path Selection

[Ze's selection sequence][ze-rib] and [FRR's decision process][frr] describe
ordering and exceptions. A Yes means the criterion can participate. The
order below is not a universal default. MED comparison can depend on the
neighboring AS. RPKI policy may exclude a path before selection. ExaBGP's
[Adj-RIB commands][exa-cli] expose routes exchanged with peers. Best-path
selection for forwarding is outside its role.

<!-- comparison:selection -->

<!-- source: internal/component/bgp/plugins/rib/bestpath.go -- compareBeforeMED, compareAfterMED, compareAIGP, SelectMultipath -->
<!-- source: internal/component/sysrib/nhresolver.go -- nhResolver.Resolve, nhResolver.IGPMetric -->

[BIRD 2][bird2] and [BIRD 3][bird3] compare the total AIGP metric after local
preference and before AS path length when AIGP is active. FRR offers
`bgp bestpath aigp`. [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabRouteAttr.java#L1431-L1436) compares the accumulated
metric after local preference and before AS path length. The cost of reaching
the next hop is a separate criterion. [GoBGP][go-cli-command-syntax] documents
AIGP injection. [RustyBGP][rusty] documents Linux multipath installation.
Selecting paths, advertising several with ADD-PATH and installing several
next hops in the kernel are separate operations.
