---
journal: zero-value-as-valid-answer 2026-12-23
topic: Web UI
feature: web-interface
---

## Before

Saving a settings page of the web interface also saved settings the operator had not touched. An unset drop-down was saved as its first choice, or as the default on the SSH page. An unset on/off setting was saved as `false`, which turned off L2TP and the Netdata metrics, both on by default. The DNS page saved a cache size of 10000.

## After

A settings page saves only what the operator changed. A drop-down or an on/off setting that is not configured shows `not set`, with the default Ze uses when there is one. Choosing `not set`, or emptying a text field, removes a configured value. An unset DNS cache size shows an empty field.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
