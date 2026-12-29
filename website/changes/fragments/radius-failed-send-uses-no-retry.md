---
spec: radius-failed-send-uses-no-retry
topic: RADIUS
feature: radius-admin-aaa
pages: docs/guide/radius.md
checked: docs/guide/configuration.md, website/compare/nos/security.md
compare: none: The NOS comparison covers RADIUS login and subscriber settings. It makes no claim about local send failures.
found-by: review
---

## Before

If the router briefly lost its route to a RADIUS server, Ze gave up on that
server after the first failed send. A login could fail or a subscriber
accounting record could be lost even when the route returned in time for a retry.

## After

Ze uses the remaining tries on that server when a temporary send failure
leaves the socket ready and no bytes were sent. With the default settings,
Ze tries again after 3 seconds, then after another 6 seconds. Local send
failures alone leave the server's status unchanged.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
