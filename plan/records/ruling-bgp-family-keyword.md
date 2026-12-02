# BGP family command spelling

Thomas's CLI review, 2026-12-01.

> `show bgp | summary`
>
> `show bgp family <afi> <safi> | summary`

> and yes it should be | summary

> `show bgp <afi> ...` must be changed to be `show bgp family <afi> ...`
>
> It is one of our rule that we can not have an option and keyword at the same location
>
> can we enforce it by code ?

The word after `show bgp` belongs to the command tree. `family` introduces
the AFI and SAFI values. The `summary` pipe applies to the all-family view
and to the selected family view.

## Output coverage and review

Thomas asked for “BGP state machine status and time when established”, then
asked for all commands to be checked against VyOS output. When asked whether
to cover missing operations too, he answered “Be exhaustive add all you can”.

Keep the implementation local. Once the commands have been implemented and
verified, an independent agent checks the existing vendor comparison page
against the working commands. Thomas answered “Proceed with independent
Codex review” when told the repository's design tool cannot record this
harness's verdict. The formal approval record remains pending.
