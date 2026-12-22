# Contributing to Ze

Contributions to Ze can be code, documentation, bug reports, or results from trying it with other routers. Development happens in the public repository and issue tracker.

AI-assisted contributions are welcome. We prefer recent, capable models, and this
is a recommendation. The [contribution policy](https://github.com/ze-software/ze/blob/main/CONTRIBUTING.md#ai-assisted-contributions)
lists example models and explains the requirements that apply to every contribution.

<div class="contribute-intro">
  <article class="contribute-route cat-meta">
    <span class="contribute-route-kicker">Code</span>
    <h2>Contribute a fix</h2>
    <p>Small, tested changes are welcome: parser fixes, command output fixes, protocol edge cases, docs corrections, and tests that detect incorrect behavior.</p>
  </article>
  <article class="contribute-route cat-observe">
    <span class="contribute-route-kicker">Evidence</span>
    <h2>Bring a trace, lab, or transcript</h2>
    <p>Reports of tests with other routers, QEMU test results, failing <code>.ci</code> test logs, and browser captures are useful because they show exactly what broke and what should be checked next.</p>
  </article>
  <article class="contribute-route cat-secure">
    <span class="contribute-route-kicker">Care</span>
    <h2>Handle security privately</h2>
    <p>If an unauthenticated peer can trigger it, or if it can escalate access, use the <a href="../security/">security policy</a> instead of a public issue.</p>
  </article>
</div>

## The contribution contract

<div class="contribute-contract cat-meta">
  <div>
    <span class="contribute-label">Hard requirement</span>
    <h3>Every contribution requires a sign-off.</h3>
    <p>Each contribution commit requires a <code>Signed-off-by</code> line, which signifies agreement to Ze's <a href="https://github.com/ze-software/ze/blob/main/CLA.md">Contributor License Agreement</a>. The <a href="https://github.com/ze-software/ze/blob/main/CONTRIBUTING.md#commits-and-license">commit preparation guide</a> explains how to add it through the repository's commit-script process.</p>
    <p>You keep your copyright. What you grant is a broad, non-exclusive license for the Maintainer to use your contribution, including the right to relicense it, alone or combined with the rest of the project, under different license terms. You also grant a license to any patents of yours that your contribution would otherwise infringe.</p>
  </div>
  <aside>
    <strong>Why this exists</strong>
    <p>The CLA lets the maintainer offer a commercial license without seeking fresh permission from every past contributor. Ze remains available to everyone under AGPLv3.</p>
  </aside>
</div>

## How Ze is funded

<div class="contribute-funding cat-meta">
  <div>
    <span class="contribute-label">Stewardship</span>
    <h3>Supported by Exa Networks</h3>
    <p>Ze is currently developed by Thomas Mangin, with his time on the project supported by <a href="https://exa.net.uk">Exa Networks</a>. There is no subscription tier, no paid support contract, and no separate commercial entity behind it today.</p>
    <p><a href="https://exa.net.uk">Exa Networks</a> has been backing this work since 2009, when it started with <a href="https://github.com/Exa-Networks/exabgp">ExaBGP</a>, Ze's predecessor.</p>
  </div>
  <div class="contribute-funding-mark" aria-hidden="true">2009</div>
</div>

## Where to start

<div class="contribute-start">
  <a class="contribute-action cat-meta" href="https://github.com/ze-software/ze/issues">
    <span>Issues</span>
    <strong>Browse or file a bug</strong>
    <small>Use this for reproducible problems, missing docs, and clear feature gaps.</small>
  </a>
  <a class="contribute-action cat-meta" href="https://github.com/ze-software/ze">
    <span>Repository</span>
    <strong>GitHub is the source repository</strong>
    <small>Development moved off Codeberg in July 2026. Clone, issues and pull requests all live on GitHub.</small>
  </a>
  <a class="contribute-action cat-meta" href="https://discord.gg/T8s7CjPDne">
    <span>Discussion</span>
    <strong>Discuss a contribution</strong>
    <small>There is no formal good-first-issue program yet. Ask where help is most useful right now.</small>
  </a>
</div>
