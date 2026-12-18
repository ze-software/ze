---
spec: show-rib-12-bgp-product-senders
topic: Looking Glass
---

## Before

Looking Glass BGP and BMP route endpoints and pages (`routes/protocol/{name}`, `routes/peer/{peer}`, `routes/count/protocol/{name}`, `routes/export/{name}`, `routes/table/{family}`, `routes/prefix`, `routes/search`, `routes/bmp/{name}`, the peer page, CSV download, route detail, and topology graph) queried the daemon with `show bgp rib` and placed views before `| limit` filters (`show bgp rib | received | limit peer ...`, `show bgp rib | sent | limit peer ...`, `show bgp rib | best | limit family ...`, `show bgp rib | limit protocol bmp | limit peer ...`). REST convenience routes `GET /api/v1/rib/{family}` and `GET /api/v1/rib/{family}/best` dispatched `show bgp rib | limit family <family>` and `show bgp rib | best | limit family <family>`, FlowSpec firewall table notices pointed operators at `show bgp rib | best | limit family ipv4/flow`, and the MCP `ze_execute` tool schema showed `show bgp rib` as its example.

## After

Every Looking Glass BGP and BMP route query and every REST RIB convenience route now dispatches canonical `show rib | limit protocol <bgp|bmp>` lines with all `| limit` filters before the view and any terminal (`| count`, `| histogram`) last, under the caller's authorization identity. Looking Glass received routes, prefix lookups, route details, histograms, and topology graphs query `| received`, export routes and peer sent counts query `| advertised`, best-path tables query `| limit family <family> | best`, BMP peer lookups query `show rib | limit protocol bmp | limit peer <name>`, and birdwatcher `primary` reads each route's `attributes.best` field. `GET /api/v1/rib/{family}` dispatches `show rib | limit protocol bgp | limit family <family> | sent-received` to keep returning both received and advertised routes, and `GET /api/v1/rib/{family}/best` dispatches `show rib | limit protocol bgp | limit family <family> | best`. FlowSpec firewall table notices now reference `show rib bgp | limit family ipv4/flow | best`, and the MCP `ze_execute` tool description shows `show rib bgp`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
