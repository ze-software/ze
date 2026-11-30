# LCP renegotiation of a session under periodic re-authentication

The same lab as `l2tp-renegotiation-xl2tpd`, with `authentication
reauth-interval 86400` on CHAP-MD5. The interval keeps the periodic ticker's
own rounds out of the run, so any extra Access-Request is the renegotiation's.

Ze's renegotiated LCP Configure-Request keeps CHAP with MD5, so the renegotiated
link runs one periodic round. pppd 2.5.5 answers it: `chap_lowerdown` cleared
its CHAP client when LCP left Opened, `chap_lowerup` and `chap_auth_with_peer`
arm it again from `link_established`, and `chap_respond` answers the fresh
Challenge.

The checker requires, after the injection, Ze's CHAP Challenge with an
Identifier and Value other than the session's first Challenge, pppd's Response
and Ze's Success in that order, and no IPCP packet from Ze before that
Success. IPCP then reopens on the same address and traffic flows. After the
operator's clear, the RADIUS peer must have seen exactly two Access-Requests,
both for the session's User-Name, one Accounting-Start and one
Accounting-Stop carrying the Start's `Acct-Session-Id`.

Run with `ZE_L2TP_INTEROP_SCENARIO=l2tp-renegotiation-reauth-xl2tpd ./le --name session test deployment docker-l2tp-ppp`.
This directory supplies inputs and carries no script.
