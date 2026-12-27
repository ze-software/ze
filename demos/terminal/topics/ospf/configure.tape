# Shared by the standalone topic and the continuous showcase.
Type "ze-demo card topic-ospf overview"
Enter
Sleep 3s
Hide
Type "ze-demo run ospf-adjacency await absent"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid"
Enter
Sleep 1s
Type "ze cli -c 'show ospf neighbor | no-more'"
Enter
Sleep 2s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-ospf area
Type "load file absolute merge topics/ospf/1-area.conf"
Enter
Wait+Screen /merged from \S*1-area\.conf/
Sleep 1500ms
Type "show | compare"
Enter
Wait+Screen /\+ /
Sleep 5s
Card topic-ospf interface
Type "load file absolute merge topics/ospf/2-interface.conf"
Enter
Wait+Screen /merged from \S*2-interface\.conf/
Sleep 1500ms
Type "show | compare"
Enter
Sleep 5s
Card topic-ospf bfd
Type "load file absolute merge topics/ospf/3-bfd.conf"
Enter
Wait+Screen /merged from \S*3-bfd\.conf/
Sleep 1500ms
Type "show | compare"
Enter
Sleep 5s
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
