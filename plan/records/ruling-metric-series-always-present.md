# A Metric Is Always Present for an Object That Exists

On 1 January 2027 Thomas settled how every metric of Ze is designed. The wording is the main
session's. It came up over `ze_iface_dhcp_address_held`, which exists for an interface with
DHCP and for no other, and over a proposal of the main session that changed a label with
the state.

## The rule

- An object that exists has all its metrics, always. Only the value changes.
- For a feature that it does not use, it has the state, and the state says "not configured".
  The numbers of that feature, such as its packets and its errors, appear at 0 when the
  configuration turns the feature on for that object, and go when it turns it off. Nothing
  else makes them appear or go: not a failure, not a missing card, not the first event.
  Thomas agreed to this later the same day. The rule first gave an interface each number of
  each feature, which is about 20,000 values for 100 interfaces that use neither OSPF nor
  IS-IS.
- Each situation has its own value. Monitoring can tell "not configured", "configured and
  there", "configured and missing" and "could not be read" apart, without a guess from a
  metric that is absent.
- A metric goes only when its object leaves the configuration or the system.
- Then it does go. A metric that a fresh start of Ze would not have is not kept: at any time
  Ze shows the metrics that it would show after a reboot. An interface in the configuration
  keeps its metrics while its card is missing, because a reboot would show them too. A peer
  that was removed, or a client that left, takes its metrics with it.

## Why

- Somebody who watches a metric has to see it change. One that appears or disappears with
  the state is not a change that an alert or a graph can follow.
- Decisions rest on this data. When two situations look the same, monitoring reports
  wrongly.

## What follows from it

- A label never holds something that changes while the object exists, such as a state or the
  source of an address. Another label value is another series: the old one stops and a new
  one starts. A state is one series for each state that is possible, all of them present,
  with 1 for the one that holds and 0 for the others.
- "Could not be read" is a state of its own, never 0 and never an absent metric.

## The form of a metric

Settled the same day, after the main session showed three ways to represent a state (one
series for each state, a number code, several yes and no values) with what speaks for and
against each. Thomas chose to have the data inside the brackets, asked for the pattern in
general terms, and approved it:

`ze_<target>_<type>{<target>="<which one>", about="<subject>", <detail>="<option>"}  <value>`

The rules of the form are in `docs/plugin-development/metrics.md`, "Naming Policy". Number
codes for a state, such as `ze_peer_state`, go.

## Three more answers

The main session presented its plan for the metrics that exist, and Thomas agreed to these
recommendations with it:

- The name from the configuration says which BGP peer a metric is about, beside its network
  instance. The address can change while the peer exists, and a label never holds such a thing.
- The sub-code of a BGP notification is not a label. The peer sends it, so the list has no end
  that Ze controls, and it would add about 105,000 values for 500 peers. The code stays. What is
  lost is, for example, "maximum number of prefixes reached" as a reason in this counter.
- Ze publishes no value "per second" beside a total. Prometheus works it out from the total.

## Netdata

The Netdata-compatible metrics stay exactly as they are, names and labels. They were written
so that products which read Netdata's data go on working, and many use them. The rule and the
form are for the data of Ze's own.

## It is read before any work on a metric

Thomas asked that nobody designs a metric without this rule. The design page, the patterns for
a plugin and for a registration, the decision on the metrics model, the package of the metrics
registry, its README, the index and the operator's monitoring guide all lead to it.

## It changes

- `ze_iface_dhcp_address_held` (72a11db089), which an interface without DHCP does not have.
- Metrics that other work removes with the state. A review of the code against this rule was
  ordered the same day, and its findings are not in this record.
