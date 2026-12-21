# Ruling: shipped optional features are default-on and compile-out-able

- **Date:** 2026-12-21
- **Owner:** Thomas Mangin
- **Context:** The SSH-forwarded AI assistant (`ze_ai`) was originally implemented outside `feature-gates.txt` as an opt-in build tag (`//go:build ze_ssh && ze_ai`). While reviewing the user guide's `Building with ze_ai` section, Thomas said `"ze_ai should be the default !"` and `"it should always have the feature"`. The session then asked whether he wanted to keep `ze_ai` compile-out-able in `feature-gates.txt` (Option A) or delete the `ze_ai` build tag completely (Option B). That question should not have been asked because compile-out-ability is Ze's standing ethos for optional features.

## Decision

Thomas chose Option A and ruled (typed): `"The fact you had to ask mean we have not correctly documented our ethos/rules for options, you should not even considered B"`.

## What this requires

1. Every shipped optional feature is default-on and compile-out-able: it lives in `feature-gates.txt` under its own `ze_<feature>` build tag so every standard `ze` build (distro, appliance, Docker image, `go install`, and `./ze`) includes it automatically, while stripped custom builds can still omit the tag to drop its code, dependencies, and attack surface.
2. Making a feature default or always present in `ze` means listing it in `feature-gates.txt` and presenting it as built in for operators — never removing its compile-out gate or proposing to link it unconditionally.
3. Keeping a feature opt-in (outside `feature-gates.txt`) is an explicit owner exception only (such as `ze_fleet_ui`, which belongs to `zem`).
4. Operator-facing guides and diagrams present default-on features as built in without `-tags` rebuild instructions; the compile-out mechanism belongs in architecture and build reference documentation.
