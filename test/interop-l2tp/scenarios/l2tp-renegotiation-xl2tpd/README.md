# LCP renegotiation of an established session against pppd

Ze terminates L2TP with CHAP-MD5 over the lab's RADIUS peer and
`reauth-interval` at its default 0. The real xl2tpd/pppd 2.5.5 peer dials
through the transparent relay, authenticates, completes IPCP and carries a
ping. The typed checker then arms the relay, which injects one empty LCP
Configure-Request on that live session and forwards every frame of both peers.

Ze, in Opened, renegotiates LCP, and its Configure-Request makes pppd
renegotiate too: pppd 2.5.5 `fsm_rconfreq` (case OPENED) signals its upper
layers down, which closes IPCP and CHAP (`upper_layers_down`), and sends a fresh
Configure-Request. Once LCP reopens, pppd authenticates only when Ze's request
named an Authentication-Protocol (`link_established`), and otherwise enters the
network phase at once (`network_phase`).

The checker requires, from the relay's capture: the one injection, Ze's answer
to it and its own Configure-Request, an LCP Configure-Ack from each side, an
IPCP Configure-Ack from each side, no Authentication-Protocol option in Ze's
renegotiated Configure-Request and no PAP or CHAP packet after the injection.
Ze must then hold the address pair it held before on the same PPP interface,
and the ping must cross the session again. Last it clears the session over
REST and waits for the Admin Reset Accounting-Stop: by then the RADIUS peer
must have seen exactly one Access-Request, one Accounting-Start and one
Accounting-Stop, and the Stop must carry the Start's `Acct-Session-Id`.

`l2tp-renegotiation-reauth-xl2tpd` runs the same checker with
`reauth-interval` set. Assertions live in
`internal/le/interoplab/l2tp/lcp_renegotiation.go` and the relay policy in
`internal/le/interoplab/l2tp/avprelay/pppinject.go` (`injectRenegotiate`).

Run with `ZE_L2TP_INTEROP_SCENARIO=l2tp-renegotiation-xl2tpd ./le --name session test deployment docker-l2tp-ppp`.
A Ze that ends the network lifetime on renegotiation (a second
Accounting-Start, or a Stop before the clear), re-runs authentication, or
names an Authentication-Protocol in its renegotiated request fails it. This
directory supplies inputs and carries no script.
