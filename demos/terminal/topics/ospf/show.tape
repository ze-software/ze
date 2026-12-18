Hide
Type "ze-demo run ospf-adjacency await healthy"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "ze-demo card topic-ospf proof"
Enter
Sleep 3s
Type "ze cli -c 'show ospf neighbor | recursive | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show ospf interface | recursive | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show ospf database | limit type router | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show rib ospf | no-more'"
Enter
Sleep 2s
Type "ze-demo card topic-ospf failure"
Enter
Sleep 3s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-ospf mismatch
Type "load file absolute merge topics/ospf/3-mismatch.conf"
Enter
Wait+Screen /merged from \S*3-mismatch\.conf/
Sleep 1500ms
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
Type "exit"
Enter
Wait+Screen /\$ /
Hide
Type "ze-demo run ospf-adjacency await mismatch"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "ze cli -c 'show ospf neighbor | recursive | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show ospf interface | recursive | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show metrics label interface frr0 label reason hello-interval | limit name ze_ospf_packets_dropped_total | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show rib ospf | no-more'"
Enter
Sleep 2s
Type "ze-demo card topic-ospf fix"
Enter
Sleep 3s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-ospf recovery
Type "load file absolute merge topics/ospf/4-recovery.conf"
Enter
Wait+Screen /merged from \S*4-recovery\.conf/
Sleep 1500ms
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
Type "exit"
Enter
Wait+Screen /\$ /
Hide
Type "ze-demo run ospf-adjacency await healthy"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "ze cli -c 'show ospf neighbor | recursive | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show ospf database | limit type router | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show rib ospf | no-more'"
Enter
Sleep 2s
Type "cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid"
Enter
Sleep 1s
Type "ze-demo card topic-ospf recap"
Enter
Sleep 3s
