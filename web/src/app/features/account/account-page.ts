import { ChangeDetectionStrategy, Component } from '@angular/core';

/** Placeholder for account settings; the real screen comes with the auth/account tasks. */
@Component({
  selector: 'app-account-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <h1>Account</h1>
    <p>Your profile and settings will show up here.</p>
  `,
})
export class AccountPage {}
