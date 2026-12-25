# BGP peer failures and retry after a commit

Thomas Mangin, 2026-12-01.

The BGP doctor coverage spec asked whether an incomplete neighbour, an undecodable family or a dynamic group that cannot build its peers should also keep Ze out of service. Thomas chose:

> Report the peer problem

The observed recovery case used an external plugin that could encode a private family. BGP could not decode it and held peers at startup. The operator replaced that family with IPv4 unicast and committed over SSH. The correction was accepted, but the neighbour stayed stopped and doctor still recommended deleting the family. Asked whether the commit should start the held peers, Thomas answered:

> Yes it should

He specified which neighbours a commit should retry:

> The change should lead to a retry for all BPG neighbour IF their definition have changed (capability and definition change) which change HOW the messages are encoded or if the IP connection settings are differnt. Anything which could lead to a need to re-establish

## A watchdog route Ze cannot track, 2026-12-25

A session reported that a duplicate watchdog route, or one of an unknown address family, in the stored configuration stopped the whole start. It recommended option A: only the affected peer stays down and is reported, and Ze runs the others. Thomas answered:

> follow your recommandations
