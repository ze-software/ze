---
spec: tacacs-refusal-survives-invalid-text
topic: TACACS+
feature: tacacs-aaa
pages: docs/guide/tacacs.md
compare: none: no comparison table covers TACACS+ reply text handling
checked: website/compare/nos/security.md
found-by: rfc-check
---

## Before

When a TACACS+ server refused a login or command and its reply message, data, or
arguments contained any byte outside printable US-ASCII (such as a newline or an
accented message like "Accès refusé"), Ze discarded the entire reply and treated
the server as unreachable. Ze then tried the next TACACS+ server and fell back
to local accounts or local RBAC profiles, so a centrally refused login could
succeed with a local password and a centrally denied command could run under a
local profile. An authorization grant carrying an unsupported mandatory argument
alongside invalid text fell through to local profiles in the same way, and a
down server answering the background check with a localized refusal stayed
marked down.

## After

When a TACACS+ reply's component lengths match the decrypted body, Ze now judges
the reply status before discarding invalid display text. Explicit refusals
(authentication FAIL, RESTART, FOLLOW; authorization FAIL, FOLLOW) stay terminal
refusals with the invalid text dropped, leave the server up (and return a down
server to use on background checks), close and evict any pooled single-connect
connection, and log a warning (`doctor-tacacs-reply-invalid-text`) naming the
server, byte position, and fix without writing any invalid bytes. Authorization
grants with invalid text are evaluated against Ze's argument and privilege-level
policy first: grants Ze cannot apply are refused with a distinct warning stating
the server permitted the request with unapplicable arguments, while applicable
grants and authentication PASS or accounting SUCCESS replies with invalid text
remain unused. ERROR replies with invalid text continue to fail over to the next
server and count the server as responsive.

## Corrects

none

## Exposure

Routers configured with `system authentication tacacs` alongside local
`system authentication user` accounts, or with `tacacs authorization true` and
default `strict-fallback false`, were exposed whenever a TACACS+ server returned
a refusal or unapplicable authorization grant containing non-ASCII or control
characters (for example localized refusal messages). Deployments with no local
users and `strict-fallback true`, or with TACACS+ servers sending strictly
printable US-ASCII replies, were not exposed.

## Upstream

none

## Asked by

none
