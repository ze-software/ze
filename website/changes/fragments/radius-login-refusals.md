---
journal: guard-enumerates-instead-of-subtracting 2026-12-23
topic: RADIUS
---

## Before

Ze accepted some RADIUS answers it could not honor, and some of its own answers
were wrong:

- A PAP password longer than 128 octets was cut to 128 before Ze sent it, so
  the RADIUS server judged a password the user did not type. This applied to
  L2TP and PPPoE subscribers and to administrators.
- Ze ignored most attributes with a wrong length in the answer to a subscriber or
  an administrator. A malformed Session-Timeout, for example, left the
  subscriber's session with no time limit. An administrator whose Filter-Id was empty got the
  `default-profile` when one was set.
- A subscriber whose profile required PPP encryption
  (MS-MPPE-Encryption-Policy 2) got a session in clear text, because Ze does not
  encrypt PPP.
- When a CoA-Request packed several changes in one Vendor-Specific attribute, Ze
  applied the first, ignored the others and answered CoA-ACK.
- When RADIUS or the local user list refused an MS-CHAPv2 subscriber, the client
  got plain text in place of the fields of RFC 2759, so it could not read the
  error code.

## After

- A PAP login with a password longer than 128 octets is refused and no server is
  asked. The log has an INFO line with the user name and no doctor code. For an
  administrator, TACACS+ and local accounts are not tried.
- An Access-Accept refuses the login when an attribute is empty or has another
  length its RFC does not allow. This applies to every attribute type Ze knows,
  also one Ze does not use, for a subscriber and for an administrator. An
  attribute type Ze does not know refuses nothing, and neither does
  Chargeable-User-Identity, whose length Ze does not check.
- For a subscriber the code is `doctor-radius-attribute-invalid`. For an
  administrator it is `doctor-radius-admin-attribute-invalid`, the challenge of an
  EAP login is judged too, and TACACS+ and local accounts are not tried.
- A profile that requires PPP encryption refuses the subscriber's login. So does
  a policy or a Microsoft attribute that Ze cannot read. The code is
  `doctor-radius-encryption-required`. To serve the subscriber without
  encryption, remove MS-MPPE-Encryption-Policy from the profile or set it to 1.
- A CoA-Request with one change Ze cannot apply is refused whole, also when the
  changes share one Vendor-Specific attribute. Ze answers CoA-NAK, with
  Error-Cause 407 for a value it does not support, and applies none of the
  changes. A 407 has no doctor code. When Ze supports the change and fails to
  apply it, the code is still `doctor-radius-coa-apply`.
- An MS-CHAPv2 refusal carries `E=`, `R=`, `C=`, `V=` and `M=`. When the RADIUS
  server sends its own error, the client gets that code, so it can tell an
  expired password (`E=648`) from a wrong one (`E=691`).

For the three login codes, the log warning and `ze show errors` name the user and
what to change on the RADIUS server. Before you upgrade, look in your RADIUS
profiles for empty attributes, attributes of a wrong length and
MS-MPPE-Encryption-Policy 2: logins that worked with them are now refused.

## Corrects

none

## Exposure

L2TP and PPPoE subscribers whose RADIUS profile sets MS-MPPE-Encryption-Policy 2
had sessions without the encryption the profile required. Profiles without that
attribute, or with the value 1, were not exposed. An administrator with an empty
Filter-Id got the `default-profile` only where that setting is configured.

## Upstream

none

## Asked by

none
