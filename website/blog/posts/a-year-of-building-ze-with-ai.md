---
topic: development-methodology
title: A year of building Ze with AI
date: 2026-12-19
author: Thomas Mangin
description: In one year I went from supervising one coding agent to running several at once. Keeping control of the design is now the hardest part.

deck: I am happy for an agent to fix a small bug when it finds one. Somewhere between fixing a bug and redesigning a subsystem, I need it to stop and talk to me.

image: assets/blog/a-year-of-building-ze-with-ai.svg
image-dark: assets/blog/a-year-of-building-ze-with-ai-dark.svg
image-alt: Two graphs from one year of Ze's Git history: Ze's own Go files grew from 98,000 lines in December 2025 to 5.44 million in December 2026, while the share of commits changing agent rules or development tools peaked at 42.2 per cent in July.
---

On 19 December 2025 I started rewriting ExaBGP in Go, using YANG to describe the configuration. One year later, that rewrite has grown into Ze, a network operating system supporting several routing protocols.

In January, supervising a single AI coding agent took most of my attention. By the autumn I could leave several running at once while I did something else. That extra freedom brought a problem I did not expect: ask an agent to fix a bug, and I can come back to find it has redesigned an entire subsystem.

*Gemini helped me analyse the Git history, draw the graphs and draft this article, alongside earlier revisions with OpenAI Codex. The experience and conclusions are mine.*

## From supervising one agent to running several

From the start, I had no interest in using AI as an autocomplete tool. I only started using it when I thought it was ready to work as an agentic developer from written specifications. I agree with the agent on what a change must do and how we will test it, then let it write the code. With Claude Opus 4.5 in December and January, that approach became workable because I could hand over a specification and get back working Go code with tests. Even so, I had to set a clear objective and make sure the code followed the structure and design I had in mind.

Progress over the year was uneven. On Claude's Opus line, I liked 4.5, was fine with 4.6, disliked 4.7 and hated 4.8. The best model for a job can still be quite unpleasant to use. A lot changed with 5.0, and by the time 5.5 arrived on 22 September I liked it again.

Earlier models implemented what a specification asked for, yet corner cases and error-handling paths were still missed. Opus 5.5 was the first model that followed a specification properly and, when reviewing its own code against the design documents, spotted its own blind spots and fixed them. It also regularly spotted existing bugs in Ze while building a new feature. Whenever a fix needed a design of its own, I asked the agent to write a separate specification for it. So the better it became at finishing specifications, the more specifications I had.

I bought more paid AI subscriptions progressively over the year, upgrading to higher tiers and occasionally downgrading again as I ran more agents and needed more tokens. Until around Opus 5.5, paying for more capacity made little difference: I could only use roughly £400 a month in subscriptions before I became the bottleneck myself. That was also about the limit of what I could spend on standard subscriptions while respecting their terms. I could have spent much more using API pricing, but that was beyond the budget I had for the project. From 5.5 onwards, I could direct sessions at a higher level, have more confidence in the output and leave work running with less supervision.

Later in the autumn, I added a £400 OpenAI subscription for two months, running Sol 6.2 and Astra 6.2. That roughly doubled my token allowance at the time, letting me put proper work into website design without burning through the tokens I wanted to keep for router development. Those models proved capable web designers. A noticeable share of Ze's autumn Go growth came from the code that generates our website, which reached roughly 122,000 lines by 19 December.

On 22 November I added Gemini Neon alongside the other models. Gemini was the first model that really communicated with me like an engineer, giving a clear technical analysis of a problem alongside practical solutions. It worked at Opus 5.5's level or above, and when I asked it to fix a problem it stayed on track instead of getting distracted by other issues. That made it the first model that helped me reduce our backlog, though some of that may have come from rule changes we made on my system around the same time. I have no way to know. Once we got our test workflow running cleanly under Gemini, it also worked steadily through our long list of untested RFC requirements where Opus would often stop part of the way through. Gemini Neon is now my favourite model.

## What the growth curve measures

