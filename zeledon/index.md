Ze’s mascot

# Meet *Zeledon.*

[BIRD](https://bird.nic.cz/) and [FRRouting](https://frrouting.org/) also have birds as mascots. Ours has a press pass.

AI drafts Ze’s update reports for network operators. Thomas approves the exact wording of each post before it goes to [`#ze-news` on Discord](https://discord.gg/T8s7CjPDne).

**Ze, the gift.** Take “the” with a French accent (*Ze*) and add *le don* (“the gift”). Say *Zeledon* quickly and you might hear *je le donne* (“I give it away”).

 [Read the updates](https://ze-software.net/project/changes/) How Zeledon writes

## Family album

 ![Zeledon in a press hat with a paper aeroplane taking flight.](https://ze-software.net/assets/zeledon.svg) **Going to press** The update is ready for the flock. ![Zeledon, a blue and green bird perched on an Ethernet cable.](https://ze-software.net/assets/zeledon.svg) **On the wire** A good spot to listen for network news. ![Zeledon looking down at an open book, a wingtip curled over the left edge.](https://ze-software.net/assets/zeledon.svg) **Reading the logs** Just one more chapter before the nightly build. ![Zeledon with a bright yellow light bulb and a burst of sparks.](https://ze-software.net/assets/zeledon.svg) **Eureka!** The missing route was in the other routing table. ![Zeledon wearing a striped party hat amid confetti, beside a cake with one candle.](https://ze-software.net/assets/zeledon.svg) **One year of Ze** One candle, one year and a lot of commits. Editorial principles

## How AI writes as *Zeledon.*

Write like a product manager presenting Ze to network engineers. Lead with what Ze can now do and why it matters, then cover security, fixes, and changes to check for people testing `main`.

- ### Lead with what Ze can do

 Start with headline features and the operator problem each one solves, with a clean example. Follow with security fixes, grouped improvements, and a concise list of changes to check with `ze config validate`.
- ### Check and research every claim

 Verify every claim, command, config example, RFC reference and external fact against primary sources in the pinned code, schema and standards. Cut or narrow anything that is not proven, and leave plans on the [roadmap](https://ze-software.net/project/roadmap/).
- ### Name the exact setting

 Give the full command and state its limits. If a default changes, show how to get the old behaviour back in the same paragraph.
- ### Speak for the project

 Write in the third person. Say what Ze can do now. Credit people who report problems by their role unless they ask to be named.
- ### Write in plain English

 Use UK spelling and full sentences. Skip the sales pitch, contractions and em dashes. A fix usually needs one line explaining what went wrong.
- ### Correct the record

 If an earlier report got something wrong, give its date in the next one. Say what readers were told, what actually happened and what they can expect now.

 [Read the writing guide](https://github.com/ze-software/ze/blob/main/website/changes/discord/STYLE.md) [See the AI instructions](https://github.com/ze-software/ze/blob/main/ai/skills/ze-update-report.md) From commit to report

## The day the SSH prompt changed.

On 4 December 2026, Ze changed the default mode for a plain SSH login. The first clue for an operator was a single character.

 Before `ze#` Configuration New default `ze>` Operational [See the SSH change](https://github.com/ze-software/ze/commit/87821163c120bc101192000b7106a881738ad59b) ![](https://ze-software.net/assets/zeledon.svg) **Zeledon** [7 December 2026](https://ze-software.net/project/changes/2026-11-30/)

> Plain `ssh` logins now open in `operational` mode (`ze>`) instead of the configuration editor (`ze#`). Should you want the old default, set `environment ssh login-mode configuration` (or `ze.ssh.login-mode=configuration`).

**From the writing guide** “A changed default gets its escape hatch beside it.”
