Thomas Mangin · 19 December 2026

# Why Ze’s first release is late

This website first listed Q4 2026, and then December, as the target for Ze’s first release. I had hoped to publish that release today, on the project’s first birthday, and I am sorry for setting dates we could not keep.

At the start of Q4, on 1 October, we had 199 open tasks on our [release roadmap](https://ze-software.net/project/roadmap/). At the pace we were completing those tasks, I expected to clear the list before the end of the year. I underestimated how many new bugs we would find while fixing the bugs already on the list.

Since then we have completed 301 tasks, added 391 new tasks and moved 132 non-blocking tasks to later releases. That leaves 157 release tasks open on 19 December, as recorded in our [release history data](https://github.com/ze-software/ze/blob/9bc0f1aadbd58a21d917b9bd3df2bf5315eb0715/data/release-history.json), so after all that work the list is only 42 tasks shorter than it was on 1 October.

The [progress section on the home page](https://ze-software.net/#release-progress) shows which tasks we have completed and how many remain for each part of Ze, so you can see how close each part is to release.

## What ExaBGP taught me

I made my [first commit to ExaBGP on 3 September 2009](https://github.com/Exa-Networks/exabgp/commit/5490f7baf5981279e2360d88c735570bc9f72532) and [released it in July 2010](https://labs.ripe.net/author/thomas_mangin/exabgp-from-bgp-route-injector-to-bgp-engine/). Nearly 15 years later, on [25 May 2025](https://github.com/Exa-Networks/exabgp/commit/a254610e2a7356da5b680eab8a22b37ce80a16bb), I started using AI to review the ExaBGP code. AI helped me find and fix a large number of bugs that had sat invisible in production for over a decade without a single user ever reporting them.

AI code review is finding those same hidden bugs in Ze now, before our first release. When a bug turns up, we define the expected behaviour and write a test that reproduces the fault. Once one AI agent fixes the bug, a second AI agent [reviews the change independently](https://ze-software.net/project/ai-development/). That review regularly uncovers related cases we had not tested yet, which is why fixing one task often adds new tasks to our release list.

Take a multihop BGP session where two routers peer across an intermediate router using their global IPv6 addresses. A link-local IPv6 address works only on a directly connected link. If the remote router advertises a route whose only next hop is a link-local address, Ze cannot reach that next hop across the intermediate router. Until [yesterday’s fix](https://github.com/ze-software/ze/commit/09926b9453c265c442474b33d46684adfa8a9b75), Ze accepted that unusable route into its routing table and passed it on to other peers instead of refusing it.

Each time we fix a bug like this, we keep the test in our suite so any later change that reintroduces the bug fails automatically. Even with only 42 fewer open tasks than on 1 October, those 301 completed tasks and their tests have made Ze far more reliable.

That figure also understates how many bugs we have fixed. We only write a specification and track it on our release list for larger problems that need a design of their own. Smaller cosmetic issues and straightforward logic bugs are fixed and reviewed as part of ongoing work without a specification of their own, so the real number of fixes since October is much higher than 301.

Looking back, I was too optimistic when I thought I could start Ze with Claude Opus 4.5 and finish a reliable network OS with that model alone. I had hoped and expected AI models to improve during the year, and that progress turned out to be essential. Without the models available today, finishing Ze would be far harder and would take much longer than a year, leaving us much further from a release than we are now. I wrote more about how those models changed over the year in [A year of building Ze with AI](https://ze-software.net/blog/a-year-of-building-ze-with-ai/).

Ze already works for many use cases. I have been running Ze as a [secondary router on a second line at home](https://ze-software.net/blog/testing-ze-on-my-home-router/), and it has worked a charm, so our list of open specifications can make day-to-day use look rougher than it is.

Many of the corner cases we are fixing may never happen in production at all. AI does not distinguish well between a rare corner case and a serious flaw, so it treats both the same way. On the public Internet, a peer is not supposed to send an unusable link-local or private address as a next hop, so failing to check and reject that route might never come up in normal operation. Even so, I cannot in good conscience publish a stable release while we still know of bugs like these in the code.

## If you would like to try Ze

You can [try Ze in your browser](https://ze-software.net/#browser-lab) or [download an unsigned nightly build](https://ze-software.net/#nightly) for a Linux lab. Each nightly build replaces the previous one on the download site. We also intend to save selected builds as [pre-releases on the nightly repository](https://github.com/ze-software/nightly/releases), so you can download the same beta snapshot again when you repeat a test.

We can only guarantee backwards compatibility from the first stable release onwards. Until then, a configuration or script that works with one build may need to be updated for the next build, even between beta snapshots.

If you try Ze and something goes wrong, I would appreciate it if you could [tell us on GitHub](https://github.com/ze-software/ze/issues) which build you used, what happened and what you expected Ze to do.

*Gemini helped me revise this note from an earlier draft with OpenAI Codex.*