Lines of code are a rough proxy for engineering progress, because a refactor can add thousands of lines while leaving every packet on the wire unchanged. Tracked the same way across one year of one repository, the numbers still show how the pace shifted once I could leave several sessions running together. Our tooling counts lines of Go code, comments and blank lines separately, while the graph below plots the total of all three. On [19 December 2026](https://github.com/ze-software/ze/tree/71da9e846f01e303aa003516e8ef558aff08bd4c), Ze's own Go files (excluding third-party libraries) held 5.44 million lines in total, of which 4.06 million were code.

![Daily growth of Ze's own non-test Go lines, Go tests and functional tests from 19 December 2025 to 19 December 2026](../../assets/blog/a-year-of-building-ze-code-growth.svg)

*The [Activity page](../../project/activity/) carries the latest daily count. Between 11 April and 8 June, [220,358 lines of third-party Go](https://github.com/ze-software/ze/commit/23c777db95) sat outside our main vendor directory alongside our gokrazy Linux-appliance build tools, so the graph subtracts them out.*

Over the winter, our Go files grew by roughly 100,000 lines a month. Through the spring and early summer they grew by about 180,000 to 275,000 lines a month. From August to October the monthly increase passed half a million lines, November alone added 1.63 million, and the first 19 days of December added a further 715,000.

More than half of those 5.44 million total Go lines sit in tests. Go tests already outnumbered the rest of our Go code through much of the winter and again at the end of July. They briefly fell behind in late August when we ported our development scripts into Go as `le`, then moved ahead for good in mid-September. By 19 December we had 2.98 million total lines in Go tests and 2.46 million in the rest of our Go files. That 2.46 million figure includes about 571,000 non-test lines of `le` (including the website generator) that never ship in the router binary.

Outside the Go tree, the graph plots a further 399,000 lines of functional and interoperability scenarios that run Ze and check its behaviour against other routers. A large test suite still proves very little unless its checks verify that Ze obeys the protocol specifications. I wrote about how we test that behaviour in [AI slop is human slop](../ai-slop-is-the-wrong-test/) and [The proof is the expensive part](../the-proof-is-the-expensive-part/).

That approach works well for RFCs and behaviour on the wire, because a protocol specification defines the required outcome tightly enough for an agent to write tests that check it. User interfaces and other human-facing surfaces are much harder for AI to test, since it is difficult to define success in text alone. That remains one of Ze's weak points today.

## Why the commit count climbed even faster

Over one year we landed 21,940 commits. Monthly volume rose from a few hundred over the winter to 5,157 in October and 5,299 in November, with 2,047 more across the first 19 days of December. Part of that jump came from running several agents at once, because more sessions were finishing changes side by side. The other explanation is that newer models commit differently.

With Opus 4.5, an entire specification would often arrive in one large commit. Newer models usually split the same piece of work into smaller, individually reviewable commits with their tests alongside them. The same amount of engineering can therefore produce several commits instead of one. On [29 October](https://github.com/ze-software/ze/commit/684be1e871d116c449e9c48afc8b365c229edf3f) we turned that habit into an explicit rule: commit each self-contained change as soon as it is ready.

![Monthly commit volume compared with the share of commits touching AI rules and development tooling from 19 December 2025 to 19 December 2026](../../assets/blog/a-year-of-building-ze-commits-vs-rules.svg)

*The bars show total commits each month. The lines show the percentage of commits that changed our agent instructions, our development tools or both. December 2025 covers 19 to 31 December, and December 2026 covers the first 19 days.*

The [Git history](https://github.com/ze-software/ze/commits/71da9e846f01e303aa003516e8ef558aff08bd4c/) reflects that change in commit size. Across commits that changed Ze's own Go files, the median diff (additions and deletions combined) fell from about 413 lines in January to 155 in October. It then rose to 238 in November and 306 in December. Because our tasks also changed over the year, I cannot say how much of the higher commit count came from switching models and how much came from the work itself.

The lines on the same chart show something else I felt over the summer: for months, a large share of our commits went into how we developed Ze instead of into the router itself. In July, 42.2 per cent of commits touched our agent instructions, our development tools or both, with 37.0 per cent changing the instructions alone. A single commit can modify both a rule and a router package, so those shares do not measure my hours directly, but the autumn shift is plain. Commits touching agent instructions fell to 5.3 per cent in October and stayed around 8 per cent in November and December. The combined share stayed near a quarter because `le` continued to take roughly a sixth to a fifth of our commits.

## Fighting the rules, and throwing away what stopped helping

Over the summer I had a tough time with the rules and spent a lot of effort fighting the system over them. A rule could be written down clearly and still be ignored or applied badly, and keeping that straight was hard work. Every time an agent repeated a mistake, I had to decide whether to add an instruction or build an automated check to catch it. I wrote about that trade-off in [The repository is half the AI harness](../the-repository-is-the-ai-harness/) and [AI coding has not had its Rails moment](../ai-coding-has-not-had-its-rails-moment/). Alongside those instructions and checks, we also kept a written summary of what had gone wrong after each job.

By early August we had 943 summaries, and almost none of them helped. Because they were filed by job, checking whether an agent had made the same mistake before meant remembering which job it had happened in. On 9 August we cleared the collection out. We moved the 184 summaries cited by Go source comments into our architecture documentation and deleted the rest. In their place we [started a problem journal](https://github.com/ze-software/ze/commit/2cff2050acd1f21a4847b547f2fe685e664bb5fe) with one file per class of mistake, adding a row each time that mistake turns up.

For example, our tests use a simulated clock so a simulation can advance by an hour without waiting in real time. When code bypassed it in [two different places](https://github.com/ze-software/ze/blob/2cff2050acd1f21a4847b547f2fe685e664bb5fe/plan/journal/clock-bypass.md) by reading the system clock directly, both entries went into the same file, so a recurring fault stood out immediately. Even that is of limited use on its own because agents rarely read the journal before making a change. We therefore moved much of that validation into automated hooks in our agent harness and into `le`. Those checks block recurring mistakes automatically instead of hoping an agent notices them.

![Lines in Ze's agent instructions, development tools and planning directory from 19 December 2025 to 19 December 2026](../../assets/blog/a-year-of-building-ze-management-system.svg)

*The upper graph counts lines in our agent instructions and related files. The lower graph tracks `internal/le/` (our Go development tool, including its tests) alongside `plan/`, the directory where we keep our specifications and project records.*

The sudden drops in the lower graph are easy to misread unless you check the Git history. When we deleted the old job summaries on 9 August, `plan/` shrank by more than 62,000 lines. The drop of over 137,000 lines on 24 September had a completely different cause. We had committed a bulk archive of raw test diagnostics the day before, decided it did not belong in Git and [deleted it](https://github.com/ze-software/ze/commit/b9779d6fbb24cc3051ecd2c33ddaf797eb85f80f). Then on 7 December we [removed another 206,000 lines of old snapshots and inventories](https://github.com/ze-software/ze/commit/b97dde9cab) that no tool or specification read any more. If you only look at the orange line for `plan/`, you might think we had suddenly finished hundreds of specifications.

The upper graph fell for a separate reason, though it came from the same problem of carrying too much text. By early August our agent instructions had passed 70,000 lines, so a fresh session had to read pages of rules unrelated to its task. We first moved the rules that always apply into [one core file](https://github.com/ze-software/ze/blob/main/ai/rules/CORE.md). The specialised rules went behind [a short index](https://github.com/ze-software/ze/blob/main/ai/rules/TRIGGERS.md) that tells an agent which file to read for each task. Then, on 30 August, we [moved descriptions of how Ze and its tools work into the documentation](https://github.com/ze-software/ze/commit/44af3c50783c8c3e041271293a882772fb9eb693) and [reduced more than a thousand overlapping directives to ten principles](https://github.com/ze-software/ze/commit/9ee958b7fa6bc13831c3fd6799eaa070ed4a1fda). That cut the instruction files to roughly 22,000 lines (sitting near 26,000 on 19 December).

I am now reaching the point where I think I should probably trim more of those rules back. Earlier models needed explicit instructions for spec-driven and iterative development, whereas today's models have enough training that their default behaviour already lines up with what we want.

## Running several agents in one codebase

I designed Ze around a core engine and plugins so the router can be extended, much like a browser. Third parties can build plugins I have not thought of, and at Exa Networks we can add features we do not intend to open source. Because each plugin defines its YANG configuration syntax alongside the code that processes it, every feature stays cleanly separated and easier to maintain. As a side benefit, that separation lets several agents work on different parts of Ze at the same time. One session can fix places where Ze ignores an error while another builds features in [Le Chaos](../le-chaos/), the fault-injection tool we use to test how BGP behaves when peers drop or stall.

Even when their tasks are separate, those sessions share one working directory. With raw Git commands, one agent can commit a file another agent is halfway through editing. Without a shared queue, competing builds and tests also overload the machine. In late August we replaced a collection of shell scripts, Python checks and Makefile targets with [`le`](https://github.com/ze-software/ze/tree/main/internal/le), a single development tool written in Go. `le` stages and commits only the files an agent names, keeping each commit separate from other sessions' edits, and limits how many builds and tests run at once. By 19 December, `le` and its tests totalled about 1.01 million Go lines, roughly 571,000 in non-test files and 435,000 in tests. That is nearly a fifth of all our Go lines, and none of it ships in the router binary.

Separate files do not prevent a change in one subsystem from breaking another. In October we wrote [short boundary guides](https://github.com/ze-software/ze/blob/895b352f22df2a898fd0a3d6157a1cbc4c924597/ai/doors/README.md) explaining which other parts of Ze depend on each area, and [added a check](https://github.com/ze-software/ze/commit/5aff23f38e37a2fc1f70ebc50ad7b99a9152ba4d) that refuses a code edit until the agent has read the guide. Around the same time, we began loading [my standing project decisions](https://github.com/ze-software/ze/blob/main/ai/META-DECISIONS.md) at the start of every session.

I did not design that file myself. One of the agents reviewed our rules system critically and proposed it. Because the agents are the ones who have to live inside this management system, I largely let the AI design its structure while I guide the content. That is the opposite of how I work on Ze's router code, where I want to decide the structure myself.

Under our [development process](../../project/ai-development/), a second agent checks the code and tests against the agreed specification, and any change that might weaken an existing test goes to a separate reviewer. When one of our checks raises a false alarm, I do not debug it myself. I get an agent to investigate the problem and report back, read its analysis, and discuss the plan to fix it. Having worked as a manager and director for a long time, I am used to delegating. What I want around Ze is an ISO-like quality system that largely looks after itself.

## Keeping control of the design

Those checks keep agents from stepping on each other. The hardest part is now keeping control of Ze's design while giving agents enough freedom to solve problems on their own. Suppose I ask an agent to fix a bug where a simulation reads the computer's clock instead of our simulated clock. If it spots the same mistake in another file, I am happy for it to fix both, because we have already decided which clock to use.

The trouble starts when an agent follows one problem into the next, and then into another. Each fix can look reasonable on its own, yet I can come back to find that the agent has designed and built an entire subsystem that looks nothing like what I wanted. Unpicking that work takes a long time. If the agent thinks we should change how every plugin gets the time, it may well be right. Even so, I want it to stop, explain why and propose a design before it starts rewriting the plugins.

It is much easier to restrict individual commands than to automate design judgement. In my setup, agents usually run without an interactive terminal on their standard input and output. In late October we required an interactive terminal for full release-verification runs. On [4 November](https://github.com/ze-software/ze/commit/f8c81dfa33dda67d8efe80326614309803569e1b) we extended that restriction to actions that only I should authorise in `le`, such as pushing to GitHub or recording owner approvals and overrides. We later added specification design approvals to the same check.

That split is useful because an agent can still do the preparation without running the final step itself. For a push to GitHub, the agent checks whether any unpushed commit is still waiting for my approval or an independent review, and lists what is ready to publish. If the agent tries to authorise the push itself, `le` refuses and prints the exact command for me to run. I review the commits and, once satisfied, [run that command in my own terminal](https://github.com/ze-software/ze/blob/main/docs/contributing/committing.md#pushing). `le` then writes a push script pinned to the exact commit I reviewed, never to the moving branch tip, and prints that commit hash. Once I confirm it matches, either I or the agent can run the script. Even if another session has added new commits in the meantime, those later commits wait for the next push.

A terminal check has clear limits. It stops an ordinary agent tool call, but it is no security barrier because any wrapper that opens a fake terminal (a pseudo-terminal) can get past it. Its deeper limit is that it can only guard discrete commands at the end of a task. By the time I review a push, the code is already written. I can tell `le` exactly which commands must wait for me, but I have no reliable way to make an agent notice when the next bug fix has become a design decision.

*Published: 19 December 2026. Last updated: 20 December 2026. The history of this article is available in the [project's Git repository](https://github.com/ze-software/ze/commits/main/website/blog/posts/a-year-of-building-ze-with-ai.md).*
