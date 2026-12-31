---
change: ldp-refuses-malformed-labels
topic: LDP
found-by: test-judge
---

## Before

Ze stored a label larger than 20 bits when an LDP neighbor sent one, and could
later lose the label bindings of every neighbor because of it. A Label Mapping
that carried no label was published as Explicit NULL.

An external plugin could mark a command with the YANG extension
`ze:edit-shortcut`. Nothing read it.

## After

A label above 20 bits, or a label field that is too short, ends the session with
the Malformed TLV Value notification RFC 5036 requires. A Label Mapping with no
label or no prefix is ignored and answered with Missing Message Parameters, and
the session stays up. `show errors` lists the first such message of each session
as `doctor-ldp-message-ignored`.

The extension `ze:edit-shortcut` no longer exists. An external plugin whose
schema uses it is refused, and works again once the line is removed.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
