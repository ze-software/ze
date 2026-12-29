# Management and configuration

## Management and configuration

<!-- comparison:management -->

<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollback, cmdRollbackThrough -->
<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- container distance -->

[BIRD 2][bird2] and [BIRD 3][bird3] can check a configuration, undo the last
change or require confirmation before a timer expires. [FRR MGMTd][frr-config]
maintains candidate and running configuration with rollback for managed nodes.
In 10.7.1 it manages zebra, staticd, ripd and ripngd. BGP configuration still goes to bgpd through vtysh.

[FRR modules][frr-modules] load at startup with `-M`. [Ze's plugin SDK][ze-plugins]
lets a process implement policy and add commands. The [ExaBGP process API][exa-cli]
passes events and routing commands between the daemon and a script. The
[ExaBGP manual](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/doc/man/exabgp.conf.5#L706-L712) also describes an embedding program passing decoded routes between peers.
See [Network OS management][nos] for MCP, schema discovery, remote access
and diagnostics.
