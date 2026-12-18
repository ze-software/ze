Output artifacts/zefs-config.webm
Source common.tape

Hide
Type "export ZE_CONFIG_DIR=/src/tmp/terminal-demos/state/zefs-config/config ZE_SSH_PASSWORD=secret123 SSHPASS=secret123"
Enter
Type "ze-demo run zefs-config prepare"
Enter
Wait+Screen /terminal demo prepared/
Type "ze-demo card zefs-config intro"
Enter
Show
Wait+Screen /====/
Sleep 250ms
Screenshot artifacts/zefs-config.png

Hide
Type "clear"
Enter
Show
Type "ze init"
Enter
Wait+Screen /username:/
Sleep 500ms
Type "admin"
Enter
Wait+Screen /password:/
Sleep 500ms
# The password is read without echo, so the recording shows only the prompt.
Type "secret123"
Enter
Wait+Screen /host \[/
Sleep 500ms
# Enter accepts the default shown in brackets. The name defaults to the
# hostname, which is ze in the demo container.
Enter
Wait+Screen /port \[/
Sleep 500ms
Enter
Wait+Screen /name \[ze\]/
Sleep 500ms
Enter
Sleep 2s
Type "ze config list"
Enter
Wait+Screen /\[data\] .*ze\.conf/
Sleep 2s
Type "ze data check"
Enter
Sleep 2s

Hide
Type "ze-demo run zefs-config start"
Enter
Wait+Screen /terminal demo ready/
Type "ze-demo card zefs-config ssh"
Enter
Show
Sleep 4500ms

Hide
Type "clear"
Enter
Show
Type "sshpass -e ssh ze-demo 'show bgp | summary'"
Enter
Wait+Screen /router-id/
Sleep 3500ms
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Sleep 1500ms
Type "set environment cli format default table"
Enter
Sleep 2s
Type "show | compare"
Enter
Sleep 3s
Type "commit now"
Enter
Wait+Screen /Session committed/
Sleep 1500ms
Type "exit"
Enter
Wait+Screen /operational\]/
Sleep 1500ms
Type "exit"
Enter
Sleep 1500ms
Type "clear"
Enter
Type "ze cli -c 'show bgp | summary'"
Enter
# The summary of one peer is taller than the screen, so the wait reads a row
# near its foot. Only the table draws a cell border before the field name.
Wait+Screen /│ peers-established/
Sleep 3500ms
Type "clear"
Enter
Type "ze cli -c 'show bgp | summary | text'"
Enter
# Only the text rendering starts a line with the field name.
Wait+Screen /(?m)^peers-established\s+\S/
Sleep 3500ms
Type "clear"
Enter
# The operator names the fields they want, in the order they want them.
Type "ze cli -c 'show bgp | select router-id local-as peers-established'"
Enter
Wait+Screen /(?m)^[^$\n]*peers-established/
Sleep 3500ms
# fill brings the fields select did not name back, in field-name order.
Type "ze cli -c 'show bgp | select router-id | fill alpha'"
Enter
# fill brings back the whole tree, taller than the screen: the speaker's
# fields scroll above the peer list, so the wait reads the last field name.
Wait+Screen /│ uptime/
Sleep 3500ms
Type "clear"
Enter
# The peers are their own subject, so show bgp peer answers their rows alone.
Type "ze cli -c 'show bgp peer'"
Enter
# One peer's row is drawn as a tall field list, so the wait reads its foot.
Wait+Screen /│ remote-port/
Sleep 3500ms
Type "clear"
Enter
Type "ze cli -c 'show bgp | raw' | head -14"
Enter
# head truncates above router-id, and the typed line carries only single
# quotes, so a double quote appears exactly when JSON output does.
Wait+Screen /"/
Sleep 4s
Type "clear"
Enter
Type "ze cli -c 'show bgp | summary | raw' | ze pipe text"
Enter
Wait+Screen /(?m)^peers-established\s+\S/
Sleep 3500ms

Hide
Type "ze-demo run zefs-config stop"
Enter
Wait+Screen /terminal demo stopped/
Type "ze-demo card zefs-config recap"
Enter
Show
Sleep 4500ms
