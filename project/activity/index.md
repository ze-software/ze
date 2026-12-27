# 7.7 million lines are ours. 1.9 million are Ze.

The rest of our work is there to test Ze, build it and explain it. More lines do not mean better: every line has to be read, tested and kept correct.

On **26 December 2026** the repository held **11,850,659** lines.

- Ze **1,877,344** The router itself: the code that runs on it. Inside: BGP 523,019; Command line and configuration 271,238; Interfaces, firewall and traffic 203,925; Broadband, tunnels and VPN 178,641; OSPF, IS-IS, MPLS and other routing 177,946; Plugin system and small plugins 145,274; Web, API and monitoring 125,543; Shared core 114,083; Services: DNS, DHCP, time, containers 54,316; Appliance and Linux kernel 43,764; Generated code 39,595
- Tests **4,163,165** Everything that proves the rest works, the tests of le and of the website included. Inside: Unit tests of Ze 2,726,421; Test programs and fixtures 459,019; Unit tests of le 408,981; Tests of the running program 362,965; Unit tests of the website program 120,179; Tests against other routers 85,600
- le **551,624** Our own tool. It runs the tests, checks the code and guides the AI agents. It is not in the router. Inside: Labs with other routers 117,603; Test runners 102,407; Code and design checks 92,055; Hooks and helpers for the AI agents 51,988; Documentation checks 51,336; RFC checks 47,207; Plans and commits 46,043; Builds and machines 34,464; Project settings 8,521
- Website **156,988** This site, and the program that builds it. Inside: Program that builds it 70,054; Data 29,099; Styles and scripts 24,063; Pages 14,902; News and update reports 14,154; Terminal demos 4,716
- Documentation **649,435** Guides, architecture, and our notes on each RFC. Inside: Records of RFC requirements and their tests 247,689; Architecture 173,628; User guides 110,780; RFC summaries 66,434; Notes for contributors, and research 50,904
- Plans **315,432** What we still want to build, what we learned, and the rules for AI agents. Inside: Plans still to do 249,961; Lessons and records 40,517; Rules for AI agents 24,954
- Code from others **3,420,846** Go modules and programs we keep a copy of, so that a build needs nothing from the Internet. Inside: Go modules 3,093,845; Copied programs and libraries 327,001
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
| Third-party Go | 8,580 | 2,733,672 | 0 | 0 |
| Third-party other | 3,357 | 687,174 | 0 | 0 |
| Go tests | 14,671 | 3,303,739 | 17,687 | 2,575 |
| Go production | 10,904 | 2,707,087 | 14,282 | 1,458 |
| Functional tests | 6,833 | 442,079 | 292 | 0 |
| RFC corpus | 7,185 | 1,020,796 | 0 | 0 |
| Plans | 1,278 | 290,478 | 596 | 4,941 |
| Agent rules | 425 | 24,954 | 90 | 0 |
| Documentation | 744 | 333,619 | 1,076 | 41 |
| Website | 623 | 86,922 | 696 | 0 |
| Schemas | 309 | 52,493 | 10 | 50 |
| Other | 1,977 | 167,646 | 77 | 6 |
| All | 56,886 | 11,850,659 | 34,806 | 9,071 |

| Go | Go production | Go tests | Both together | Third-party Go |
| --- | --- | --- | --- | --- |
| Files | 10,904 | 14,671 | 25,575 | 8,580 |
| Code | 1,973,578 | 2,536,137 | 4,509,715 | 2,044,241 |
| Blank | 200,130 | 273,526 | 473,656 | 248,753 |
| Comments | 533,379 | 494,076 | 1,027,455 | 440,678 |
| Total | 2,707,087 | 3,303,739 | 6,010,826 | 2,733,672 |

On 26 December 2026, all Go files together held 8,744,498 lines. The third-party Go comes from 358 modules.

**23,168 commits** from 1 January 2026 to 27 December 2026, on 361 of the 361 days. The busiest was 10 October 2026, with 337.

**17,027,270 lines added**, and 8,645,315 removed. The difference is 8,381,955. The most in one day was 953,320, on 2 December 2026.

 Choose a day

**How we count**

- Everything comes from Git. The sizes go up to 26 December 2026, and the calendar counts from 1 January 2026 to 27 December 2026. Lines include comments and blank lines. Pictures and other binary files count as files with no lines.
- A day is a UTC day, by the author's date. The size of a day is measured at its last commit. Days with no commit: 24 December 2025. Days with commits but no size of their own: 23 July 2026. Their lines show on the next recorded day.
- On every recorded day, the parts add up to the same total as the types of file. Symbolic links are not files, so the sizes leave them out.
- All tests are in Tests, wherever they are. le is without its tests and without the website program. A file that a program writes, such as code made from page templates, counts like any other.
- Code from others is what we keep in vendor/, third_party/, website/assets/vendor/. From April to June 2026 the gokrazy folder also held copies of Go modules. They count as Ze, so Ze looks larger in those months than it was.
- The website was on a branch of its own before August 2026. That branch is not counted here, so the site looks younger than it is.
- In the calendar, a renamed file counts as removed under its old name and added under the new one. On 2 December 2026 the RFC texts moved to another folder, which is why that day looks so large. A merge counts as one commit, without lines. A change to a binary file, or one that turns a file between text and binary, counts no lines.
- The lines of the calendar leave out the code from others. The dashed line under the calendar includes it.

 [ChangesWhat the commits did](https://ze-software.net/project/changes/)[MilestonesThe main results](https://ze-software.net/project/milestones/)[RoadmapWhat comes next](https://ze-software.net/project/roadmap/)[QualityHow changes are tested](https://ze-software.net/release/master/quality/)[DependenciesThe code from others](https://ze-software.net/release/master/reference/dependencies/)
