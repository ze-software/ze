---
spec: fixit-ca-root-location
topic: Security
feature: pki-certificate-store
---

## Before

Ze issued its plugin and managed listener certificates from a CA held in its
own store. Operators with an existing CA could not select it for this use.
When only half of the stored pair remained, doctor described replacement at
startup while startup required the complete pair.

## After

Use `pki local-ca` to select a private directory or an inline PEM pair. Ze
keeps the selected CA for the life of the daemon. External plugins and
managed listeners that use a locally issued certificate share that issuer.
Use `show pki local-ca pem` to export its public certificate.

Automatic downgrade recovery accepts a historical configuration only if the
daemon can keep its trust anchor. When a CA pair is incomplete, doctor names
the missing half so the operator can restore its match.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
