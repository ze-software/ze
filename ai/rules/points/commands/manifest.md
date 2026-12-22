---
title: Running Commands
when: running any test, build, lint, or verification command from Bash, or writing a shell loop that forks or waits
severity: blocking
---
directives ## Directives
  run-commands-through-native-actions-and-never-poll
  a-run-that-selected-nothing-exits-zero-so-read-what-ran
  heavy-jobs-are-admitted-by-native-actions-never-typed-raw
  heavy-work-starts-in-the-main-thread
  a-subagent-runs-no-command-past-five-minutes
  bash-must-not-edit-a-governed-document
  never-hardcode-bin-ze-ask-for-the-path
  never-delete-bin-le-ask-for-a-named-build
  le-follows-head-never-refresh-it-by-hand
  never-empty-the-shared-build-cache
  ze-is-cgo-free
no-pipes-on-expensive-commands ## Pipes
  never-pipe-an-expensive-command-read-the-log
write-ad-hoc-scratch-under-your-per-session-dir ## Scratch
  write-ad-hoc-scratch-under-this-session-s-private-directory
