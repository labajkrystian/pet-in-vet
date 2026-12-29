import { ChangeDetectionStrategy, Component } from '@angular/core';
import { Card } from '../../shared/ui/ui';

/** Placeholder for account settings; the real screen comes with the auth/account tasks. */
@Component({
  selector: 'app-account-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Card],
  styles: `
    :host {
      display: block;
      max-width: 44rem;
      margin: 0 auto;
    }
    p {
      margin: 0;
      color: var(--piv-muted);
    }
  `,
  template: `
    <h1 class="piv-page-title">Account</h1>
    <app-card>
      <p>Your profile and settings will show up here.</p>
    </app-card>
  `,
})
export class AccountPage {}
