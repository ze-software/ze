Type "ze-demo card topic-rpki lab"
Enter
Wait+Screen /====/
Sleep 3s
Type "ze cli -c 'show bgp rpki | status | yaml | no-more'"
Enter
Wait+Screen /running: false/
Sleep 1500ms
Type "ze cli -c 'show rib bgp | adj-rib-in | no-more'"
Enter
Wait+Screen /11\.43\.0\.0\/24/
Sleep 1500ms
Hide
Type "ze cli -c 'request log level bgp.rpki info'"
Enter
Wait+Screen /\$ /
Type "clear"
Enter
Show
Type "ze-demo card topic-rpki overview"
Enter
Wait+Screen /====/
Sleep 3s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-rpki cache
Type "load file absolute merge topics/rpki/1-cache.conf"
Enter
Wait+Screen /merged from \S*1-cache\.conf/
Type "show | compare"
Enter
Wait+Screen /\+ /
Sleep 5s
Card topic-rpki policy
Type "load file absolute merge topics/rpki/2-policy.conf"
Enter
Wait+Screen /merged from \S*2-policy\.conf/
Type "show | compare"
Enter
Wait+Screen /\+ /
Sleep 5s
Card topic-rpki attach
Type "load file absolute merge topics/rpki/3-attach.conf"
Enter
Wait+Screen /merged from \S*3-attach\.conf/
Type "show | compare"
Enter
Wait+Screen /bgp-rpki/
Sleep 5s
Type "commit now"
Enter
Wait+Screen /Session committed/
Type "exit"
Enter
Wait+Screen /operational\]/
Type "exit"
Enter
Wait+Screen /\$ /
Hide
Type "ze-demo run rpki await healthy"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
