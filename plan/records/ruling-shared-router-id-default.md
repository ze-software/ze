# A shared router-id is accepted by default, with a warning

On 2026-12-22 a session found that Ze refused the second session of a router
that peers over both IPv4 and IPv6, because both sessions present one
router-id. It asked Thomas: "Do you want me to change Ze's default so that it
accepts that second session and logs a warning?" He answered: "Seems that you
want to do the right thing, so yes".

The rest is the agent's reading, not his words. The leaf
`bgp session allow-shared-router-id` keeps its name and has no default value:

| Value | What Ze does with the second session |
|-------|--------------------------------------|
| absent | accepts it and raises `doctor-bgp-router-id-shared` |
| `true` | accepts it with no warning |
| `false` | refuses it with Bad BGP Identifier |

RFC 6286 Section 2.1 says that the identifier "should be unique within an AS",
in lowercase, and that it is the same for "every local interface and every BGP
peer" of one speaker.
