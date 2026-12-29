---
spec: daemon-runtime-one-off-defects-6-provision-ipxe
topic: Installer
feature: installation
pages: docs/guide/ze-install.md, docs/guide/appliance.md, docs/guide/command-reference.md
compare: none: The network OS comparison already states that operators supply the iPXE files.
checked: docs/guide/quickstart.md, website/labs/appliance-install/index.html
found-by: review
---

## Before

`ze install remote` required the target administrator password on the
command line. It also accepted the text placeholders supplied for
`ipxe.pxe` and `ipxe.efi`. The target then failed to boot.

## After

Use `--ssh-password-stdin` without a value. Type the password at the
prompt or supply one line on standard input. Ze hides what you type and
refuses the old `--ssh-password` option. A target with a live store or
an image that includes its own credentials keeps those credentials.

Use `--ipxe-dir` to supply both iPXE images. If Ze finds a placeholder,
it stops before starting the servers and gives the path and build commands.
Replace any placeholder already in the TFTP directory. Staged files take
precedence over files in the source directory.

## Corrects

none

## Exposure

Anyone who could read the provisioning process arguments could see the
target password while the servers ran. The command could also remain in
shell history. This affected remote provisioning. The installation
database already used a password hash.

## Upstream

none

## Asked by

none
