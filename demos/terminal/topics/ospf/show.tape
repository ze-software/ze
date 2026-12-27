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
Type "ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'"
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
Type "ze-demo run showcase-lab control frr silence"
Enter
Hide
Type "ze-demo run ospf-adjacency await failed"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "ze cli -c 'show ospf neighbor | recursive | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show metrics label interface frr0 | limit name ze_ospf_bfd_session_down_total | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show ospf interface | recursive | no-more'"
Enter
Sleep 2s
Type "ze cli -c 'show rib ospf | no-more'"
Enter
Sleep 2s
Type "ze-demo card topic-ospf fix"
Enter
Sleep 3s
Type "ze-demo run showcase-lab control frr answer"
Enter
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
Type "ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'"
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
