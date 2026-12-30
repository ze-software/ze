# Files and images on the two hosts that only Thomas removes, 2026-12-30

Closed handovers left these behind, and agents may not remove them. The list
comes from handovers 25 and 39. Nothing here was looked at on the server. On the
Mac, Docker had no `colima-ze` context on 2026-12-30, so the image could not be
looked for. If a thing is already gone, its command removes nothing.

## On the Mac

| What | Exact name | Left by |
|------|------------|---------|
| Docker image, `ze` Colima profile | `ze-deployment-journeys-grub:f96ab875` | `spec-deployment-user-journeys`, closed 2026-11-14 |

With the `ze` profile running:

```
docker --context colima-ze image rm ze-deployment-journeys-grub:f96ab875
```

## On the server `claude`

| What | Exact name | Left by |
|------|------------|---------|
| Backup of the server's tree | `~/.cache/ze-server-tree-backup-20261114/` | `spec-deployment-user-journeys` |
| Archive in the checkout | `tmp/deployment-migration-2026-11-13.tar` | the same |
| Docker check images | every image named `ze-m14-*` or `ze-m14b-*`. The handover gives the patterns and not the full names | handover 25, item 12 |
| Session folders in the checkout | `tmp/session/2026-11-10-224742/`, `tmp/session/2026-11-10-234952/`, `tmp/session/2026-11-11-014000/` | the closing sessions of 10 to 12 November |
| Session folder kept for `spec-lint-backlog-3-test-tooling` | `tmp/session/2026-11-12-014013/`. That spec closed on 2026-11-23 (75410f01d1), so nothing needs it now | the same |
| Other files in the checkout | `bin/le-close-open-nov11/`, `tmp/access-close/`, `tmp/commit-weakening-approved-8b5d7643.md` | the same |

First look at what is there:

```
cd /home/thomas/Code/github.com/ze-software/ze/main
ls -ld ~/.cache/ze-server-tree-backup-20261114 tmp/deployment-migration-2026-11-13.tar tmp/session/2026-11-10-224742 tmp/session/2026-11-10-234952 tmp/session/2026-11-11-014000 tmp/session/2026-11-12-014013 bin/le-close-open-nov11 tmp/access-close tmp/commit-weakening-approved-8b5d7643.md
docker images --filter 'reference=ze-m14-*' --filter 'reference=ze-m14b-*'
```

Then remove it. The backup and the archive hold the only copies this record knows of:

```
cd /home/thomas/Code/github.com/ze-software/ze/main
rm -rf ~/.cache/ze-server-tree-backup-20261114 tmp/session/2026-11-10-224742 tmp/session/2026-11-10-234952 tmp/session/2026-11-11-014000 tmp/session/2026-11-12-014013 bin/le-close-open-nov11 tmp/access-close
rm -f tmp/deployment-migration-2026-11-13.tar tmp/commit-weakening-approved-8b5d7643.md
docker images --filter 'reference=ze-m14-*' --filter 'reference=ze-m14b-*' --format '{{.Repository}}:{{.Tag}}' | xargs -r docker image rm
```

Delete this record once both hosts are clean.
