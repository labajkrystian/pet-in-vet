import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { RemindersService } from '../../api/api/reminders.service';
import { Reminder, ReminderKindEnum } from '../../api/model/reminder';
import { problemMessage } from '../../core/auth/problem-message';
import { Card, EmptyState, Skeleton } from '../../shared/ui/ui';

const DAY_MS = 24 * 60 * 60 * 1000;

/** Today as YYYY-MM-DD in the user's local zone, comparable with the date-only `dueOn`. */
function todayLocal(): string {
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** Upcoming and overdue reminders of the caller, with dismiss and snooze (BR-28, BR-102, BR-103). */
@Component({
  selector: 'app-reminders-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, MatButtonModule, Card, EmptyState, Skeleton],
  styles: `
    :host {
      display: block;
      max-width: 44rem;
      margin: 0 auto;
    }
    ul {
      list-style: none;
      margin: 0 0 var(--piv-space-4);
      padding: 0;
      display: grid;
      gap: var(--piv-space-3);
    }
    .row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--piv-space-3);
    }
    .what {
      font-weight: 600;
      margin: 0;
    }
    .meta {
      margin: 0;
      color: var(--piv-muted);
      font-size: var(--piv-text-sm);
    }
    .overdue {
      color: var(--piv-danger);
      font-weight: 600;
    }
    .actions {
      display: flex;
      gap: var(--piv-space-2);
      flex-wrap: wrap;
    }
  `,
  template: `
    <h1 class="piv-page-title">Reminders</h1>
    @if (error()) {
      <p class="piv-error" role="alert">{{ error() }}</p>
    }
    @if (!loaded() && !error()) {
      <ul aria-busy="true" aria-label="Loading reminders">
        @for (n of skeletonRows; track n) {
          <li><app-skeleton height="4rem" /></li>
        }
      </ul>
    }
    @if (loaded() && items().length === 0) {
      <app-empty-state
        title="Nothing due yet"
        text="Upcoming vaccines and check-ups will show up here."
        image="landing/vet-exam.webp"
      />
    }
    <ul aria-label="Reminders">
      @for (r of items(); track r.id) {
        <li>
          <app-card>
            <div class="row">
              <div>
                <p class="what">{{ label(r) }}</p>
                <p class="meta">
                  {{ r.petName }} ·
                  @if (isOverdue(r)) {
                    <span class="overdue">Overdue since {{ r.dueOn | date: 'mediumDate' }}</span>
                  } @else {
                    Due {{ r.dueOn | date: 'mediumDate' }}
                  }
                </p>
              </div>
              <div class="actions">
                <button
                  mat-stroked-button
                  type="button"
                  [disabled]="busy()"
                  [attr.aria-label]="'Snooze ' + label(r) + ' for a day'"
                  (click)="snooze(r, 1)"
                >
                  Snooze 1 day
                </button>
                <button
                  mat-stroked-button
                  type="button"
                  [disabled]="busy()"
                  [attr.aria-label]="'Snooze ' + label(r) + ' for a week'"
                  (click)="snooze(r, 7)"
                >
                  Snooze 1 week
                </button>
                <button
                  mat-flat-button
                  type="button"
                  [disabled]="busy()"
                  [attr.aria-label]="'Dismiss ' + label(r)"
                  (click)="dismiss(r)"
                >
                  Dismiss
                </button>
              </div>
            </div>
          </app-card>
        </li>
      }
    </ul>
    @if (nextCursor()) {
      <button mat-stroked-button type="button" [disabled]="busy()" (click)="load(false)">
        Load more
      </button>
    }
  `,
})
export class RemindersPage {
  private readonly api = inject(RemindersService);

  protected readonly items = signal<Reminder[]>([]);
  protected readonly nextCursor = signal<string | undefined>(undefined);
  protected readonly loaded = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly skeletonRows = [1, 2, 3];

  constructor() {
    this.load(true);
  }

  protected label(r: Reminder): string {
    switch (r.kind) {
      case ReminderKindEnum.Vaccination:
        return r.title ? `Vaccination: ${r.title}` : 'Vaccination due';
      case ReminderKindEnum.MedicationEnd:
        return r.title ? `Medication ends: ${r.title}` : 'Medication ends';
      default:
        return 'Follow-up visit';
    }
  }

  protected isOverdue(r: Reminder): boolean {
    return r.dueOn < todayLocal();
  }

  protected load(reset: boolean): void {
    this.busy.set(true);
    this.error.set('');
    this.api.listReminders({ cursor: reset ? undefined : this.nextCursor() }).subscribe({
      next: (res) => {
        this.items.update((cur) => (reset ? res.items : [...cur, ...res.items]));
        this.nextCursor.set(res.page.nextCursor ?? undefined);
        this.loaded.set(true);
        this.busy.set(false);
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(problemMessage(err, 'Could not load your reminders. Please try again.'));
      },
    });
  }

  protected dismiss(r: Reminder): void {
    this.update(r, { dismissed: true });
  }

  protected snooze(r: Reminder, days: number): void {
    this.update(r, { snoozedUntil: new Date(Date.now() + days * DAY_MS).toISOString() });
  }

  /** Dismissed and snoozed reminders leave the list, as the API would omit them (BR-102). */
  private update(r: Reminder, body: { dismissed?: boolean; snoozedUntil?: string }): void {
    this.busy.set(true);
    this.error.set('');
    this.api.updateReminder({ reminderId: r.id, reminderUpdate: body }).subscribe({
      next: () => {
        this.items.update((cur) => cur.filter((x) => x.id !== r.id));
        this.busy.set(false);
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(problemMessage(err, 'Could not update the reminder. Please try again.'));
      },
    });
  }
}
