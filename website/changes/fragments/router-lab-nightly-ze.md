---
spec: router-lab-nightly-ze
topic: Under the Hood
---

## Before

No public nightly build of Ze was published to download, and the homepage browser router lab carried Ze inside a 49 MB image committed to the website branch, so the lab stayed on an older Ze between rare manual rebuilds.

## After

Unsigned nightly development builds of `main` are published at `https://nightly.ze-software.net/` for Linux x86-64 (`amd64`) and 64-bit ARM (`arm64`), named `nightly-YY.WW.DR` with the daily build digit shared and monotonically increasing across nightlies and releases and the source commit stamped into the binary (`ze version --extended`). The nightly Ze page wears the website's dark and light themes and always offers both Linux archives with their sizes, SHA-256 checksums, and verify, install, and `scp` commands. The homepage browser router lab now loads its ~10 MB base Linux image and emulator SDK from `nightly.ze-software.net`, downloads a stripped arm64 Ze archive and matching lab configurations inside the guest over a single mapped host route, verifies SHA-256 checksums before unpacking, prints the running Ze version and commit in the startup log, and groups its start-card download breakdown into before-boot (browser) and after-boot (guest) sections with every size rounded up to two decimal places in MB. The old lab image and emulator files have been removed from the website branch.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
