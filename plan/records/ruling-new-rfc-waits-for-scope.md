# Ruling: a commit that starts following an unlisted RFC waits for a scope decision

- **Date:** 2026-12-21
- **Owner:** Thomas Mangin
- **Context:** The design of `plan/post-release/engineering/spec-commits-keep-website-counts-honest.md` makes `./le commit create` judge a shipped Go comment that cites a section of an RFC the shipped code did not cite before. It asked (Choice C-1) what an author must do when no profile lists that RFC, so that no summary may be written for it.

## The question

He was offered three options:

- (a) the author writes a short record saying that Ze follows the RFC and the published percentage leaves it out, the commit lands, and he decides on scope later;
- (b) the commit waits until he brings the RFC into a profile;
- (c) an RFC with no summary passes.

## Decision

His words, as transcribed:

> "Okay, you can implement, I will go with B but with an escape hatch where I can decide to not bring it in scope"

## What the main session read from them

These points are readings, not his words.

- The commit waits until he decides. An author or an agent cannot let it through alone.
- He decides one of two things. Either the RFC joins a profile, and its summary is written and finished, or it stays out of scope, and his decision is recorded.
- The record that keeps an RFC out of scope is made only from his own terminal, because it holds his decision.
- An RFC that shipped code already cited before the check exists is existing debt, and it waits for nothing.
