# Appliance: a second update is refused until the reboot

Thomas Mangin, 2026-12-31.

## Question put to Thomas

"Should an appliance that has accepted an update refuse another one until it
reboots?"

## Decision

Thomas answered (voice-transcribed): "First question to refuse an update? Yes."

## What the answer settles

After an accepted update, the boot configuration selects the root slot that a
further update writes. `handleRoot` writes a payload before it can check its
digest, so a second update could leave unverified bytes in the slot the device
boots next. The device refuses that second update instead, from the accepted
one until the reboot.

## What an agent chose, and Thomas did not rule on

- The refusal starts when the switch or testboot starts, so one that failed
  counts too: it can have changed the boot command line before its error.
- The state is held in memory. A reboot is what ends it, and a reboot is what
  clears it.
