---
journal: first-notification-drops-current-state 2026-12-23
topic: NTP
found-by: review
---

## Before

The NTP client asked every server about once a second until the first answer, and
then once per `interval`, whatever the servers replied. A server that asked for
fewer queries was asked at the same rate. When a server stopped answering, Ze
could apply its last measured offset again in each round and move a correct clock.
A gradual correction could be accepted by the Linux kernel and never applied,
while `show system ntp` said the clock was synchronized.

A configuration reload forgot the servers that DHCP had named, until the next
renewal, and set the clock to the saved time again. The setting
`environment ntp persist-path` looked like a file name and chose nothing.

NTP missed a DHCP lease obtained before it started, so a router that takes its
NTP servers only from DHCP could have none until the renewal. A server given by
name was looked up through `/etc/resolv.conf`, so it did not resolve on a router
that has no such file.

The DHCPv4 client never asked for NTP servers (option 42). A DHCP server that
sends only the options a client asks for, such as dnsmasq, never named them.

`doctor-clock-skew` believed any packet that came back, including one from a
server with no time of its own.

When somebody changed the system clock while Ze waited for a reply, Ze moved the
clock to a time that was wrong by half of that change.

## After

When no server replies, Ze sends eight queries 2 seconds apart, then one every 16
seconds, and then waits twice as long each time, up to `interval`. A server that
sends the kiss code RATE is asked less and less often, and that lasts through a
reload and through the removal and return of the `ntp` block.

Ze uses only the servers that answered in the round. It reads a gradual correction
back from the kernel, and steps the clock when the kernel does not apply it. It
drops a reply during which the system clock was changed, and asks again.

NTP asks the DHCP clients at its start for the leases they hold. It looks a server
name up through the DNS servers Ze uses, and never through `/etc/resolv.conf`.

The DHCPv4 client asks for NTP servers in every message of a lease.

The servers DHCP named are kept across a reload. The saved time only moves the
clock forward, and only at the first start of NTP. `persist-path` is removed: Ze always saves
the time in its own store, and a configuration that still sets it is refused.
Remove the line.

`doctor-clock-skew` refuses the replies that the NTP client refuses.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
