// Design: website/AI.md -- the activity page's own stylesheet, recovered from the published page
// Related: activity.go renders the page these rules lay out.
package site

// activityStyle is the heatmap page's own stylesheet. It is inline because no
// shared rule in site.css lays out a calendar grid, a metric switch or a hover
// tooltip, and this is the one page that draws them.
//
// It is a raw string because it holds quotation marks and no backtick, so a
// reader comparing it against the page it ships to meets the same characters
// in both.
const activityStyle = `        <style>

        .activity-page {
            min-width: 0;
            display: grid;
            gap: clamp(0.8rem, 1.8vw, 1.2rem);
        }
        .activity-page .journey-hero { margin-bottom: 0; }
        .activity-widget {
            --activity-ink: var(--text);
            --activity-card: var(--panel);
            --activity-card-strong: var(--panel-strong);
            --activity-border: var(--line-strong);
            --activity-level-0: var(--line);
            --activity-level-1: #8fd5c4;
            --activity-level-2: #45b69e;
            --activity-level-3: #218872;
            --activity-level-4: #12614f;
            --activity-level-5: #083d32;
            display: grid;
            gap: 1rem;
        }
        :root[data-theme="dark"] .activity-widget {
            --activity-level-1: #237e6c;
            --activity-level-2: #2ca58d;
            --activity-level-3: #54c9ad;
            --activity-level-4: #8ae3c8;
            --activity-level-5: #baf5dd;
        }
        .activity-widget .stats {
            display: grid;
            grid-template-columns: repeat(4, minmax(0, 1fr)) minmax(11rem, auto);
            gap: 0.85rem;
            align-items: stretch;
        }
        .activity-widget .stat {
            position: relative;
            overflow: hidden;
            border: 1px solid var(--line);
            border-radius: 1.05rem;
            padding: 0.85rem;
            background: var(--activity-card);
            box-shadow: var(--clay);
        }
        .activity-widget .stat span {
            display: block;
            color: var(--muted);
            font-size: 0.78rem;
            font-weight: 800;
            letter-spacing: 0.02em;
            text-transform: uppercase;
        }
        .activity-widget .stat strong {
            display: block;
            margin-top: 0.22rem;
            color: var(--activity-ink);
            font-size: clamp(1.2rem, 2.1vw, 1.7rem);
            font-weight: 900;
            letter-spacing: -0.04em;
        }
        .activity-widget .stats .stat {
            container-type: inline-size;
            padding: 0.6rem 0.4rem;
        }
        .activity-widget .stats .stat strong {
            font-size: clamp(0.9rem, 22cqw, 1.7rem);
        }
        .activity-widget .metric-control {
            display: grid;
            justify-items: end;
            align-content: center;
            gap: 0.45rem;
            min-width: 0;
        }
        .activity-widget .metric-switch {
            display: inline-flex;
            flex-direction: column;
            gap: 0.3rem;
            padding: 0.32rem;
            border: 1px solid var(--line);
            border-radius: var(--radius-md);
            background: var(--activity-card-strong);
            box-shadow: var(--clay);
        }
        .activity-widget .metric-switch button {
            border: 0;
            border-radius: var(--radius-sm);
            padding: 0.45rem 0.7rem;
            color: var(--muted);
            background: transparent;
            font: inherit;
            font-size: 0.74rem;
            font-weight: 900;
            letter-spacing: 0.03em;
            text-transform: uppercase;
            cursor: pointer;
        }
        .activity-widget .metric-switch button[aria-pressed="true"],
        .activity-widget .activity-tabs button[aria-selected="true"] {
            color: var(--accent-solid-foreground);
            background: var(--blue);
        }
        .activity-widget .pill {
            width: fit-content;
            border: 1px solid var(--activity-border);
            border-radius: 999px;
            padding: 0.4rem 0.65rem;
            color: var(--muted);
            background: var(--activity-card);
            font-size: 0.74rem;
            font-weight: 800;
            white-space: nowrap;
        }
        .activity-widget .dashboard-grid,
        .activity-widget .left-stack {
            display: grid;
            gap: 1rem;
        }
        .activity-widget .panel {
            border: 1px solid var(--surface-edge);
            border-radius: var(--radius-xl);
            padding: var(--page-inset);
            background: var(--surface);
            box-shadow: var(--surface-shadow);
        }
        .activity-widget .chart-scroll {
            overflow-x: auto;
            padding: clamp(0.8rem, 1.4vw, 1rem);
            border: 1px solid var(--line);
            border-radius: 1.15rem;
            background: var(--activity-card);
            box-shadow: var(--clay);
        }
        .activity-widget .chart-scroll::-webkit-scrollbar {
            height: 0.7rem;
        }
        .activity-widget .chart-scroll::-webkit-scrollbar-track {
            background: rgba(0, 141, 211, 0.16);
            border-radius: 999px;
        }
        .activity-widget .chart-scroll::-webkit-scrollbar-thumb {
            background: rgba(0, 141, 211, 0.5);
            border-radius: 999px;
        }
        .activity-widget .chart {
            min-width: 735px;
        }
        .activity-widget .months {
            display: grid;
            grid-template-columns: repeat(53, 11px);
            gap: 2px;
            margin-left: 3rem;
            margin-bottom: 0.42rem;
            color: var(--muted);
            font-size: 0.72rem;
            font-weight: 800;
        }
        .activity-widget .month-label {
            min-height: 1rem;
        }
        .activity-widget .chart-body {
            display: flex;
            gap: 0.55rem;
        }
        .activity-widget .weekday-labels {
            display: grid;
            grid-template-rows: repeat(7, 11px);
            gap: 2px;
            width: 2.45rem;
            color: var(--muted);
            font-size: 0.66rem;
            font-weight: 800;
            line-height: 11px;
            text-align: right;
            text-transform: uppercase;
        }
        .activity-widget .activity-grid {
            display: grid;
            grid-auto-flow: column;
            grid-template-rows: repeat(7, 11px);
            grid-auto-columns: 11px;
            gap: 2px;
        }
        .activity-widget .day-cell {
            width: 11px;
            height: 11px;
            border: 1px solid var(--activity-border);
            border-radius: 3px;
            background: var(--activity-level-0);
            cursor: default;
            transition: transform 150ms ease, border-color 150ms ease, box-shadow 150ms ease;
        }
        .activity-widget .activity-grid .day-cell:hover,
        .activity-widget .activity-grid .day-cell:focus-visible {
            position: relative;
            z-index: 2;
            border-color: var(--text);
            outline: none;
            box-shadow: 0 0 0 2px var(--sky-glow), var(--clay);
            transform: scale(1.22);
        }
        .activity-widget .day-cell[data-level="1"] { background: var(--activity-level-1); }
        .activity-widget .day-cell[data-level="2"] { background: var(--activity-level-2); }
        .activity-widget .day-cell[data-level="3"] { background: var(--activity-level-3); }
        .activity-widget .day-cell[data-level="4"] { background: var(--activity-level-4); }
        .activity-widget .day-cell[data-level="5"] { background: var(--activity-level-5); }
        .activity-widget .day-cell.pre-repo {
            border-color: transparent;
            background: transparent;
            opacity: 0.28;
        }
        .activity-widget .day-cell.outside { opacity: 0.22; }
        .activity-widget .legend {
            display: flex;
            align-items: center;
            justify-content: flex-end;
            gap: 0.45rem;
            margin-top: 0.85rem;
            color: var(--muted);
            font-size: 0.78rem;
            font-weight: 800;
        }
        .activity-widget .legend .day-cell {
            display: inline-block;
            vertical-align: middle;
        }
        .activity-widget .panel h2,
        .activity-widget #activity-calendar > h2 {
            margin: 0 0 0.75rem;
            color: var(--activity-ink);
            font-size: 1.05rem;
            letter-spacing: -0.02em;
        }
        .activity-widget .go-panel h2::before {
            content: "";
            display: inline-block;
            width: 0.62rem;
            height: 0.62rem;
            margin-right: 0.45rem;
            border-radius: 999px;
            background: var(--sky-base);
            box-shadow: 0 0 0 0.28rem rgba(0, 141, 211, 0.16);
        }
        .activity-widget .go-breakdown {
            display: grid;
            grid-template-columns: repeat(4, minmax(0, 1fr));
            gap: 0.8rem;
        }
        .activity-widget .go-bucket {
            display: grid;
            align-content: start;
            gap: 0.45rem;
            border: 1px solid var(--activity-border);
            border-radius: 0.95rem;
            padding: 0.65rem;
            background: var(--activity-card);
        }
        .activity-widget .go-bucket h3 {
            margin: 0;
            color: var(--sky-deep);
            font-size: 0.78rem;
            font-weight: 900;
            letter-spacing: 0.08em;
            text-transform: uppercase;
        }
        .activity-widget .go-stats {
            display: grid;
            align-content: start;
            grid-template-columns: 1fr;
            gap: 0.22rem;
        }
        .activity-widget .go-panel .stat {
            display: flex;
            align-items: baseline;
            justify-content: space-between;
            gap: 0.7rem;
            min-height: 0;
            padding: 0.4rem 0.48rem 0.48rem;
            background: var(--activity-card);
            box-shadow: none;
        }
        .activity-widget .go-panel .stat strong {
            margin-top: 0;
            font-size: 0.86rem;
            letter-spacing: -0.02em;
        }
        .activity-widget .go-panel .stat span {
            font-size: 0.62rem;
            white-space: nowrap;
        }
        .activity-widget table {
            width: 100%;
            border-collapse: collapse;
        }
        .activity-widget table[hidden] { display: none; }
        .activity-widget th,
        .activity-widget td {
            padding: 0.52rem 0;
            border-bottom: 1px solid var(--activity-border);
            text-align: left;
            font-size: 0.83rem;
        }
        .activity-widget th {
            color: var(--muted);
            font-size: 0.68rem;
            font-weight: 900;
            text-transform: uppercase;
            letter-spacing: 0.1em;
        }
        .activity-widget td:last-child,
        .activity-widget th:last-child {
            color: var(--activity-ink);
            font-weight: 900;
            text-align: right;
        }
        .activity-tooltip {
            position: fixed;
            z-index: 50;
            min-width: 15rem;
            padding: 0.9rem 1rem;
            border: 1px solid rgba(255, 255, 255, 0.82);
            border-radius: 1rem;
            color: #fff;
            background: rgba(4, 24, 31, 0.94);
            box-shadow: var(--clay), 0 1.4rem 3rem -0.6rem rgba(35, 245, 156, 0.45);
            pointer-events: none;
            backdrop-filter: blur(12px);
        }
        .activity-tooltip[hidden] { display: none; }
        .tooltip-date {
            display: block;
            font-size: 1.05rem;
            font-weight: 900;
        }
        .tooltip-gap { height: 0.6rem; }
        .tooltip-value {
            display: block;
            color: rgba(255, 255, 255, 0.78);
            font-size: 0.92rem;
            line-height: 1.4;
        }
        @media (max-width: 980px) {
            .activity-widget .stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
            .activity-widget .metric-control {
                grid-column: 1 / -1;
                justify-items: start;
            }
            .activity-widget .go-breakdown { grid-template-columns: repeat(2, minmax(0, 1fr)); }
        }
        @media (max-width: 620px) {
            .activity-widget .stats,
            .activity-widget .go-breakdown { grid-template-columns: 1fr; }
            .activity-widget .metric-control { justify-items: stretch; }
            .activity-widget .metric-switch { width: fit-content; }
        }

        </style>
` + activityGrowthStyle
