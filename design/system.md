# NRCC design system (synced)

Synced from `frontend/src/index.css`, `frontend/tailwind.config.js`, `frontend/DESIGN.md`.
Note: `frontend/DESIGN.md` front matter still lists an older blue "IEC drawing" palette and Overpass font; the shipped tokens in `frontend/src/index.css` (teal, corporateDark / corporateLight) are what this file records.

## Colors — corporateDark (default)

Source: `frontend/src/index.css` `[data-theme="corporateDark"]`

| Token | Value | Usage |
| --- | --- | --- |
| `--ds-bg-base` | `#07090b` | Page background |
| `--ds-bg-void` | `#0a0c0f` | Deep background |
| `--ds-bg-surface` | `#121519` | Cards, header controls |
| `--ds-bg-elevated` | `#191d22` | Raised panels, hover fills |
| `--ds-border-subtle` | `#23272d` | Hairlines, dividers |
| `--ds-border-default` | `#2a2f36` | Card borders |
| `--ds-border-strong` | `#5f6670` | Control borders |
| `--ds-text-primary` | `#e7e9ec` | Body, headings |
| `--ds-text-secondary` | `#c2c7ce` | Secondary text |
| `--ds-text-muted` | `#8a929d` | Metadata |
| `--ds-accent-primary` | `#2dd4bf` | Primary action, selection |
| `--ds-accent-dim` | `#0f3a36` | Selected/tinted fill |
| `--ds-on-tint-primary` | `#5eead4` | Accent text on tint |
| `--ds-success` | `#34d399` | Success state |
| `--ds-warning` | `#fbbf24` | Warning state |
| `--ds-danger` | `#f87171` | Error state |
| `--ds-info` | `#38bdf8` | Info state |
| `--ds-on-tint-info` | `#7dd3fc` | Info text |
| `--ds-on-tint-error` | `#fca5a5` | Error text |
| `--ds-rail-bg` | `#07090b` | Sidebar rail |
| `--ds-rail-text-muted` | `#a3aab4` | Rail secondary text |
| `--ds-rail-selected` | `#14272a` | Rail selected item |
| `--ds-rail-hairline` | `#1b1f24` | Rail dividers |
| `--color-primary-content` | `#042f2b` | Text on primary fill |

## Colors — corporateLight

Source: `frontend/src/index.css` `[data-theme="corporateLight"]`

| Token | Value | Usage |
| --- | --- | --- |
| `--ds-bg-base` | `#eceef2` | Page background |
| `--ds-bg-surface` | `#ffffff` | Cards |
| `--ds-border-default` | `#e3e6eb` | Card borders |
| `--ds-border-strong` | `#7a8494` | Control borders |
| `--ds-text-primary` | `#0f1729` | Body |
| `--ds-text-secondary` | `#344054` | Secondary |
| `--ds-text-muted` | `#5f6b7c` | Metadata |
| `--ds-accent-primary` | `#0f766e` | Primary |
| `--ds-accent-dim` | `#ccfbf1` | Tinted fill |
| `--ds-warning` | `#92400e` | Warning |
| `--ds-success` | `#047857` | Success |

## Typography

Source: `frontend/tailwind.config.js` `fontFamily`

| Token | Value |
| --- | --- |
| `sans` | `Inter Variable, system-ui, sans-serif` |
| `mono` | `JetBrains Mono Variable, ui-monospace, monospace` |

Scale in use (Tailwind): page title `text-xl` bold, section heading `text-sm` semibold, body `text-sm`, metadata `text-xs`, designators mono `text-xs` semibold uppercase.

## Spacing

Source: `frontend/tailwind.config.js` `spacing`

| Token | Value |
| --- | --- |
| `ds-density-compact` | `0.25rem` |
| `ds-density-comfortable` | `0.5rem` |
| `ds-density-spacious` | `0.75rem` |

## Radius

Source: `frontend/src/index.css`

| Token | Value |
| --- | --- |
| `--radius-selector` | `6px` |
| `--radius-field` | `8px` |
| `--radius-box` | `14px` |

## Shadows

Source: `frontend/src/index.css`, `frontend/tailwind.config.js`

| Token | Value |
| --- | --- |
| `--ds-shadow-raised` (dark) | `0 1px 0 rgb(255 255 255 / 0.03) inset, 0 1px 2px rgb(0 0 0 / 0.4)` |
| `--ds-shadow-raised` (light) | `0 1px 2px rgb(15 23 42 / 0.05), 0 1px 1px rgb(15 23 42 / 0.03)` |
| `ds-focus-ring` | `0 0 0 2px var(--ds-bg-base), 0 0 0 4px var(--ds-accent-primary)` |

## Motion

Source: `frontend/src/index.css` `:root`

| Token | Value |
| --- | --- |
| `--motion-ease` | `cubic-bezier(0.16, 1, 0.3, 1)` |
| `--motion-state` | `150ms` |
| `--motion-overlay` | `180ms` |

Reduced motion: state transitions only; no decorative animation.

## Components

Source: `frontend/DESIGN.md`, component code

- Buttons: `action-btn-primary` (accent fill, `--color-primary-content` text), `action-btn-secondary` (surface + strong border). Height 36–44px, radius field.
- Cards: surface fill, default border, radius box, raised shadow; used on the overview dashboard.
- Tabs: WAI-ARIA tablist, underline on selected tab in accent.
- Header chips: 44px high, surface fill, accent border for "update available".
- Lock banner: left 2px strong-border rule, no box.
- Change Circuit (signature): sticky right column from xl, lists gates (diff, validation, review, apply).
