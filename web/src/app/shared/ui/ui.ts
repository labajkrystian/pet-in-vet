import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/** Rounded white card, the landing page "tile" look. Wrap any content. */
@Component({
  selector: 'app-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ng-content />`,
  styles: `
    :host {
      display: block;
      background: var(--piv-surface);
      border: 1px solid var(--piv-line);
      border-radius: var(--piv-radius-lg);
      padding: var(--piv-space-6);
      box-shadow: var(--piv-shadow-1);
    }
    :host([tinted]) {
      background: var(--piv-brand-soft);
      border-color: transparent;
    }
  `,
})
export class Card {}

/** Friendly empty state: illustration, title, text and optional actions (projected). */
@Component({
  selector: 'app-empty-state',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (image()) {
      <img class="art" [src]="image()" alt="" width="575" height="391" />
    }
    <h2>{{ title() }}</h2>
    @if (text()) {
      <p>{{ text() }}</p>
    }
    <div class="actions"><ng-content /></div>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      align-items: center;
      text-align: center;
      gap: var(--piv-space-3);
      background: var(--piv-brand-soft);
      border-radius: var(--piv-radius-xl);
      padding: var(--piv-space-8) var(--piv-space-6);
    }
    .art {
      width: 100%;
      max-width: 280px;
      height: auto;
      mix-blend-mode: multiply;
    }
    h2 {
      font-size: var(--piv-text-lg);
    }
    p {
      margin: 0;
      color: var(--piv-muted);
      max-width: 32rem;
    }
    .actions:empty {
      display: none;
    }
    .actions {
      margin-top: var(--piv-space-2);
    }
  `,
})
export class EmptyState {
  readonly title = input.required<string>();
  readonly text = input<string>();
  /** Illustration URL, e.g. `landing/owner-pets.webp`. Decorative. */
  readonly image = input<string>();
}

/** Shimmering placeholder block shown while data loads. Hidden from assistive tech. */
@Component({
  selector: 'app-skeleton',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    'aria-hidden': 'true',
    '[style.height]': 'height()',
    '[style.width]': 'width()',
    '[style.border-radius]': 'circle() ? "50%" : null',
  },
  template: ``,
  styles: `
    :host {
      display: block;
      border-radius: var(--piv-radius-sm);
      background: linear-gradient(
        90deg,
        var(--piv-brand-soft) 25%,
        var(--piv-surface-alt) 50%,
        var(--piv-brand-soft) 75%
      );
      background-size: 200% 100%;
      animation: shimmer 1.4s ease-in-out infinite;
    }
    @keyframes shimmer {
      from {
        background-position: 200% 0;
      }
      to {
        background-position: -200% 0;
      }
    }
  `,
})
export class Skeleton {
  readonly height = input('1rem');
  readonly width = input('100%');
  readonly circle = input(false);
}
