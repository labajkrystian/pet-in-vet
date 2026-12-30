import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Card } from '../../shared/ui/ui';

/** Placeholder for account settings; the real screen comes with the auth/account tasks. */
@Component({
  selector: 'app-account-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Card, RouterLink],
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
      <p><a class="piv-link" routerLink="/account/clinics">Clinics and vets</a></p>
    </app-card>
  `,
})
export class AccountPage {}
