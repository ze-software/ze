# 8.6 million lines are ours. 2.2 million are Ze.

The rest of our work is there to test Ze, build it and explain it. More lines do not mean better: every line has to be read, tested and kept correct.

On **2 January 2027** the repository held **12,731,038** lines.

- Ze **2,152,820** The router itself: the code that runs on it. Inside: BGP 586,377; Command line and configuration 321,769; Interfaces, firewall and traffic 240,964; OSPF, IS-IS, MPLS and other routing 201,940; Broadband, tunnels and VPN 200,620; Web, API and monitoring 182,617; Plugin system and small plugins 143,519; Shared core 127,622; Services: DNS, DHCP, time, containers 56,732; Appliance and Linux kernel 46,256; Generated code 44,404
- Tests **4,639,301** Everything that proves the rest works, the tests of le and of the website included. Inside: Unit tests of Ze 3,072,390; Test programs and fixtures 508,963; Unit tests of le 435,864; Tests of the running program 410,495; Unit tests of the website program 121,872; Tests against other routers 89,717
- le **613,304** Our own tool. It runs the tests, checks the code and guides the AI agents. It is not in the router. Inside: Test runners 134,518; Labs with other routers 127,952; Code and design checks 102,632; Hooks and helpers for the AI agents 52,618; Documentation checks 48,753; RFC checks 48,657; Plans and commits 47,449; Builds and machines 42,095; Project settings 8,630
- Website **173,214** This site, and the program that builds it. Inside: Program that builds it 73,942; Data 32,994; Styles and scripts 24,890; Pages 19,146; News and update reports 17,554; Terminal demos 4,688
- Documentation **686,981** Guides, architecture, and our notes on each RFC. Inside: Records of RFC requirements and their tests 253,122; Architecture 187,376; User guides 119,815; RFC summaries 66,475; Notes for contributors, and research 60,193
- Plans **318,355** What we still want to build, what we learned, and the rules for AI agents. Inside: Plans still to do 251,103; Lessons and records 42,037; Rules for AI agents 25,215
- Code from others **3,431,238** Go modules and programs we keep a copy of, so that a build needs nothing from the Internet. Inside: Go modules 3,101,315; Copied programs and libraries 329,923
- RFC texts **715,825** The standards themselves, as published. We read them; we did not write them. Inside: RFC texts 525,873; Drafts, guidance and other standards 189,952

## One year, part by part

 Choose a day

| Part | Lines | Added | Removed |
| --- | --- | --- | --- |

Select a row to hide it or show it.

**The same day, by type of file**

This is how the size record of the site counts. It puts le and the website program together with Ze, under Go production, and it counts our notes on the RFCs together with the RFC texts. Gained and lost say how much each file grew or shrank. Added and removed, above, also count the lines that were rewritten, so they are larger. The difference between the two is the same.

| Type of file | Files | Lines | Gained | Lost |
| --- | --- | --- | --- | --- |
| Third-party Go | 8,594 | 2,741,535 | 0 | 0 |
| Third-party other | 3,361 | 689,703 | 0 | 0 |
| Go tests | 16,018 | 3,685,237 | 29,871 | 3,309 |
| Go production | 11,898 | 3,078,548 | 15,461 | 1,900 |
| Functional tests | 7,300 | 493,717 | 4,077 | 0 |
| RFC corpus | 7,218 | 1,026,270 | 1,417 | 50 |
| Plans | 1,300 | 293,140 | 7,529 | 3,148 |
| Agent rules | 426 | 25,215 | 18 | 1 |
| Documentation | 782 | 365,691 | 2,228 | 1,428 |
| Website | 766 | 99,260 | 243 | 0 |
| Schemas | 317 | 55,076 | 13 | 0 |
| Other | 2,004 | 177,646 | 5 | 3 |
| All | 59,984 | 12,731,038 | 60,862 | 9,839 |

| Go | Go production | Go tests | Both together | Third-party Go |
| --- | --- | --- | --- | --- |
| Files | 11,898 | 16,018 | 27,916 | 8,594 |
| Code | 2,277,590 | 2,843,223 | 5,120,813 | 2,051,187 |
| Blank | 226,308 | 304,933 | 531,241 | 249,341 |
| Comments | 574,650 | 537,081 | 1,111,731 | 441,007 |
| Total | 3,078,548 | 3,685,237 | 6,763,785 | 2,741,535 |

On 2 January 2027, all Go files together held 9,505,320 lines. The third-party Go comes from 358 modules.

**24,515 commits** from 1 February 2026 to 2 January 2027, on 336 of the 336 days. The busiest was 10 October 2026, with 337.

**16,960,899 lines added**, and 8,051,055 removed. The difference is 8,909,844. The most in one day was 953,320, on 2 December 2026.

 Choose a day

**How we count**

- Everything comes from Git. The sizes go up to 2 January 2027, and the calendar counts from 1 February 2026 to 2 January 2027. Lines include comments and blank lines. Pictures and other binary files count as files with no lines.
- A day is a UTC day, by the author's date. The size of a day is measured at its last commit. Days with no commit: 24 December 2025. Days with commits but no size of their own: 23 July 2026. Their lines show on the next recorded day.
- On every recorded day, the parts add up to the same total as the types of file. Symbolic links are not files, so the sizes leave them out.
- All tests are in Tests, wherever they are. le is without its tests and without the website program. A file that a program writes, such as code made from page templates, counts like any other.
- Code from others is what we keep in vendor/, third_party/, website/assets/vendor/, gokrazy/tools/vendor/. The last of these held a second copy of some Go modules from April to June 2026, and is gone.
- The website was on a branch of its own before August 2026. That branch is not counted here, so the site looks younger than it is.
- In the calendar, a renamed file counts as removed under its old name and added under the new one. On 2 December 2026 the RFC texts moved to another folder, which is why that day looks so large. A merge counts as one commit, without lines. A change to a binary file, or one that turns a file between text and binary, counts no lines.
- The lines of the calendar leave out the code from others. The dashed line under the calendar includes it.

 [ChangesWhat the commits did](https://ze-software.net/project/changes/)[MilestonesThe main results](https://ze-software.net/project/milestones/)[RoadmapWhat comes next](https://ze-software.net/project/roadmap/)[QualityHow changes are tested](https://ze-software.net/release/master/quality/)[DependenciesThe code from others](https://ze-software.net/release/master/reference/dependencies/)
