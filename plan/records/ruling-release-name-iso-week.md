# Ruling: a Ze release is named by ISO week, YY.WW.NN

- **Date:** 2026-12-09
- **Owner:** Thomas Mangin
- **Context:** Releases were named `YY.MM.DD`, with a `.N` day counter for a
  second release of one day (ruling of 2026-11-28, recorded on
  `docs/architecture/config/system-update.md`). The counter made the name
  variable in length, and comparison had to read it numerically part by part.

## Decision

Thomas's words, as voice-transcribed:

> "our version number is going to be YYYY.WW.<release in the week> and not based on the month and day. it keeps the time base but make sure we can always express it with 8 chars and 2 dots"

The main session pointed out that a four-digit year cannot fit in eight
characters with two dots (`2026.50.1` is nine), recalled his ruling of
2026-11-28 ("We want only two characters for the year"), and read his words
back as:

> "Releases are named `YY.WW.NN`: two-digit year, two-digit ISO week, two-digit
> release counter within that week, always exactly 8 characters and 2 dots
> (`26.50.01`, `26.50.02`, then `26.51.01`). The year is the ISO week's own
> year, so 1 January 2027, which falls in ISO week 53 of 2026, is `26.53.xx`."

His answer: "LGTM".

He then refined the last field, as voice-transcribed:

> "we can change the last to be two number <first digit the day of the week> 1-Monday ... 7-Sunday and for each day we allow up to <0-9> 10 release"

And then:

> "so the nightly autoamted release can always be 0"

So the last two digits are `DR`: `D` is the ISO weekday, `1` for Monday
through `7` for Sunday, and `R` is the release within that day. `R` is `0`
for the day's automated nightly, and `1` to `9` for the releases a maintainer
tags. Wednesday 9 December 2026, in ISO week 50 of 2026, has its nightly
`26.50.30`, its first release `26.50.31` and its second `26.50.32`.

## What this requires

1. A release name is exactly `YY.WW.DR`: `YY` is `00-99` (ISO week-year
   2000-2099), `WW` is `01` through the last ISO week of that ISO year (52 or
   53), `D` is the ISO weekday `1-7`, and `R` is `0-9`, the release's position
   within that day. Nothing else is a release: no month, no day of the month,
   no extra counter, no `v` prefix.
2. The year and the week are the ISO 8601 week-numbering year and week, never
   the calendar year, so names sort in date order across New Year.
3. Because every field has a fixed width, comparing two names as text and
   comparing them field by field give the same order.
4. A tag dated after today (UTC) is refused.
5. `R` `0` belongs to the automated nightly of that day. A maintainer's
   release tag with `R` `0` is refused, so the two never collide, and a day
   holds at most nine maintainer releases.

## What this supersedes

The ruling of 2026-11-28 (`YY.MM.DD`, with `YY.MM.DD.N` for a second release of
one day). Its two-digit year stands.
