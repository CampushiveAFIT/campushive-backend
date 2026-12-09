# Campus Hive — Design System (`DESIGN.md`)

This document locks the **Retro Incursion Honeycomb** visual formula established on the Auth screens so every subsequent Campus Hive screen (Feeds, Communities, Events, QR Tickets, 1:1 DMs, Notifications, Profiles, Settings) stays cohesive.

---

## 1. Color System (5 Core Brand Tokens)

| Token | Hex | Role & Contrast Rule |
|---|---|---|
| `--color-brand-deep` | `#0BA365` | Structural brand chrome (window titlebars, active nav rail, primary icons). **Use `#000000` ink** on `#0BA365` (6.7:1 AA+). |
| `--color-brand-vibrant` | `#5FC935` | Primary action buttons (`RetroButton variant="primary"`), active status pills, live indicators. **Use `#000000` ink** (10.3:1 AAA). |
| `--color-brand-lime` | `#B6EA36` | Signature highlight: hero honeycomb stage, input focus wash, met validation badges, selection highlight, QR pass frame. **Use `#000000` ink** (15.6:1 AAA). |
| `--color-brand-black` | `#000000` | All structural borders (`2px solid #000`), hard offset block shadows, active tab fills, dark window bars. **Use `#FFFFFF` ink** (21:1 AAA). |
| `--color-brand-white` | `#FFFFFF` | Primary working ground for forms, feeds, posts, messages, and reading surfaces. |

**Error state exception:** `--color-danger` (`#D92D20`) on `--color-danger-bg` (`#FEF3F2`) framed with `2px solid #000000` — reserved strictly for validation/API errors and destructive confirmations.

---

## 2. Signature Texture & Brand Mark

- **Seamless Honeycomb Lattice Grounds** (`src/index.css`):
  - `.retro-grid-lime` — `#B6EA36` with 16%-opacity black interlocking hexagon cells (for brand/hero panels, onboarding, empty-state headers).
  - `.retro-grid-white` — `#FFFFFF` with subtle 6.5%-opacity black honeycomb cells (for workspace backdrops around windows).
  - `.retro-grid-deep` — `#0BA365` with 20%-opacity black honeycomb cells (for banner strips and ticket headers).
  - *Rule:* Keep long-form reading surfaces (post body, comment threads, chat bubbles) on pure solid `#FFFFFF` for effortless scanning.
- **Logo Mark (`CampusHiveLogo`):** 3-cell interlocking honeycomb cluster in `#0BA365`, `#5FC935`, and `#B6EA36` with `2.4px` black strokes and a hard `3px 3px 0 #000` drop shadow, paired with uppercase `Archivo Black` wordmark.

---

## 3. Typography

- **Display (`--font-display`):** `Archivo Black`, **sentence case** (never ALL CAPS), tight tracking (`-0.02em` to `-0.03em`), line-height `0.98–1.05`. No eyebrows/kickers above headings.
- **UI & Body (`--font-sans`):** `Allo` (self-hosted variable font via `allo-font`, weights `100–900` + obliques). **Sentence case across all labels, buttons, tabs, badges, and tooltips** for a friendly, approachable campus tone.
- **Data & Codes (`--font-mono`):** `JetBrains Mono` — used strictly for window identifiers (`CAMPUS_HIVE // SIGN_IN`), ticket codes, password rule pills, visibility badges, and API URLs.

---

## 4. Navigation & Copy Discipline (Mandatory App-Wide Formula)

- **Floating Vertical Pill Dock (`AppShell.tsx`):** Desktop navigation lives in a floating vertical pill (`rounded-full border-2 border-black bg-white shadow-[5px_5px_0px_#000]`) pinned cleanly on the left with circular icon buttons, `#B6EA36` active state, and crisp black retro hover tooltips. Mobile mirrors this with a floating horizontal bottom pill dock.
- **Corner Radius Scale:** Softened retro geometry across every surface: `rounded-xl` (`12px`) on windows & cards, `rounded-lg` (`8px`) on buttons, inputs, avatars, and nested event cards, `rounded-md` (`6px`) on badges, pills, and compact icon buttons.
- **Zero-Subtext & Sentence Case Discipline:** Never add explanatory filler sentences beneath headings, and avoid ALL CAPS across the UI—use friendly sentence case everywhere (headings, tabs, buttons, badges, labels, tooltips).

---

## 5. Core Component Primitives (`src/components/retro/`)

1. **`RetroWindow`:** `border-2 border-black bg-white` + hard offset shadow (`sm: 3px`, `md: 5px`, `lg: 8px`) + optional titlebar (`deep`, `vibrant`, `lime`, `black`) with 3 tactile status dots and non-wrapping `× × ×` window chrome. *Rule:* Never nest a `RetroWindow` inside another `RetroWindow` on dense screens.
2. **`RetroButton`:** `2px solid #000`, `shadow-[3px_3px_0px_#000]`, `.retro-press` tactile physics (`hover: -1px/-1px`, `active: +2px/+2px` compressing the shadow). Variants: `primary` (`#5FC935`), `deep` (`#0BA365`), `lime` (`#B6EA36`), `black` (`#000`), `white` (`#FFF`).
3. **`RetroInput`:** `2px solid #000`, `rounded-lg`, white fill, shifts to `#F5FBE8` lime wash + `3px 3px 0 #000` shadow on focus.
4. **Zine `PostCard`:** Collectible `rounded-xl` card (`min-h-[224px]`, `p-6`, `shadow-[5px_5px_0px_#000]`) with black/lime `HexAvatar`, `Archivo Black` author name, `#B6EA36` lime event attachment block, and anchored solid `#000000` black footer action bar. Clicking anywhere on the card navigates to the full post + comments; inner links/buttons stop propagation.
5. **Floating Pill Chips (Tabs & Filters):** Compact `rounded-full border-2 border-black` chips — active chip is `bg-black text-brand-lime shadow-[3px_3px_0px_#5FC935]`, inactive is `bg-white text-black shadow-[2px_2px_0px_#000]`. Use across all feed, community, event, and search tabs.

---

## 5. Motion & Accessibility Floor

- **Single authored entrance:** `.animate-window-in` (320ms exponential ease-out) on primary screen windows; respects `prefers-reduced-motion: reduce`.
- **Browser chrome themed:** Custom lime text selection (`::selection`), `#0BA365` caret, 2px black `:focus-visible` outline, and custom green/black scrollbar.
