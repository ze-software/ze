# NTP: what remains after the lease replay

NTP now asks the DHCP clients for the leases they hold, and looks server names
up through Ze's own DNS client. The code, its tests and its pages are committed
under the subject "ntp: learn held leases and use Ze's own DNS client". Four
things remain.

1. **Two functional tests have not run on Ze's own system since the change:**
   `storage-ntp-restart` (plugin suite) and `doctor-writable-paths` (ui suite).
   They wait for the Linux 7.4 guest kernel to be built on the Mac. Each then
   runs in the QEMU guest through `./le test qemu ci`.
2. **Item 23 of
   `plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md` still
   reads as open.** It is fixed, and its journal row in
   `plan/journal/first-notification-drops-current-state.md` says so. The next
   session that works on that spec marks the item fixed. What no test proves is a
   whole router that boots with DHCP option 42 as its only source of NTP servers.
3. **The release note is written and not committed.** It is
   `website/changes/fragments/ntp-client-polling-and-saved-time.md`, with the
   `"NTP"` line in `website/data/topics.json`. It uses the `change` key, which
   the commit tool accepts only once another session commits its news-surface
   check.
4. **`ze doctor` still looks NTP server names up through the host's resolver.**
   The release spec "names never through resolv.conf" owns that work. Another
   session wrote it and has not committed it yet.
