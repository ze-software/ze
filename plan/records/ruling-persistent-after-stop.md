# What Stays in the Kernel When Ze Stops

On 1 January 2027 Thomas asked for a way to use Ze once, as a configuration tool, and then
settled how the firewall and each interface say whether they stay when Ze stops. Nothing is
implemented and no spec exists yet.

## His words

- "we should have an option for one time shot configuration vs running as a NOS. On Linux it
  would make sense to use it like a interface and firewall configuration tool like ufw if
  you do not wish to have any daemons"
- "flush-on-shutdown is a bad name"
- "keep-on-stop is better and I believe it should be true by default for both the firewall
  and PER interface, but it may mean the firewall rules have problems if interfaces are
  removed. the idea is that you may want to keep the firewall and one interface (management)
  if you stop Ze but not the rest"
- "we should have an option to decide if the port(s) goes down on removal of IP, an port may
  be used for ISIS which does not need IP"
- "Down without address should be our default. And it may be better called differently."
- "Keep on stop is a bad name." Then, on the proposal `persistent`: "Persistent is good."

## Settled

| Decision | It replaces |
|---|---|
| The setting is named `persistent`. It is a boolean and its default is `true` | `firewall { flush-on-shutdown }`, whose default removes the rules at an orderly stop |
| The firewall has one, and each interface has its own | Interfaces have no such setting today |
| A port with no interface configuration is down by default, and a port goes down when its addresses go. A setting keeps it up | No such rule was found in the code on that day |
| A port with DHCP configured counts as a port with an address, also while DHCP gives none, so it stays up. No address, or an address that is lost, is a fault, and Ze reports it in Prometheus and in each other place where it reports faults | Not checked on that day |
| A port that runs IS-IS counts as used, so it stays up with no address | Not checked on that day |

Why a port with nothing on it is down (Thomas's reasons, in the words of the main session):

- In most cases an interface needs an address to be useful.
- Nobody can plug into an unused port and inject frames without it being noticed.
- Monitoring can raise an alarm on a port that is down, so a port that lost its
  configuration is noticed at once.

## Proposed by the main session, not answered

- The setting that keeps a port up is named `stay-up`.
- PPPoE, a VLAN, a bridge and a bond count as a use of a port too, as IS-IS and DHCP do.
- On a Linux machine that Ze does not own, Ze leaves a port alone that the configuration
  does not name, because a machine reached through such a port would be cut off.
- The routes that use a persistent interface stay with it. Static routes are withdrawn at a
  stop today, so a management interface would otherwise answer its own subnet alone.
- The commit warns when the firewall is not persistent and an interface is, because the
  machine then stays reachable with no filter.
- The commit refuses a persistent interface whose parent is not persistent.
- `flush-on-stop` of `fib kernel` and `fib p4` takes the same name.
- A command, `ze apply <file>`, applies a configuration once and exits. It refuses what
  needs a running process.

## Related rulings

`plan/records/ruling-flowspec-gr-restart-and-deferral.md`, C-1: a planned restart keeps
every firewall table, whatever the setting says.
