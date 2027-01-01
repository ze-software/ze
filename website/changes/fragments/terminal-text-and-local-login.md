---
change: terminal-text-and-local-login
topic: Fleet
found-by: review
---

## Before

Text that another router or a managed device chose could carry terminal control characters, and `| table`, `| text` and a BGP monitor printed them, so that text could change what the operator saw on the screen. A hub whose grant allowed `delete data key` could also remove the local administrator's login from a device, which then had no way in when its hub was away.

## After

`| table`, `| text` and the BGP monitor remove control characters before they print a value. `| json` and the other structured formats are unchanged. A device refuses a hub that removes the name, the password or the SSH keys of its local administrator. A hub whose grant allows `update data key` can still write them.

## Corrects

none

## Exposure

Any operator who read such text in a terminal was exposed. The login removal needed a device whose `relay-profile` allows `delete data key`.

## Upstream

none

## Asked by

none
