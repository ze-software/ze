Compact Type "ze-demo card topic-irr lab"
Chaptered Card irr-filter contents
Chaptered Card irr-filter network
Chaptered Card irr-filter base
Chaptered Type "grep -A 15 'peer customer' demos/terminal/showcase-lab/ze.conf"
Enter
Compact Wait+Screen /====/
Compact Sleep 3s
Chaptered Wait+Screen /remote 65001/
Sleep 5s
Type "ze cli -c 'show bgp irr | yaml | no-more'"
Enter
Wait+Screen /entries: \[\]/
Sleep 1500ms
Compact Type "ze-demo card topic-irr overview"
Compact Enter
Compact Wait+Screen /====/
Compact Sleep 3s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Compact Card topic-irr server
Chaptered Card irr-filter server
Type "load file absolute merge topics/irr/1-server.conf"
Enter
Wait+Screen /merged from \S*1-server\.conf/
Type "show | compare"
Enter
Wait+Screen /refresh-interval 3600/
Sleep 5s
Compact Card topic-irr as-set
Chaptered Card irr-filter set
Type "load file absolute merge topics/irr/2-as-set.conf"
Enter
Wait+Screen /merged from \S*2-as-set\.conf/
Type "show | compare"
Enter
Wait+Screen /as-set AS-TEST/
Sleep 5s
Compact Card topic-irr import
Chaptered Card irr-filter filter
Type "load file absolute merge topics/irr/3-import.conf"
Enter
Wait+Screen /merged from \S*3-import\.conf/
Type "show | compare"
Enter
Compact Wait+Screen /bgp-filter-irr/
Compact Sleep 1500ms
Chaptered Wait+Screen /bgp-filter-irr/
Chaptered Sleep 6s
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
