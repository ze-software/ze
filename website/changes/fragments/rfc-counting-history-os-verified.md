---
journal: rfc-counting-history 2026-12-21
topic: RFC Compliance
---

## Before

The RFC report counted a requirement met by the Linux kernel or a library as
OS verified only when its test had also been shown to detect a deliberate
fault. Most of these behaviors are not decided by Ze's own code, so no fault
in Ze could make the test fail. The report showed 3 such mandatory
requirements as OS verified and 234 as an OS testing gap.

## After

A test that sees the required behavior happen with the settings Ze installs is
enough. The rule alone, with the same tests, moved 12 requirements, to 15 OS
verified and an OS testing gap of 222. With the tests written the same day, and
some requirements moved to the category they belong in, OS verified reached 226
and the OS testing gap closed. Requirements met by Ze's own code still need a test that has been shown to detect a
deliberate fault.

These figures cover the 5,185 mandatory requirements of every reviewed
requirement list, Internet-Drafts and specifications from other publishers
included. The website's totals leave those two groups out, so they can differ.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
