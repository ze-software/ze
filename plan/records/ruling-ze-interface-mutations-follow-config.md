# Interface mutation commands: in the shell, not in the CLI

Thomas, 2026-12-08 (voice-transcribed), on whether the 2026-12-06 ruling
(`plan/records/ruling-no-request-interface-mutations.md`) also covers the
shell commands `ze interface up`, `down`, `mtu` and `mac`.

A first message was recorded as removing them. Thomas corrected it:

> It is allowed to have command to change the state of the machine via the
> CLI which will effectively replace Unix command with ze request for the
> interface on the the request for the interface should work but it shouldn't
> be on CLI because it shouldn't be it should be done via the configuration
> CLI. So in that case those commands must exist on this on the the side but
> not the CLI side

Confirmed reading ("Yes, I have forgotten that detail and I gave you the wrong
direction"): the shell commands `ze interface up`, `down`, `mtu` and `mac`
stay. They change the machine's state directly, in place of the Unix commands
(for example `ip link set eth1 mtu 9000`). The CLI has no such command: an
interface change made from the CLI goes through configuration editing and
`commit` (for example `set interface eth1 mtu 9000`, then `commit`), which is
why the `request interface` mutation commands were removed.
