import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { Session } from './session';

/** Only allow a same-app path as a post-login target (no open redirects). */
export function safeReturnUrl(url: string | null | undefined): string {
  return url && url.startsWith('/') && !url.startsWith('//') && !url.startsWith('/\\') ? url : '/pets';
}

/** Protects /pets, /reminders and /account. Never used on / (BR-37, ADR-019). */
export const authGuard: CanActivateFn = async (_route, state) => {
  const session = inject(Session);
  const router = inject(Router);
  await session.restore();
  if (session.isAuthenticated()) return true;
  return router.createUrlTree(['/login'], { queryParams: { returnUrl: state.url } });
};

/** Keeps signed-in users away from /login and /register. */
export const guestGuard: CanActivateFn = async (route) => {
  const session = inject(Session);
  const router = inject(Router);
  await session.restore();
  if (!session.isAuthenticated()) return true;
  return router.parseUrl(safeReturnUrl(route.queryParamMap.get('returnUrl')));
};
