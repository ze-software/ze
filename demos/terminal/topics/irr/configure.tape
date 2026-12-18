Type "ze-demo card topic-irr lab"
Enter
Wait+Screen /====/
Sleep 3s
Type "ze cli -c 'show bgp irr | yaml | no-more'"
Enter
Wait+Screen /entries: \[\]/
Sleep 1500ms
Type "ze-demo card topic-irr overview"
Enter
Wait+Screen /====/
Sleep 3s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-irr server
Type "load file absolute merge topics/irr/1-server.conf"
Enter
Wait+Screen /merged from \S*1-server\.conf/
Card topic-irr as-set
Type "load file absolute merge topics/irr/2-as-set.conf"
Enter
Wait+Screen /merged from \S*2-as-set\.conf/
Card topic-irr import
Type "load file absolute merge topics/irr/3-import.conf"
Enter
Wait+Screen /merged from \S*3-import\.conf/
Type "show | compare"
Enter
Wait+Screen /AS-TEST/
Sleep 1500ms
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
Type "ze-demo run showcase-lab control customer reannounce"
Enter
Wait+Screen /Customer routes announced/
Type "ze-demo run irr-filter await healthy"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
