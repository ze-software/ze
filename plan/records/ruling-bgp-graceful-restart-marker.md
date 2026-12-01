# Reserving the BGP graceful-restart marker

Thomas Mangin, 2026-12-01.

An operator-initiated restart, reboot or full-store restore needs to record the BGP restart before tearing down the sessions. If the filesystem is full, today's temporary-file write can fail even though the marker contains only eight bytes. Thomas asked:

> can we pre-allocate the space on the drive to not have this issue ?

The proposal was to reserve the blocks the marker writer will actually use while the disk is writable, verify the write with the filesystem full, and test a crash during publication. A read-only device or a failed sync can still prevent durable publication. In that case the recommendation was to report the error and keep the current peers running. Thomas answered:

> yes, in that case I agree.

A rejected restart or reboot leaves the daemon serving. A rejected full-store restore also discards its unaccepted staged snapshot and leaves the active configuration in place.
