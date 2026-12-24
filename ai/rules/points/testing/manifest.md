---
title: Testing
when: writing, changing, or deleting any test, before writing implementation code for new behavior, or changing plugin supervision, config reload or daemon stop
severity: blocking
related: completion, platform-linux, rfc-compliance
---
directives ## Directives
  write-the-test-first-and-never-weaken-it
  draft-a-ci-before-it-goes-live
fix-code-not-tests ## Fix Code, Not Tests
  fix-the-code-when-a-test-fails-not-the-test
  the-weakening-the-hook-cannot-see
the-affected-population-is-not-the-edited-population ## The Affected Population Is Not the Edited Population
  the-tests-you-write-for-a-change-are-green-by-construction
lifecycle-regressions ## Lifecycle Regressions
  select-every-lifecycle-scenario-the-change-reaches
  the-lifecycle-scenarios-and-where-each-outcome-is-declared
mutation-testing ## Proving a Test Discriminates
  an-applied-discrimination-cut-is-marked-so-it-cannot-reach-a-commit
rfc-tagged-tests-blocking ## RFC-Tagged Tests
  never-edit-an-rfc-tagged-test-to-match-the-code
  name-a-single-rfc-test-file-for-its-rfc
ci-sleep-justification ## CI Sleep Justification
  justify-every-sleep-in-a-ci-test
temporary-files ## Temporary Files
  use-project-tmp-for-scratch-files
native-test-actions ## Native Test Actions
  run-the-focused-test-through-a-native-action
  the-action-or-page-that-owns-each-test-question
