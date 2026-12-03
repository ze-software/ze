# The configure fragment leaves this same SSH candidate open after rollback.
Type "show system"
Enter
Wait+Screen /(?m)^│(?:[+*] )?host edge-original *│$/
Type "show | compare"
Enter
Wait+Screen /ze#/
Sleep 1s
Type "show | changes"
Enter
Wait+Screen /No pending changes/
Sleep 2s
Card topic-commit-confirmed confirmed
Type "load file absolute merge topics/commit-confirmed/2-confirmed-host.conf"
Enter
Wait+Screen /merged from \S*2-confirmed-host\.conf/
Type "show | compare"
Enter
Wait+Screen /edge-confirmed/
Type "commit confirmed 15"
Enter
Wait+Screen /Confirm within/
Type "commit accept"
Enter
Wait+Screen /Commit accepted/
# Keep the accepted change visible beyond its fifteen-second deadline. The
# window is longer than the trial's because the reading floor and the typing
# of commit accept must fit inside it.
Sleep 6s
Type "show system"
Enter
Wait+Screen /(?m)^│(?:[+*] )?host edge-confirmed *│$/
Sleep 1500ms
Type "exit"
Enter
Wait+Screen /operational\]/
Type "exit"
Enter
Wait+Screen /\$ /
Hide
Type "ze-demo run commit-confirmed await confirmed"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "ze cli -c \"show config history $ZE_CONFIG_DIR/ze.conf | yaml | no-more\""
Enter
Wait+Screen /revision:/
Sleep 2s
Type "ze-demo card topic-commit-confirmed recap"
Enter
Wait+Screen /====/
Sleep 2500ms
