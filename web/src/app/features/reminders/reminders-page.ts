import { ChangeDetectionStrategy, Component } from '@angular/core';

/** Placeholder for upcoming reminders; the real screen comes with the reminders feature task. */
@Component({
  selector: 'app-reminders-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <h1>Reminders</h1>
    <p>Upcoming vaccines and check-ups will show up here.</p>
  `,
})
export class RemindersPage {}
