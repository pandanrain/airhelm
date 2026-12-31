# Airhelm Design System (`DESIGN.md`)

> Single source of truth for Airhelm's visual language across Web (mobile + desktop) and Desktop WebView.
> Any AI coding agent or contributor modifying `web/src/**` should follow these tokens and guardrails.

## 1. Aesthetic Direction

**OpenAI Codex-First Console × Native Mobile Ergonomics**
- **Skeleton (OpenAI Codex)**: Clean, airy neutral surfaces (`#ffffff` / `#f7f7f8`), crisp `1px` hairline borders, high-legibility `#18181b` typography, and **Codex blue (`#2563eb`)** as the unified primary accent for user message bubbles and primary interactive actions. Semantic color is reserved strictly for live state (online, running, warning, danger).
- **Mobile Touch & Airiness (iOS Native)**: Translucent blurred top bars, generous tap targets, single-row auto-expanding chat composer, safe-area inset awareness, and zero horizontal overflow on 320px–430px viewports.
- **Anti-Slop Rule**: No competing brand blues/purples on the same screen, no heavy black user bubbles or dark-mode grayed-out user bubbles, no decorative colored glows (`box-shadow` halos), no `border-left` accent bars on rounded cards, and no sub-11px functional text.

## 2. Color Tokens (`web/src/style.css`)

### Neutral Surfaces & Text
| Token | Light Mode | Dark Mode | Role |
| --- | --- | --- | --- |
| `--agent-canvas` | `#f7f7f8` | `#0c0e12` | Page canvas background |
| `--agent-surface` | `#ffffff` | `#14171f` | Cards, headers, sheets, inputs |
| `--agent-soft` | `#f1f2f4` | `#1c202b` | Subtle controls, segmented tracks, pills |
| `--agent-hover` | `#e8eaed` | `#252a38` | Hover fill for neutral surfaces |
| `--agent-border` | `#e4e4e7` | `#262b38` | Default 1px hairline border |
| `--agent-border-strong` | `#d4d4d8` | `#373e50` | Inputs, elevated borders, hover dividers |
| `--agent-text` | `#18181b` | `#f4f4f5` | Primary headings & body text |
| `--agent-text-secondary` | `#3f3f46` | `#d4d4d8` | Secondary labels & UI copy |
| `--agent-text-muted` | `#71717a` | `#a1a1aa` | Metadata, timestamps, subtitles |
| `--agent-text-quiet` | `#a1a1aa` | `#71717a` | Placeholders, subtle icons |

### Primary Action & Interactive Accent (Codex Blue)
- **Primary CTA & User Bubbles** (`--agent-cta-bg` / `--theme-primary`):
  - Light & Dark: `#2563eb` (hover `#1d4ed8`, active `#1e40af`) with `#ffffff` text (5.17:1 WCAG AA contrast in both modes).
  - Use consistently for user-typed message bubbles, Send buttons, primary create/save/approve/members buttons, links, focus rings, `@mention` badges, and active indicators. Never mix purple `#4f46e5` and blue `#2563eb` on the same surface.
- **Soft Accent Tints**:
  - Light: tint `#eff6ff`, border `#bfdbfe`, text `#1d4ed8`
  - Dark: tint `rgba(59, 130, 246, 0.16)`, border `rgba(59, 130, 246, 0.35)`, text `#93c5fd`

### Semantic Status (State Only)
- **Online / Success**: `#10b981` (text `#059669` light / `#88dfa9` dark)
- **Running / Info**: `#2563eb` (text `#1d4ed8` light / `#a5c7ff` dark)
- **Warning / Approval**: `#f59e0b` (text `#b45309` light / `#f7cd8a` dark)
- **Danger / Failed**: `#ef4444` (text `#dc2626` light / `#ffaaa9` dark)

## 3. Typography & Legibility Floors

- **UI Font**: `-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'Segoe UI', Roboto, sans-serif`
- **Monospace Font**: `ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace` — used for `@mention` handles, room invite codes, git branches, commands, and metrics.
- **Global iOS Guard**: Always keep `-webkit-text-size-adjust: 100%; text-size-adjust: 100%;` on `html, body, #app`.
- **Size Ramp**:
  - Functional micro-labels / badges: **`>= 11px`** (hard floor — never `< 11px`)
  - Metadata / subtitles / hints: **`12px`**, `line-height >= 1.4`
  - Controls / buttons / list items: **`13px`–`14px`**, `line-height >= 1.3`
  - Chat body / primary reading text: **`14px`–`15px`**, `line-height: 1.5`–`1.6`
  - Mobile text inputs (`<= 640px`): **`16px`** to prevent iOS Safari focus zoom
  - Page titles: **`16px`–`18px`**, `font-weight: 600`–`650`, `letter-spacing: -0.02em`

## 4. Radius, Spacing & Elevation

- **3-Tier Radius System**:
  - `--agent-radius-sm: 8px` — buttons, inputs, selects, segmented items, inline tags
  - `--agent-radius-md: 12px` — cards, message bubbles, modals, popovers
  - `--agent-radius-pill: 999px` — status pills, `@agent` chips, mode switcher capsules
  - Bottom sheets use `18px 18px 0 0` top corners on mobile.
- **Elevation**: Prefer crisp `1px solid var(--agent-border)` and subtle surface contrast over heavy drop shadows. Reserve neutral shadows (`rgba(15, 23, 42, 0.08)`–`0.18`) for floating popovers, bottom sheets, and scroll-to-bottom FABs. Never use zero-offset colored glow shadows.

## 5. Mobile & Responsive Rules (`<= 640px`)

1. **Zero Horizontal Overflow**: Every top-level view sets `width: 100%; max-width: 100vw; overflow-x: hidden;`. Flex/grid text containers must set `min-width: 0; max-width: 100%;`.
2. **Translucent Sticky Headers**: Use `rgba(var(--agent-surface-rgb), 0.88)` with `backdrop-filter: blur(14px)`. Collapse verbose secondary header actions to compact icon buttons on `<= 640px` so titles and subtitles stay readable.
3. **Interactive Card Buttons**: `<button>` cards using `display: flex; flex-direction: column` must set `align-items: stretch; overflow: hidden; min-width: 0;` and give truncated children `display: block; width: 100%; max-width: 100%;`.
4. **Chat Composer**: Default to single-row (`rows="1"`) with JS auto-grow (`38px`–`120px`), `min-width: 0` on `<textarea>`, and `flex-shrink: 0; white-space: nowrap;` on the Send button.
5. **Safe Area**: Always pad bottom bars and sheets with `env(safe-area-inset-bottom, 0px)`.

## 6. Verification Checklist

Before shipping UI changes:
1. Run `npm --prefix web run build` (`vue-tsc && vite build`).
2. Run `npx impeccable detect web/src` and ensure zero P0 contrast or overflow regressions.
3. Verify both Light & Dark themes and `375px` mobile + `1280px` desktop widths.
