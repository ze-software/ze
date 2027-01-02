# 8.5 million lines are ours. 2.1 million are Ze.

The rest of our work is there to test Ze, build it and explain it. More lines do not mean better: every line has to be read, tested and kept correct.

On **1 January 2027** the repository held **12,646,204** lines.

- Ze **2,133,813** The router itself: the code that runs on it. Inside: BGP 583,563; Command line and configuration 318,154; Interfaces, firewall and traffic 237,970; OSPF, IS-IS, MPLS and other routing 199,849; Broadband, tunnels and VPN 195,750; Web, API and monitoring 182,574; Plugin system and small plugins 142,328; Shared core 126,238; Services: DNS, DHCP, time, containers 56,727; Appliance and Linux kernel 46,256; Generated code 44,404
- Tests **4,589,271** Everything that proves the rest works, the tests of le and of the website included. Inside: Unit tests of Ze 3,032,914; Test programs and fixtures 506,419; Unit tests of le 433,929; Tests of the running program 404,753; Unit tests of the website program 121,869; Tests against other routers 89,387
- le **610,860** Our own tool. It runs the tests, checks the code and guides the AI agents. It is not in the router. Inside: Test runners 132,971; Labs with other routers 127,154; Code and design checks 102,538; Hooks and helpers for the AI agents 52,618; Documentation checks 48,753; RFC checks 48,657; Plans and commits 47,449; Builds and machines 42,090; Project settings 8,630
- Website **172,761** This site, and the program that builds it. Inside: Program that builds it 73,910; Data 32,992; Styles and scripts 24,890; Pages 19,136; News and update reports 17,145; Terminal demos 4,688
- Documentation **684,956** Guides, architecture, and our notes on each RFC. Inside: Records of RFC requirements and their tests 251,660; Architecture 188,191; User guides 118,594; RFC summaries 66,472; Notes for contributors, and research 60,039
- Plans **307,480** What we still want to build, what we learned, and the rules for AI agents. Inside: Plans still to do 240,481; Lessons and records 41,808; Rules for AI agents 25,191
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
| Go tests | 15,837 | 3,642,966 | 37,112 | 348 |
| Go production | 11,813 | 3,055,440 | 32,367 | 1,177 |
| Functional tests | 7,249 | 487,645 | 1,214 | 18 |
| RFC corpus | 7,210 | 1,024,805 | 255 | 77 |
| Plans | 1,263 | 282,289 | 8,338 | 9,248 |
| Agent rules | 426 | 25,191 | 90 | 0 |
| Documentation | 783 | 365,131 | 4,055 | 4 |
| Website | 759 | 98,839 | 326 | 0 |
| Schemas | 317 | 55,018 | 34 | 0 |
| Other | 2,004 | 177,642 | 4,641 | 169 |
| All | 59,616 | 12,646,204 | 88,432 | 11,041 |

| Go | Go production | Go tests | Both together | Third-party Go |
| --- | --- | --- | --- | --- |
| Files | 11,813 | 15,837 | 27,650 | 8,594 |
| Code | 2,260,862 | 2,810,292 | 5,071,154 | 2,051,187 |
| Blank | 224,735 | 302,033 | 526,768 | 249,341 |
| Comments | 569,843 | 530,641 | 1,100,484 | 441,007 |
| Total | 3,055,440 | 3,642,966 | 6,698,406 | 2,741,535 |

On 1 January 2027, all Go files together held 9,439,941 lines. The third-party Go comes from 358 modules.

**24,465 commits** from 1 February 2026 to 2 January 2027, on 336 of the 336 days. The busiest was 10 October 2026, with 337.

**16,949,299 lines added**, and 8,041,807 removed. The difference is 8,907,492. The most in one day was 953,320, on 2 December 2026.

 Choose a day

**How we count**

- Everything comes from Git. The sizes go up to 1 January 2027, and the calendar counts from 1 February 2026 to 2 January 2027. Lines include comments and blank lines. Pictures and other binary files count as files with no lines.
- A day is a UTC day, by the author's date. The size of a day is measured at its last commit. Days with no commit: 24 December 2025. Days with commits but no size of their own: 23 July 2026. Their lines show on the next recorded day.
- On every recorded day, the parts add up to the same total as the types of file. Symbolic links are not files, so the sizes leave them out.
- All tests are in Tests, wherever they are. le is without its tests and without the website program. A file that a program writes, such as code made from page templates, counts like any other.
- Code from others is what we keep in vendor/, third_party/, website/assets/vendor/, gokrazy/tools/vendor/. The last of these held a second copy of some Go modules from April to June 2026, and is gone.
- The website was on a branch of its own before August 2026. That branch is not counted here, so the site looks younger than it is.
- In the calendar, a renamed file counts as removed under its old name and added under the new one. On 2 December 2026 the RFC texts moved to another folder, which is why that day looks so large. A merge counts as one commit, without lines. A change to a binary file, or one that turns a file between text and binary, counts no lines.
- The lines of the calendar leave out the code from others. The dashed line under the calendar includes it.

 [ChangesWhat the commits did](https://ze-software.net/project/changes/)[MilestonesThe main results](https://ze-software.net/project/milestones/)[RoadmapWhat comes next](https://ze-software.net/project/roadmap/)[QualityHow changes are tested](https://ze-software.net/release/master/quality/)[DependenciesThe code from others](https://ze-software.net/release/master/reference/dependencies/)
