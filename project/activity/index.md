# 8.6 million lines are ours. 2.2 million are Ze.

The rest of our work is there to test Ze, build it and explain it. More lines do not mean better: every line has to be read, tested and kept correct.

On **2 January 2027** the repository held **12,739,885** lines.

- Ze **2,155,269** The router itself: the code that runs on it. Inside: BGP 586,435; Command line and configuration 322,013; Interfaces, firewall and traffic 241,726; OSPF, IS-IS, MPLS and other routing 201,965; Broadband, tunnels and VPN 200,836; Web, API and monitoring 183,074; Plugin system and small plugins 143,716; Shared core 127,714; Services: DNS, DHCP, time, containers 56,732; Appliance and Linux kernel 46,256; Generated code 44,802
- Tests **4,647,877** Everything that proves the rest works, the tests of le and of the website included. Inside: Unit tests of Ze 3,079,666; Test programs and fixtures 510,157; Unit tests of le 435,893; Tests of the running program 410,559; Unit tests of the website program 121,872; Tests against other routers 89,730
- le **613,380** Our own tool. It runs the tests, checks the code and guides the AI agents. It is not in the router. Inside: Test runners 134,520; Labs with other routers 128,014; Code and design checks 102,635; Hooks and helpers for the AI agents 52,618; Documentation checks 48,762; RFC checks 48,657; Plans and commits 47,449; Builds and machines 42,095; Project settings 8,630
- Website **173,327** This site, and the program that builds it. Inside: Program that builds it 73,942; Data 32,994; Styles and scripts 24,890; Pages 19,146; News and update reports 17,667; Terminal demos 4,688
- Documentation **687,187** Guides, architecture, and our notes on each RFC. Inside: Records of RFC requirements and their tests 253,159; Architecture 187,520; User guides 119,839; RFC summaries 66,475; Notes for contributors, and research 60,194
- Plans **315,571** What we still want to build, what we learned, and the rules for AI agents. Inside: Plans still to do 248,221; Lessons and records 42,135; Rules for AI agents 25,215
- Code from others **3,431,449** Go modules and programs we keep a copy of, so that a build needs nothing from the Internet. Inside: Go modules 3,101,315; Copied programs and libraries 330,134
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
| Third-party other | 3,363 | 689,914 | 211 | 0 |
| Go tests | 16,030 | 3,692,927 | 37,562 | 3,310 |
| Go production | 11,903 | 3,081,747 | 18,708 | 1,948 |
| Functional tests | 7,301 | 493,794 | 4,154 | 0 |
| RFC corpus | 7,218 | 1,026,307 | 1,454 | 50 |
| Plans | 1,304 | 290,356 | 6,531 | 4,934 |
| Agent rules | 426 | 25,215 | 18 | 1 |
| Documentation | 782 | 365,860 | 2,399 | 1,430 |
| Website | 769 | 99,373 | 356 | 0 |
| Schemas | 317 | 55,146 | 83 | 0 |
| Other | 2,007 | 177,711 | 70 | 3 |
| All | 60,014 | 12,739,885 | 71,546 | 11,676 |

| Go | Go production | Go tests | Both together | Third-party Go |
| --- | --- | --- | --- | --- |
| Files | 11,903 | 16,030 | 27,933 | 8,594 |
| Code | 2,280,383 | 2,849,663 | 5,130,046 | 2,051,187 |
| Blank | 226,491 | 305,589 | 532,080 | 249,341 |
| Comments | 574,873 | 537,675 | 1,112,548 | 441,007 |
| Total | 3,081,747 | 3,692,927 | 6,774,674 | 2,741,535 |

On 2 January 2027, all Go files together held 9,516,209 lines. The third-party Go comes from 358 modules.

**24,554 commits** from 1 February 2026 to 2 January 2027, on 336 of the 336 days. The busiest was 10 October 2026, with 337.

**16,972,504 lines added**, and 8,055,709 removed. The difference is 8,916,795. The most in one day was 953,320, on 2 December 2026.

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
