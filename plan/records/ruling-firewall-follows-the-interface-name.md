# A Firewall Rule Follows the Name of the Interface

On 1 January 2027 Thomas approved how a firewall rule finds the card of an interface that
the configuration declares. The wording below is the main session's. Nothing is
implemented.

## What he was shown

By reading the code: a rule on `input-interface uplink` matches no packet when
`ethernet uplink` finds its card by `mac match` and Linux calls that card something else.
The rule names `uplink`, and no card has that name.

The proposal, with an example for each row:

| Situation | What Ze does |
|---|---|
| A rule names a declared interface | It points at a list of that interface, which holds what Linux calls its card now. The rule does not change when the card does |
| The card gets another Linux name | Ze changes the list |
| The card is missing | The list is empty, and fills when the card comes back |
| A card arrives | The list is filled before the card is switched on |
| Ze cannot change the list | The card stays off, with an alarm, and the other cards work |

On VPP, Ze binds the rules to the port, in the same order.

He was told the price of the last row: when it is the card through which the router is
managed, the operator needs the console or another card. The alternative that he was given
is to switch the card on without its rules, with an alarm.

## His words

"Okay, investigate and propose me. The solution you believe we should do to make sure
things are right." Then, on the proposal: "It looks right, but show me examples, please."
Then, on the examples and the question whether he approves the plan, with an unprotected
card staying off: "Okay, you can do it."

## The order of the work, approved with it

1. Firewall rules follow the name of the interface.
2. Parts of Ze that depend on each other are updated in that order, and undone in reverse
   (`plan/records/ruling-refused-commit-changes-nothing.md`).
3. A part that a commit starts begins with the running configuration, and gets the new one
   after the checks (the same ruling).
4. A network card is its MAC address (`plan/records/ruling-missing-network-card.md`).
5. The other features that ignore the name of an interface, and then the refusal of a name
   of the operating system.

## Asked after the approval

Thomas: "How do you expect the card to change on the running machine either?" It almost
never does. The name that Linux gives a card changes at a restart. On a running machine, a
card can only go and come back (USB, a card added to a virtual machine, a driver that is
loaded again).

So the list for each interface is more than the problem needs, and it is dropped: Ze finds
the card when it loads the rules, and loads them again when a card arrives, before it
switches the card on. What an operator sees stays as in the table.

The question also shows a gap in what he was told. The example said that a rule holds from
the first packet after a restart. By reading `partitionBootStages`, the interfaces are set
up in the first stage of a start and the firewall in a later one, so after a reboot the
cards can be on before any rule is loaded.

The main session proposed to do on Linux what Ze does on VPP, where each card stays off
until its rules are in (`docs/architecture/firewall/fw-6-firewall-vpp.md`, "Links wait for
their ACLs"). The cards are set up, but off, then the rules go in, then the cards go on.
The order of 2026-12-13 stays: interfaces, SSH, routing
(`plan/records/ruling-essential-services-hold-boot.md`). With no firewall configured, a card
goes on at once. When Linux switches the cards on before Ze runs, Ze cannot close the gap.

Thomas, voice-transcribed: "Okay, it's actually better." This replaces the list.

## Set aside

Renaming the card in Linux to the name of the interface. It would reach most features at
once. On a server where Linux manages the network it can break other software, and
`docs/architecture/iface/logical-name-resolution.md` says that Ze never renames the device.
