# web/ — Angular app (and Capacitor mobile shell)

See `.factory/areas/UI.md` and `.factory/areas/Mobile.md`. Short version:

- Standalone components, lazy feature routes, signals, typed reactive forms, Angular Material.
- `src/app/api/` is generated from `openapi/openapi.yaml`: never edit it by hand.
- Tokens never go in localStorage. Mobile keeps the refresh token in Keychain/Keystore.
- Run: `npm run lint && npm test -- --watch=false && npm run build`

## Design rules (ADR-020): one design language with the landing page

The whole app looks like the landing page at `/`. All design tokens are defined **once** in
`src/styles.scss` as CSS custom properties (`--piv-*`) and mapped onto the Angular Material theme
(`--mat-sys-*`). The landing page and every app screen use them.

- **Never hard-code a colour** (hex, rgb, named) in a feature style or template. Use a token.
  Add a new token to `styles.scss` only when none fits, and use it from there.
- Colours: `--piv-brand` (#006874, actions, links), `--piv-brand-dark`, `--piv-brand-soft`
  (tinted backgrounds), `--piv-brand-accent`, `--piv-ink` (text), `--piv-muted` (secondary text),
  `--piv-surface`, `--piv-surface-alt`, `--piv-line*` (borders), status `--piv-danger`,
  `--piv-success`, `--piv-warning`. All text/background pairs used meet WCAG AA; keep it that way.
- Type: `--piv-font`, scale `--piv-text-xs|sm|base|md|lg|page|h1|h2`. Page titles use the
  `.piv-page-title` class (or the same size in the page stylesheet).
- Radii: `--piv-radius-sm|md|lg|xl|pill`. Cards use `lg`, buttons are pills. Spacing: `--piv-space-*`
  (4px scale); do not use ad-hoc pixel values. Shadows: `--piv-shadow-*`.
- Utility classes in `styles.scss`: `.piv-page-title`, `.piv-error` (error banner), `.piv-muted`, `.piv-link`.
- Buttons: Material `mat-flat-button` (primary) and `mat-stroked-button` (secondary); the pill shape
  and brand colours come from the global theme, do not restyle per feature.
- Focus: keep the global `:focus-visible` ring. Never remove outlines. Honour `prefers-reduced-motion`.
- Light theme only, like the landing page.

### Shared components (`src/app/shared/ui/ui.ts`)

Reuse these instead of writing one-off styles:

- `<app-card>` rounded white card (add the `tinted` attribute for the soft background).
- `<app-empty-state title text image>` friendly empty state, with an illustration from
  `public/landing/*.webp` (`owner-pets`, `vet-exam`, `clinic-building`, `clinic-cutaway`) and optional
  projected action buttons.
- `<app-skeleton width height [circle]>` loading placeholder; wrap lists in a container with
  `aria-busy="true"` and an `aria-label`. Show skeletons while loading, an empty state when loaded and empty.

New shared components go next to these, with tests.

### Layout

The shell (`src/app/layout`) has a translucent top bar like the landing header, a side list on
tablets/desktops and bottom tabs on phones. Page content sits in the shell's centred container; pages
set their own `max-width` (about 44rem for lists/forms) and do not add outer padding.
Check new screens at 360px, 768px and 1280px.
