---
title: Terminal Demonstrations
description: Recorded Ze command, configuration, monitoring, and access-control workflows from reproducible tape files.
category: observe
journey: Evaluate
---
# Terminal Demonstrations

These recordings run real Ze commands against isolated local fixtures. Each checked-in tape file defines every keystroke, pause, and terminal size. A release can therefore regenerate the recordings when Ze changes.

Press **Play** to go straight to the first command. To read the introduction
first, select the opening chapter from the contents.
Each chapter explains what we’ll do and what to look for in the output.
Use **Chapters** to revisit a step, **Zoom** to enlarge the terminal or
**Full screen** to use the whole display.
<!-- source: website/assets/js/lab-player.js -- mountLab, layout -->

You can select and copy commands in the terminal. The guided player adds
reading time to the recording and shortens long pauses in some walkthroughs.
The browser lab walks you through one captured screen. All the examples
use local fixtures and the player runs from this site.
<!-- source: internal/le/site/demo.go -- demoKindAssets, renderDemoHTML -->

Each demo also appears beside the documentation for the feature it exercises. The transcript below each player provides the same command sequence without replaying the recording.

## Continuous live configuration showcase

One independently recorded session starts with ExaBGP migration and the live BGP
dashboard. The migration preserves the neighbor's identity, local and remote
AS numbers, and configured hold time. The session then loads, proves, diagnoses
and repairs eight features on the same running Ze daemon. Each topic below uses
the same configuration and demonstration fragments as this continuous recording.
<!-- source: demos/terminal/showcase/demo.tape -- authored chapter order -->
<!-- source: internal/le/site/terminaldemo/validate_showcase_topics.go -- validateShowcase -->

<!-- terminal-demo: showcase -->

## Interactive command launcher

<!-- terminal-demo: launcher -->

## Live BGP dashboard

<!-- terminal-demo: cli-dashboard -->

## ZeFS and SSH configuration

<!-- terminal-demo: zefs-config -->

## Read-only operator access

<!-- terminal-demo: rbac -->

## Traceroute in an isolated Linux lab

<!-- terminal-demo: traceroute -->

## Web configuration commit

<!-- terminal-demo: web-config -->

## Confirmed commit rollback

<!-- terminal-demo: commit-confirmed -->

## RPKI validation enforcement

<!-- terminal-demo: rpki -->

## Live IRR filtering and AS-SET diagnosis

<!-- terminal-demo: irr-filter -->

## Route installation from BGP RIB to Linux FIB

<!-- terminal-demo: rib-fib -->

## Live warnings and retained errors

<!-- terminal-demo: health-reports -->

## Configuration views and formatter pipes

<!-- terminal-demo: config-views -->

## BFD-triggered BGP failover

<!-- terminal-demo: bfd-failover -->

## OSPF adjacency and learned route

<!-- terminal-demo: ospf-adjacency -->

## Native IPsec configuration and proposal diagnosis

<!-- terminal-demo: ipsec -->

## Live traffic attribution

<!-- terminal-demo: traffic-anomaly -->

## VRRP uplink tracking and gateway failover

<!-- terminal-demo: vrrp-tracking -->

## Offline Linux host inventory

<!-- terminal-demo: host-inventory -->

## Configuration dependency impact

<!-- terminal-demo: config-graph -->
