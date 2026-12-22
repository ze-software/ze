# Feature catalogue and operator guides

On 21 December 2026 Thomas asked for a quick presentation of Ze's features
and instructions for using and configuring each one. He approved the
approach within the six existing menus and then the rollout from MCP,
the SSH AI assistant and BFD to the rest of the catalogue.

The catalogue under Evaluate introduces capabilities. Docs leads to the
operator guides. Reference links to the implementation scope and evidence.
The homepage presents the development version. Each release keeps its
catalogue and guides together. Project activity remains global.

## How to read the inventory

The [inventory](../audits/website-feature-guides-2026-12-21.csv) records
the mapping on 21 December 2026. Its date covers the mapping review.
The individual declarations carry their own review dates and evidence.

Each row identifies a declaration in `features/*.md`. Name, subsystem,
scope, level and declared documentation come from that file. Audience
is an editorial classification. Card IDs, titles, destination types and
links follow the order in `website/data/features.json`. A semicolon
separates multiple entries. Related links collect the distinct tasks
on those cards. Every route includes its public path from the site root.

The 129 operator declarations map to 82 cards across 60 guides. A card can
cover several declarations. A guide can cover several distinct tasks.
For example, configuring DHCP and assigning interface addresses each
have a direct link to their section of the configuration guide.
Two more cards lead to project activity and testing evidence. For each
remaining declaration the inventory records why it has no card.

The site uses the live catalogue, task dictionary and declarations.
The CSV preserves a dated snapshot for review. Coverage means that a
reader has a route to the relevant instructions. A link alone cannot
establish that every configuration example works or that the feature
meets all its release criteria.
