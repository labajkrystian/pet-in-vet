import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  effect,
  inject,
  input,
  OnInit,
  signal,
  viewChild,
} from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { RouterLink } from '@angular/router';
import { SharingService } from '../../api/api/sharing.service';
import { TimelineService } from '../../api/api/timeline.service';
import { TimelineItem } from '../../api/model/timeline-item';
import { TimelineItemType } from '../../api/model/timeline-item-type';
import { problemMessage } from '../../core/auth/problem-message';
import { Card, EmptyState, Skeleton } from '../../shared/ui/ui';

const PAGE = 20;

@Component({
  selector: 'app-timeline-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, RouterLink, MatButtonModule, Card, EmptyState, Skeleton],
  styleUrl: './timeline-page.scss',
  template: `
    <a class="back" [routerLink]="['/pets', petId()]">← Back to pet</a>
    <h1>History</h1>
    <form class="filters" [formGroup]="form" (ngSubmit)="apply()" role="search">
      <label class="field">
        <span>Search</span>
        <input type="search" formControlName="q" maxlength="100" />
      </label>
      <label class="field">
        <span>From</span>
        <input type="date" formControlName="from" />
      </label>
      <label class="field">
        <span>To</span>
        <input type="date" formControlName="to" />
      </label>
      <fieldset class="types">
        <legend>Type</legend>
        @for (t of types; track t) {
          <label class="check">
            <input type="checkbox" [checked]="selected().includes(t)" (change)="toggle(t)" />
            {{ t }}
          </label>
        }
      </fieldset>
      <button mat-flat-button type="submit">Apply</button>
      <button mat-stroked-button type="button" (click)="clear()">Clear</button>
    </form>

    @if (error()) {
      <p class="piv-error" role="alert">{{ error() }}</p>
    }
    @if (loading() && !items().length) {
      <div aria-busy="true" aria-label="Loading history">
        <app-skeleton height="4rem" />
      </div>
    }
    @if (!loading() && !items().length && !error()) {
      <app-empty-state
        title="Nothing here yet"
        text="No entries match. Log a visit or change the filters."
        image="landing/vet-exam.webp"
      />
    }
    <ol class="entries">
      @for (item of items(); track item.type + item.id) {
        <li>
          <app-card>
            <div class="row">
              <span class="badge">{{ item.type }}</span>
              <time [attr.datetime]="item.occurredOn">{{ item.occurredOn }}</time>
            </div>
            <strong>{{ item.title }}</strong>
            @if (item.summary) {
              <p class="piv-muted">{{ item.summary }}</p>
            }
            <p class="piv-muted who">Added by {{ author(item.createdBy) }}</p>
          </app-card>
        </li>
      }
    </ol>
    @if (next()) {
      <button mat-stroked-button type="button" [disabled]="loading()" (click)="more()">
        Load more
      </button>
    }
    <div #sentinel aria-hidden="true"></div>
  `,
})
export class TimelinePage implements OnInit {
  private readonly api = inject(TimelineService);
  private readonly sharing = inject(SharingService);
  private readonly destroyRef = inject(DestroyRef);

  readonly petId = input.required<string>();
  protected readonly types = Object.values(TimelineItemType);
  protected readonly items = signal<TimelineItem[]>([]);
  protected readonly next = signal<string | undefined>(undefined);
  protected readonly loading = signal(false);
  protected readonly error = signal('');
  protected readonly selected = signal<TimelineItemType[]>([]);
  protected readonly names = signal<Record<string, string>>({});
  protected readonly form = new FormGroup({
    q: new FormControl('', { nonNullable: true }),
    from: new FormControl('', { nonNullable: true }),
    to: new FormControl('', { nonNullable: true }),
  });
  private readonly sentinel = viewChild<ElementRef<HTMLElement>>('sentinel');
  private generation = 0;

  constructor() {
    // Infinite scroll: load the next page when the end of the list scrolls into view.
    effect(() => {
      const el = this.sentinel()?.nativeElement;
      if (!el || typeof IntersectionObserver === 'undefined') return;
      const io = new IntersectionObserver((e) => {
        if (e.some((x) => x.isIntersecting)) this.more();
      });
      io.observe(el);
      this.destroyRef.onDestroy(() => io.disconnect());
    });
  }

  ngOnInit(): void {
    this.sharing.listPetMembers({ petId: this.petId() }).subscribe({
      next: (l) =>
        this.names.set(Object.fromEntries(l.items.map((m) => [m.userId, m.displayName]))),
      error: () => undefined,
    });
    this.apply();
  }

  protected author(id: string): string {
    return this.names()[id] ?? 'a former member';
  }

  protected toggle(t: TimelineItemType): void {
    this.selected.update((s) => (s.includes(t) ? s.filter((x) => x !== t) : [...s, t]));
    this.apply();
  }

  protected clear(): void {
    this.form.reset();
    this.selected.set([]);
    this.apply();
  }

  protected apply(): void {
    this.generation++;
    this.items.set([]);
    this.next.set(undefined);
    this.load(undefined);
  }

  protected more(): void {
    const cursor = this.next();
    if (cursor && !this.loading()) this.load(cursor);
  }

  private load(cursor: string | undefined): void {
    const gen = this.generation;
    const v = this.form.getRawValue();
    const types = this.selected();
    this.loading.set(true);
    this.error.set('');
    this.api
      .getPetTimeline({
        petId: this.petId(),
        type: types.length ? types : undefined,
        from: v.from || undefined,
        to: v.to || undefined,
        q: v.q.trim() || undefined,
        cursor,
        limit: PAGE,
      })
      .subscribe({
        next: (l) => {
          if (gen !== this.generation) return;
          this.items.update((i) => [...i, ...l.items]);
          this.next.set(l.page.nextCursor ?? undefined);
          this.loading.set(false);
        },
        error: (err: unknown) => {
          if (gen !== this.generation) return;
          this.loading.set(false);
          this.error.set(problemMessage(err, 'Could not load the history.'));
        },
      });
  }
}
