# Missing Downloaded Address List at Startup

Thomas decided it on 2 January 2027.

## What he was asked and shown

For `plan/release/fixes/spec-firewall-address-list-never-stored.md` (`C-4`), he was asked:

> If a downloaded address list is missing at startup, should Ze load all the rules with
> that list empty?
> Recommendation: Yes, but a rule that lets people in by that list lets nobody in until
> it arrives, you included.
> What the answer changes: `spec-firewall-address-list-never-stored`.

## His answer

"ok" (2 January 2027).

## What it settles

- At startup and after `clear policy address-group` or `clear irr`, a downloaded address
  list (URL, DNS, country, or IRR) with no stored data is treated as an empty list.
- The firewall table loads with its other rules and policy active, an alarm names the
  missing list and the fetch command, and a rule allowing access by that list lets nobody
  in until the list arrives.
- Commits naming an unpopulated list remain refused.
