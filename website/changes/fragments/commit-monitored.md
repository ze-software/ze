---
spec: commit-monitored
topic: Config Editor
feature: configuration
pages: docs/guide/config-editor.md, docs/guide/cli.md, docs/guide/configuration.md, docs/guide/config-reload.md, docs/guide/operations.md, docs/guide/firewall.md, docs/guide/policy-routing.md, docs/guide/logging.md, docs/features/cli-commands.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fttp-cpe/index.md, website/guides/index.md
compare: website/compare/nos/management.md
checked: docs/features/configuration.md, website/faq/faq.md, website/compare/bgp/projects.md, website/use-cases/fleet-management/index.md, website/zeledon/index.html
---

## Before

`commit confirmed <seconds>` was the one commit that protected you from losing a remote
router. A change that cut you off stayed until the whole time had passed: with
`commit confirmed 300` you waited 5 minutes. A good change was rolled back when you forgot
`commit accept`. Nothing told you that a firewall change had blocked new SSH logins while
your open session still worked.

## After

`commit monitored <seconds>` applies the change and watches your connection. The router
sends a heartbeat to your client each second, and your client logs in once more to show
that a login still works. Three heartbeats in a row with no answer, or no working login
within 3 seconds, roll the change back at once. When both held until the end, the change is
permanent and you type nothing. The line above the prompt shows the time left and the lost
heartbeats.

On a slow or a bad line, allow more losses with `set system ssh heartbeat loss-limit 10` on
the router, or `ze --system-ssh-heartbeat-loss-limit 20 cli` on your side. Ze uses the
values of the side that waits longer. They need no restart.

If you quit during the period, Ze asks whether to keep the change or to roll it back.

It works in `ze cli`, `ze config edit <name>` and `ze ssh`. Ze refuses it in the web editor,
from another SSH client and in a session from the router itself, applies nothing, and names
the commit to use there. Use `commit confirmed` with a one-time password, because your
client logs in twice. It checks your own access and nothing else.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
