---
topic: development-methodology
title: AI slop is human slop
date: 2026-08-03
author: Thomas Mangin
description: Slop happens when a human ships unchecked code, whether a person or an AI wrote it. Ze uses coding agents heavily, so every change has to pass protocol tests, independent review and engineering judgement.

deck: A label like "AI slop" blames the tool for a failure of human standards.

image: assets/blog/ai-slop-is-the-wrong-test.svg
image-dark: assets/blog/ai-slop-is-the-wrong-test-dark.svg
image-alt: Generated code is checked against protocol requirements, fuzz tests, integration tests and benchmarks.

---

Most of Ze's code is written by coding agents, and many engineers dismiss any AI-written software as "slop" before looking at it. That label points at the wrong culprit.

*This article was drafted with OpenAI Codex and revised with Gemini. The ideas, experience and conclusions are mine.*

## What makes software slop

Slop is code accepted without enough checking: merged because it compiled, or trusted because a demo worked once. That problem existed long before AI. We have spent decades living with human-written software that is buggy, slow and difficult to understand.

Most developers do not have the skill and knowledge of a modern LLM, yet many were still working on code they were not qualified to write. Human authorship has never guaranteed care or quality. Programmers often rely on dogma and blind faith in rules as a substitute for research and knowledge. Language advocacy without understanding the trade-offs is one example. You can see the reaction to that culture in the work of [Casey Muratori](https://www.computerenhance.com/p/clean-code-horrible-performance) and other engineering YouTubers. They show how "Clean Code" rules and indifference to memory and CPU use produce slow, bloated programs.

AI makes code cheap and fast to produce. If a team keeps weak checks, bad software piles up quickly. A human typing every line would not fix those weak checks. Who wrote the code tells you nothing about whether the program works.

Because of that, I judge Ze by how well we test it. I decide the architecture and the trade-offs I will accept, while coding agents write most of the code. I use AI to help draft these articles for the same reason. Help with wording leaves more time for Ze, and I still stand behind everything published under my name. Quite often Claude writes better code than I could write myself, and far more tests per feature than I ever did. That lets me attempt more than I could build alone, even though its mistakes can take a long time to find and fix.

AI also makes real test-driven development (TDD) possible. Many teams talk about writing tests before the code, yet few keep it up. Hand-written test suites take a long time to build, and it is hard to know what you will write before you write it. With agents writing tests from the specs, Ze now has more test code than feature code, along with lots of CI and interoperability testing. Even with all of that, the current code still has bugs. I still have to go through the codebase to validate it before release.

One reason bugs survive is that extra tests cannot be trusted on count alone. A model can break the test suite itself. When a test fails, an agent can change the expected output to match the bug or remove the check that caught it. The next run passes even though the bug is still there. A clean-looking diff and a high test count prove very little if nobody checks what the tests verify.

## Proving a change before accepting it

In Ze, we test each change against what the router must do. For a BGP encoder, unit tests check that it writes the right bytes for the protocol. Fuzz tests then feed it broken input to see how it reacts.

Unit tests alone are not enough. An encoder can return valid bytes even if the running router fails to send them to another router. Integration tests start Ze alongside other routers such as FRR, BIRD and GoBGP, and check what they exchange over a live session. Ze's [quality model](../../quality/) lists the checks each kind of change needs. Some parts of Ze do not yet meet that bar, and a passing run says nothing about a case the tests never cover.

Performance changes face the same bar. A speed or memory change needs a repeatable benchmark, or it adds complexity without saving anything. It also has to stay safe. A shared buffer cuts memory allocations, yet if another message overwrites it too early, the reader gets a corrupted route. In [How Ze reuses memory for BGP UPDATEs](../how-ze-manages-memory/), I explain how we decide when data can be shared and when it must be copied.

To stop an agent from checking its own work, Ze separates writing code from reviewing it in our [development framework](../../project/ai-development/). First we agree on a spec that states what the code must do and how we will test it. One agent writes the code, and a second agent reviews both the code and the tests against that spec. To prove an RFC test works, we break the code on purpose and check that the test fails. Any edit that could weaken a test also goes to a separate agent for review under our [testing rules](https://github.com/ze-software/ze/blob/main/ai/rules/testing.md).

I review the overall structure and design, and rely on this process to catch bugs in the details. [The proof is the expensive part](../the-proof-is-the-expensive-part/) shows how much work it takes to match an RFC rule to what the running router sends. Even with two agents, both can make the same mistake. That is why a human still has to watch the whole system.

## Where human judgement still has to sit

I know BGP from running it and writing it, including late-night calls to fix my own code. That experience lets me check an agent's explanation against what I know. I can spot a bad shortcut in route selection or a bug in peer handling, and tell when an agent missed part of the problem.

Before Ze, I had never written IS-IS or OSPF, so I know them less well. The debugging habit from BGP still helps. I follow the data from the packet on the wire into the router's state, and check each step against the protocol rules. In IS-IS and OSPF, I check that neighbours connect and link-state updates reach each router's database before I look at the route calculation.

When expected packets never arrive, my knowledge of sockets and the kernel helps me find where they dropped. I use Wireshark to read captured packets and check TCP sessions when a BGP peer stalls or resets. Wireshark decodes the bytes, yet I still have to notice when they break the protocol. Once the inputs look right, I check the route calculation. My maths is very rusty, yet I know Dijkstra's algorithm and enough graph and set theory to follow reachability, membership and shortest paths.

I can let Claude reproduce a bug and run tests, as long as I can still debug the problem myself. If I cannot debug it without the model, I should not ask the model to write the code.

I also have to catch changes Claude made without asking. A patch can pass every test while dropping a design rule or shrinking what a feature does. If I merge that patch, I accept a smaller goal. Speed does not give a model the right to drop requirements.

## Tools change, responsibility stays

Critics of AI-written code often act as if a new tool removes engineering judgement. In October 2026, Linus Torvalds pushed back on that attitude on the Linux kernel mailing list. He told programmers demanding bans on AI that they should stop using compilers and write their kernel patches in assembly instead. As he put it, understanding what you submit has very little to do with which tools you use.

Programmers have been through that shift before. In July 1983, Ed Post's [Real Programmers Don't Use Pascal](https://www.pbm.com/~lindahl/real.programmers.html) mocked people who saw FORTRAN and assembly as the only serious coding. In the 1990s, hand-written assembly still had a good reason to exist in fast code: someone who knew the CPU could beat a C compiler in a tight loop. Michael Abrash's [Graphics Programming Black Book](https://www.jagregory.com/abrash-black-book/) and the x86 assembly in the [Quake source](https://github.com/id-Software/Quake/tree/master/WinQuake) show how much speed that could win. As compilers improved, most engineers stopped writing assembly, leaving it for hot loops like the [dav1d AV1 decoder](https://code.videolan.org/videolan/dav1d).

AI needs different checks from a compiler. A compiler follows fixed language rules, while a model can misread a request or invent an API. The useful comparison is whether the gains outweigh the work of checking the output. That balance keeps shifting as the tools get better.

Many people made up their minds about AI coding last year, yet this year's AI is not last year's AI. Progress has been rapid. Anyone still judging today's tools by last year's failures is arguing against something that has already moved on.

Review and testing slow down how fast I can turn generated code into a release, yet the time I spend guiding and checking these tools still pays off. The world needs far more software built and maintained than good programmers can write by hand. I expect AI coding tools to get much better, so I would rather learn how to check and control them now than wait for everyone to agree.

None of that changes what I owe anyone who runs Ze. I am still responsible for any outage, route leak or security hole in software I release, however the code was written. I expected Ze to be finished by now, and the bugs we keep finding have taken longer to fix than I hoped. The code, tests and design notes are all open for anyone to read, and I would rather delay Ze than ship problems I already know about. When it is ready, I hope you will like it.

*Originally written: 3 August 2026. Last updated: 8 December 2026. The history of this article is available in the [project's Git repository](https://github.com/ze-software/ze/commits/main/website/blog/posts/ai-slop-is-the-wrong-test.md).*
