# Reserving the BGP graceful-restart marker

Thomas Mangin, 2026-12-01.

An operator-initiated restart, reboot or full-store restore needs to record the BGP restart before tearing down the sessions. If the filesystem is full, today's temporary-file write can fail even though the marker contains only eight bytes. Thomas asked:

> can we pre-allocate the space on the drive to not have this issue ?

The proposal was to reserve the blocks the marker writer will actually use while the disk is writable, verify the write with the filesystem full, and test a crash during publication. A read-only device or a failed sync can still prevent durable publication. In that case the recommendation was to report the error and keep the current peers running. Thomas answered:

> yes, in that case I agree.

A rejected restart or reboot leaves the daemon serving. A rejected full-store restore also discards its unaccepted staged snapshot and leaves the active configuration in place.

For the recovery test, Thomas later asked, “can you no instead mock the write function to fail and make sure the recovery work ?” The dispatcher test injects a partial staging write followed by `EIO` for restart, reboot and full-store restore. It checks that Ze keeps serving, accepts a retry and uses the resulting restart permission once. Publication with zero free blocks and power-loss durability have no recorded demonstration.

## Where the marker lives

Thomas Mangin, 2026-12-01.

Today the marker is the store key `meta/bgp/gr-marker`, so `request data backup` copies it and a full-store restore reinstalls it. The BGP doctor coverage spec proposed a private host-local record that the storage owner keeps beside `database.lock`, outside the tree that full-store recovery replaces. Thomas chose the layout:

> Keep it beside the database (Recommended)

The marker therefore lives in that host-local record beside the database, and never under a key of the restorable store.

A backup never arms another router. Taking, copying, inspecting or restoring a backup never causes a router to act on a marker that it did not record itself, and in particular never makes it set the Restart State bit. A backup taken from one router and restored on another carries no restart authorization to it.
