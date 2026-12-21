---
spec: appliance-perm-format
topic: Appliance
feature: containers
---

## Before

Appliance images formatted the persistent partition (`/perm`) with the build host's `mkfs.ext4` defaults, disabling metadata checksums (`-O ^metadata_csum`) and omitting project quota features and the stored `prjquota` mount option. Hosts missing `e2fsck` skipped the structural verification step with only a warning. The docker-host lab image used a separate plain `mkfs.ext4` invocation without a feature list, and the initrd cache key hashed only two hardcoded source directories, leaving edits in other packages imported by the installer served from a stale initrd.

## After

All persistent-partition formatters—appliance image builds, the docker-host lab image build, and QEMU guest ext4 fixtures—now derive from one fixed ext4 definition with `metadata_csum`, `project` and `quota` features, stored `prjquota` mount option, 256-byte inodes, 16384 bytes per inode, a 64 MiB journal, and the largest reserved group-descriptor area (`resize_inode` with `sparse_super` and `64bit`). Appliance and lab image builds require all four e2fsprogs 1.43+ tools (`mkfs.ext4`, `debugfs`, `tune2fs`, `e2fsck`), verify the superblock properties in Go (refusing `RO_COMPAT_GDT_CSUM` beside `metadata_csum`), and run a required `e2fsck -f -n` check; `ze doctor` and `./le setup` report missing tools. The docker-host lab image formats `/perm` sparsely on every build (rounding down past the backup GPT to whole 4096-byte blocks) and includes the format definition in its cache key. The initrd cache key now hashes the Go and embedded files of every package of this module in the installer's `go list -deps` import graph for the target architecture and build tags.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
