---
spec: lifecycle-invariants
topic: BNG
feature: pppoe-access
found-by: review
---

## Before

A PPPoE subscriber was a second-class session on a Ze BNG. It sent no RADIUS
accounting at all: no Accounting-Start, no Interim-Update, no Stop. Its pool
address was never returned when it hung up, so a busy access interface ran
the pool dry. A RADIUS CoA could be answered CoA-ACK without the new rate
reaching the subscriber, a Disconnect-Request could not end a PPPoE session,
and Session-Timeout and Idle-Timeout were not enforced for PPPoE.

On L2TP and PPPoE alike, a CPE that renegotiated LCP mid-session looked like a
new session: Ze ran authentication again, sent a second Accounting-Start, reset
the session's uptime and restarted its Session-Timeout. The Class attribute of
an Access-Accept was never echoed in accounting. An idle check that could not
read the interface counter treated the session as idle and ended it.

An IPsec rekey reset the tunnel's reported uptime, and a configuration reload
restarted the NetFlow v9 `sysUpTime` and the sFlow uptime from zero.

## After

PPPoE subscribers get the same lifecycle as L2TP ones. Each sends one
Accounting-Start, its Interim-Updates and one Stop with the six octet, packet
and Gigaword counters, its Calling-Station-Id (the subscriber MAC) and a
terminate cause that names how it ended; the Acct-Session-Id, NAS-Port and
NAS-Port-Id match its Access-Request. A CoA or Disconnect-Request naming that
Acct-Session-Id reaches the session, a CoA is ACKed only once its rate or CoS
change is applied, and the pool address is returned at teardown.
Session-Timeout and Idle-Timeout end PPPoE sessions with their own causes.

An LCP renegotiation keeps the session as it was: no second authentication
unless periodic re-authentication is configured, one Accounting-Start, the
same Acct-Session-Id and Session-Timeout deadline, and the kept address. A
re-authentication accepted for a different User-Name ends the session. Every
accounting record repeats the Access-Accept's Class attributes unchanged. A
failed counter read keeps the session and raises a warning in
`ze show warnings`.

`show ipsec` uptime runs on across a rekey, and NetFlow v9 and sFlow uptime
count from the host's boot, across reloads and daemon restarts.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
