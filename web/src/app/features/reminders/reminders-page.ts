import { ChangeDetectionStrategy, Component } from '@angular/core';
import { EmptyState } from '../../shared/ui/ui';

/** Placeholder for upcoming reminders; the real screen comes with the reminders feature task. */
@Component({
  selector: 'app-reminders-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [EmptyState],
  styles: `
    :host {
      display: block;
      max-width: 44rem;
      margin: 0 auto;
    }
  `,
  template: `
    <h1 class="piv-page-title">Reminders</h1>
    <app-empty-state
      title="Nothing due yet"
      text="Upcoming vaccines and check-ups will show up here."
      image="landing/vet-exam.webp"
    />
  `,
})
export class RemindersPage {}
