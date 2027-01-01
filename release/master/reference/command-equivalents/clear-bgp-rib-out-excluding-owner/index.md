# `clear bgp rib out-excluding-owner owner <owner>`

Replay while excluding one original destination owner\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear bgp rib out-excluding-owner owner <owner> [family <family>]`
- Registry path: `clear bgp rib out-excluding-owner`
- Mode: Daemon
- Wire method: `ze-bgp:rib-clear-out-excluding-owner`
- Backends: any backend
- Task support: forbidden: the MCP server never answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: map
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Re\-advertise to current destinations except one captured original peer owner\. This narrows replay and grants no send permission\. The ordinary out command and its literal peer selectors keep their existing grammar\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `owner` | uint | yes | any value of this type | Original destination owner to exclude | Original configured Peer owner excluded from replay\. |
| `family` | string | no | any value of this type | Address family to replay\, such as ipv4\/unicast | Write the family after its keyword\, as family ipv4\/unicast\. Omit it to replay every family the session negotiated\. |

## Failures

| Error | Why | Fix |
| --- | --- | --- |
| The owner\-excluded route replay has an invalid scope | Supply one nonzero original owner and an optional registered address family | `ze clear bgp rib out-excluding-owner owner <nonzero-owner> [family <afi/safi>]` |
| The owner\-excluded route replay could not complete\: context deadline exceeded | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: a live destination has no original owner | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: a live destination has no captured control metadata | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: a live destination has no observed address | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: a live destination has no matching original owner | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: a live destination has no captured UP receipt | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: a retained sent route has no immutable attribute snapshot | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: an ordinary destination has no deciding refresh worker | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: the captured ordinary destination has ended | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay could not complete\: the captured ordinary destination has another owner | Replay must preserve each destination\'s original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: selected dispatcher failed fatally | The dispatcher stopped deciding output for every destination\, so no refresh can settle and the bracket was left open with no EoRR\. | `ze request plugin restart <configured-name>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: selected refresh dispatcher has stopped | The deciding dispatcher stopped before queueing the family refresh\, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again\. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: selected refresh family was not registered for this captured Session | The requested family was registered after the destination\'s session came up\, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again\. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: selected refresh marker writer is unavailable | The deciding dispatcher has no marker writer bound\, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again\. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: selected refresh owner differs from the captured Session | An active or queued refresh on the destination carries a different owner\, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again\. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: ordinary destination did not queue or settle before the deadline | The command deadline expired before every ordinary destination family was queued and settled\, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again\. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: captured ordinary destination session ended | The captured session ended\, and the new session\'s initial advertisement sends this family again\. | `ze show bgp peer \| limit ip <peer>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: captured auxiliary destination session ended | The captured session ended\, and the new session\'s initial advertisement sends this family again\. | `ze show bgp peer \| limit ip <peer>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: auxiliary BoRR\, bound replay\, or EoRR request failed | When the BoRR was refused\, nothing of the family was sent and the peer keeps the routes it has\. When a bound replay or EoRR request failed or expired\, or the BoRR got no answer\, no EoRR follows and the peer may hold stale routes until sent again\. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner\-excluded route replay failed for \<count\> destination\(s\) \(\<family\>\)\: overtaken row did not settle before the command deadline | One or more captured sent rows stayed overtaken when the 30 s budget ended \(the first is named\, the others are counted\)\, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again\. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner\-excluded route replay failed for 1 destination \(all families\) | Two or more families of one live destination failed and got no EoRR\. The line of each family says what the destination was sent\. | `ze clear bgp rib out <peer>` |
| The owner\-excluded route replay failed for \<count\> destinations \(\<family\>\) | Two or more live destinations failed and got no EoRR\. The line of each destination says what it was sent\; repeat the owner\-excluded replay as typed\. | `ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]` |

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
