# No `request interface` mutation commands (`migrate`, `up`, `down`, `mtu`, `mac`)

Thomas Mangin, 2026-12-06.

While reviewing `request interface migrate` (the last remaining action-tree shared-position grammar conflict under `request interface`), Thomas ruled that imperative interface migration must not exist:

> that MUST NOT exists, the way to migrate is to delete the old interface and create/set the new one and then use commit

When asked whether to record the ruling, remove `request interface migrate`, and update `plan/release/fixes/spec-fixit-selector-narrows-through-a-pipe.md`:

> 1. yes record and delete
> 2. yes update

He then extended the ruling to cover the remaining `request interface` operational mutation commands (`up`, `down`, `mtu`, `mac`):

> the other command for interface down/up, mtu and changing the mac MUST also be done editing the configuration and not using request commands

Accordingly:

- All five `request interface` commands are removed outright: `request interface migrate` (and `ze interface migrate`, `rpc interface-migrate`, `iface.MigrateInterface` / `iface.MigrateConfig`), `request interface <name> up`, `request interface <name> down`, `request interface <name> mtu <bytes>`, and `request interface <name> mac <address>` (wire methods `ze-iface:interface-migrate`, `ze-iface:interface-up`, `ze-iface:interface-down`, `ze-iface:interface-mtu`, `ze-iface:interface-mac`).
- Interface admin state (`disable`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`, never imperative `request interface` commands.
- Generic BGP address-listener startup and `(bgp, listener-ready)` events remain intact for declarative config transactions (`bgp/plugin/operation.go`, `bgp/reactor/operation.go`, `config/transaction/gateway.go`).
- With `request interface migrate` deleted, `show bgp peer list` is the sole remaining `ze:inherit "none"` node in the command tree, so `plan/release/fixes/spec-fixit-selector-narrows-through-a-pipe.md` has no action-tree conflict left and retires the last `ze:inherit` user.
