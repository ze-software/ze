# 8.4 million lines are ours. 2.1 million are Ze.

The rest of our work is there to test Ze, build it and explain it. More lines do not mean better: every line has to be read, tested and kept correct.

On **31 December 2026** the repository held **12,564,073** lines.

- Ze **2,110,301** The router itself: the code that runs on it. Inside: BGP 580,527; Command line and configuration 316,928; Interfaces, firewall and traffic 233,882; OSPF, IS-IS, MPLS and other routing 197,213; Broadband, tunnels and VPN 191,620; Web, API and monitoring 178,806; Plugin system and small plugins 141,841; Shared core 123,147; Services: DNS, DHCP, time, containers 56,553; Appliance and Linux kernel 46,256; Generated code 43,528
- Tests **4,545,629** Everything that proves the rest works, the tests of le and of the website included. Inside: Unit tests of Ze 2,998,090; Test programs and fixtures 501,883; Unit tests of le 431,084; Tests of the running program 403,769; Unit tests of the website program 121,824; Tests against other routers 88,979
- le **600,692** Our own tool. It runs the tests, checks the code and guides the AI agents. It is not in the router. Inside: Labs with other routers 126,812; Test runners 126,592; Code and design checks 96,370; Hooks and helpers for the AI agents 52,605; Documentation checks 51,349; RFC checks 48,657; Plans and commits 47,449; Builds and machines 42,235; Project settings 8,623
- Website **172,421** This site, and the program that builds it. Inside: Program that builds it 73,899; Data 32,991; Styles and scripts 24,890; Pages 19,124; News and update reports 16,829; Terminal demos 4,688
- Documentation **680,239** Guides, architecture, and our notes on each RFC. Inside: Records of RFC requirements and their tests 251,482; Architecture 186,083; User guides 117,028; RFC summaries 66,472; Notes for contributors, and research 59,174
- Plans **307,728** What we still want to build, what we learned, and the rules for AI agents. Inside: Plans still to do 241,270; Lessons and records 41,357; Rules for AI agents 25,101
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
| Third-party Go | 8,594 | 2,741,535 | 433 | 0 |
| Third-party other | 3,361 | 689,703 | 525 | 0 |
| Go tests | 15,670 | 3,604,867 | 37,732 | 3,007 |
| Go production | 11,703 | 3,022,337 | 48,742 | 4,111 |
| Functional tests | 7,225 | 486,253 | 10,064 | 49 |
| RFC corpus | 7,210 | 1,024,627 | 434 | 12 |
| Plans | 1,255 | 282,627 | 18,151 | 13,944 |
| Agent rules | 425 | 25,101 | 45 | 0 |
| Documentation | 780 | 360,592 | 3,007 | 51 |
| Website | 751 | 98,510 | 1,232 | 5 |
| Schemas | 317 | 54,937 | 204 | 11 |
| Other | 1,995 | 172,984 | 2,620 | 1,075 |
| All | 59,286 | 12,564,073 | 123,189 | 22,265 |

| Go | Go production | Go tests | Both together | Third-party Go |
| --- | --- | --- | --- | --- |
| Files | 11,703 | 15,670 | 27,373 | 8,594 |
| Code | 2,236,216 | 2,779,673 | 5,015,889 | 2,051,187 |
| Blank | 222,150 | 299,076 | 521,226 | 249,341 |
| Comments | 563,971 | 526,118 | 1,090,089 | 441,007 |
| Total | 3,022,337 | 3,604,867 | 6,627,204 | 2,741,535 |

On 31 December 2026, all Go files together held 9,368,739 lines. The third-party Go comes from 358 modules.

**24,565 commits** from 1 January 2026 to 31 December 2026, on 365 of the 365 days. The busiest was 10 October 2026, with 337.

**17,531,049 lines added**, and 8,593,918 removed. The difference is 8,937,131. The most in one day was 953,320, on 2 December 2026.

 Choose a day

**How we count**

- Everything comes from Git. The sizes go up to 31 December 2026, and the calendar counts from 1 January 2026 to 31 December 2026. Lines include comments and blank lines. Pictures and other binary files count as files with no lines.
- A day is a UTC day, by the author's date. The size of a day is measured at its last commit. Days with no commit: 24 December 2025. Days with commits but no size of their own: 23 July 2026. Their lines show on the next recorded day.
- On every recorded day, the parts add up to the same total as the types of file. Symbolic links are not files, so the sizes leave them out.
- All tests are in Tests, wherever they are. le is without its tests and without the website program. A file that a program writes, such as code made from page templates, counts like any other.
- Code from others is what we keep in vendor/, third_party/, website/assets/vendor/, gokrazy/tools/vendor/. The last of these held a second copy of some Go modules from April to June 2026, and is gone.
- The website was on a branch of its own before August 2026. That branch is not counted here, so the site looks younger than it is.
- In the calendar, a renamed file counts as removed under its old name and added under the new one. On 2 December 2026 the RFC texts moved to another folder, which is why that day looks so large. A merge counts as one commit, without lines. A change to a binary file, or one that turns a file between text and binary, counts no lines.
- The lines of the calendar leave out the code from others. The dashed line under the calendar includes it.

 [ChangesWhat the commits did](https://ze-software.net/project/changes/)[MilestonesThe main results](https://ze-software.net/project/milestones/)[RoadmapWhat comes next](https://ze-software.net/project/roadmap/)[QualityHow changes are tested](https://ze-software.net/release/master/quality/)[DependenciesThe code from others](https://ze-software.net/release/master/reference/dependencies/)
