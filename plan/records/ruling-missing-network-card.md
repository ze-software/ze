# A Network Card That Is Not There

On 1 January 2027 Thomas settled what Ze does when the configuration names a network card
that the machine does not have. The wording below is the main session's. Nothing is
implemented. This version replaces the one of ec939b45fd, which refused the commit: he
decided again after he saw what Junos and SR OS do.

## The principle

What runs is the configuration, applied to the cards that are present. The result is known
at once: a card is there or it is not. No commit and no start waits for a card.

The MAC address binds the configuration to the hardware. Other hardware needs another
configuration.

## Settled

| Situation | What Ze does |
|---|---|
| A commit while the card is missing | Ze accepts it and warns, naming the card. It sets up nothing for that card |
| A tunnel, a VLAN or a bridge built on that card | The same: it is left out of every step, and the warning names it |
| The card disappears while Ze runs | Ze removes everything that it had set up on the card, and raises an alarm |
| The card is missing at a start | Ze starts without it, and raises the alarm |
| The same card comes back, with the same MAC address | Ze sets it up by itself |
| Another card, with another MAC address | It stays off with an error until the operator changes the configuration |

## What other systems do

Read on 1 January 2027 in the vendors' pages:

- Junos keeps the configuration of an interface that is not present, and activates it when
  the hardware is inserted ("Understanding Transient Interfaces", Junos 13.1, and "Device
  Interfaces").
- SR OS lets a provisioned slot stay empty, raises an alarm when the card is still missing
  15 minutes after a boot, and keeps a card of another type than the configured one
  offline with an error ("Deploying preprovisioned components", 25.7, and "Configuration
  overview", 26.3).

Neither says whether the commit warns.

## It changes

- `plan/release/fixes/spec-iface-apply-on-device-appear.md`. Its goal stands for the same
  card. Its design for a tunnel must leave the tunnel, and what is built on it, out of
  every step of the apply, and not only out of its creation.
- A tunnel whose card is missing fails the commit and the setup of the interfaces today.

## For the design

- An entry that names a card by its device name alone. Asked about it on 1 January 2027,
  Thomas answered (voice-transcribed): "The way we match currently hardware to presence is
  via the MAC address. So we don't have the name of the card, we have it by MAC. We cannot
  have a situation where MAC address and port are moved, for example swap [...] we must be
  deterministic. And the only way to be deterministic is either to have an hardware ID we
  can link to the interface, which we don't have. So I think the Mac is the only thing we
  can link to. do you agree?"
  The main session agrees, and reads it so: a device name never decides which card gets a
  configuration.
  Settled later the same day. He was shown what VyOS did (it binds a name to the slot of
  the card since October 2026, and no longer to its MAC address), and three points: the MAC
  address identifies the card; the position is only an extra, for cards that share a MAC
  address; an entry that gives only a name is refused, with the `mac match` command to
  enter. He was told the cost: each router needs its own MAC addresses in its
  configuration, and a replaced card means a changed line. He answered: "Yeah, I'm fine
  with what you propose. I agree the name is bad, that's why I didn't want it."
- A protocol that names a card which no `interface` entry declares. He was shown the two
  forms: OSPF on `uplink`, declared with its `mac match`, and OSPF on the name that Linux
  gives the card. He was told the cost, one line for each card, also on a server where
  Linux manages the network. He answered on 1 January 2027: "I do not want the second way,
  only the first one should be existing. And yes, please update documentation to not use
  Linux names. Linux names are in one way BSD is different, other are different. I don't
  want to have to rely on an OS nomenclature." It is a spec of its own, because it reaches
  each part of the configuration that names an interface. That it holds beyond the routing
  protocols (a firewall match, a server's `listen-interface`) is the main session's
  reading.
- Cards that share one factory MAC address. The main session had proposed to tell them apart
  by device name, then, when Thomas asked who sets that name on the appliance, by PCI
  position. He answered on 1 January 2027 (voice-transcribed): "We need something which is
  going to be deterministic like the PCI bus number or something like that to make sure that
  whatever order the card are initialized and is there the resting condition? We don't have
  them any different number."
  "Resting condition" and the last sentence look garbled by the transcription. The main
  session reads it so: a hardware position that is the same after a restart, whatever the
  order in which the cards are found, tells such cards apart, and a device name never does.
  That the MAC address still has to match first comes from his earlier answer above.
- A cable that is unplugged is not a missing card. The proposal is that its configuration
  stays.
