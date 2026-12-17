# Ruling: R is the build's number within its day, shared by nightlies and releases

- **Date:** 2026-12-17
- **Owner:** Thomas Mangin
- **Context:** The ruling of 2026-12-09 (`plan/records/ruling-release-name-iso-week.md`)
  names a release `YY.WW.DR` and read his words "so the nightly autoamted
  release can always be 0" as: `R` `0` is the day's automated nightly, and
  `1` to `9` are the releases a maintainer tags. A second nightly of one day
  then had no digit of its own, and a release made before the day's nightly
  sorted above it while it was older.

## Decision

Thomas's words, as voice-transcribed:

> "start at 0 for nightly so our release will often be 1"

> "the number increment if we build more than one image a day"

## The agent's reading

What follows is the reading the main session took of those words, not words
of his.

`R` in `YY.WW.DR` is the build's number within its UTC day. The nightlies,
named `nightly-YY.WW.DR`, and the releases of a day share these digits, and
the digit only increases: each new build takes one more than the highest
digit a build of that day already used, so the names of one day follow time.
The day's first nightly is `0`. A release never takes `0`: it takes one more
than the highest digit the day used, or `1` when no build of the day used a
digit above `0`, which is the common case his first sentence names. A day
holds at most ten builds.

Wednesday 9 December 2026, in ISO week 50 of 2026: the nightly is
`26.50.30`, a release after it `26.50.31`, a later nightly `26.50.32`, and
the next release `26.50.33`.

## What this requires

1. The nightly workflow passes the next digit of the day to the producer
   (`python3 third_party/unkernel/nightly.py next-index`), reading the digits
   the live nightly and the day's release tags used.
2. The release gate refuses a tag with `R` `0`, and its fix lists the digits
   the day already used, so the maintainer tags one more than the highest.
3. A build never reuses a digit its day already used, and never goes below
   one.

## What this supersedes

The reading of 2026-12-09 that `R` `0` is the day's automated nightly and `1`
to `9` are the day's releases. The rest of that ruling (the `YY.WW.DR` name,
its ISO week-year, week and weekday, its 8 characters and 2 dots) stands.
