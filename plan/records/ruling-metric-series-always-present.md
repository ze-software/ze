# A Metric Is Always Present for an Object That Exists

On 1 January 2027 Thomas settled how every metric of Ze is designed. The wording is the main
session's. It came up over `ze_iface_dhcp_address_held`, which exists for an interface with
DHCP and for no other, and over a proposal of the main session that changed a label with
the state.

## The rule

- An object that exists has all the metrics of its kind, always. An interface in the
  configuration has each interface metric from the moment that it is there, whether or not
  it uses the feature that the metric is about. Only the value changes.
- Each situation has its own value. Monitoring can tell "not configured", "configured and
  there", "configured and missing" and "could not be read" apart, without a guess from a
  metric that is absent.
- A metric goes only when its object leaves the configuration or the system.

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

## It changes

- `ze_iface_dhcp_address_held` (72a11db089), which an interface without DHCP does not have.
- Metrics that other work removes with the state. A review of the code against this rule was
  ordered the same day, and its findings are not in this record.
