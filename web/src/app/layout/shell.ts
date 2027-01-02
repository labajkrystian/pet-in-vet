import { BreakpointObserver, Breakpoints } from '@angular/cdk/layout';
import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatIconModule } from '@angular/material/icon';
import { MatListModule } from '@angular/material/list';
import { MatSidenavModule } from '@angular/material/sidenav';
import { MatToolbarModule } from '@angular/material/toolbar';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { map } from 'rxjs';
import { Session } from '../core/auth/session';
import { PushRegistration } from '../core/push/push-notifications';
import { NAV_ITEMS } from './nav-items';

/**
 * Responsive app frame: a toolbar, the routed page, and navigation that is a side list on
 * tablets/desktops and a bottom tab bar on phones (also inside Capacitor).
 */
@Component({
  selector: 'app-shell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    MatButtonModule,
    MatIconModule,
    MatListModule,
    MatSidenavModule,
    MatToolbarModule,
    RouterLink,
    RouterLinkActive,
    RouterOutlet,
  ],
  templateUrl: './shell.html',
  styleUrl: './shell.scss',
})
export class Shell {
  private readonly document = inject(DOCUMENT);
  private readonly session = inject(Session);
  private readonly router = inject(Router);
  private readonly push = inject(PushRegistration);
  protected readonly navItems = NAV_ITEMS;
  protected readonly user = this.session.user;

  protected logOut(): void {
    // Drop this phone from the account's push devices while the access token is still valid.
    void this.push.unregister().then(() => {
      this.session.logout().subscribe(() => void this.router.navigateByUrl('/login'));
    });
  }

  /** True on phone-sized screens, where navigation moves to bottom tabs. */
  protected readonly isSmall = toSignal(
    inject(BreakpointObserver)
      .observe(Breakpoints.XSmall)
      .pipe(map((state) => state.matches)),
    { initialValue: false },
  );

  /**
   * Moves focus to the main region without navigating. With `<base href="/">` a plain
   * `#main-content` link would resolve to the site root and reload the app.
   */
  protected skipToMain(event: Event): void {
    event.preventDefault();
    this.document.getElementById('main-content')?.focus();
  }
}
