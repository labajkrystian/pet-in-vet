import { Routes } from '@angular/router';
import { authGuard, guestGuard } from './core/auth/auth.guard';
import { Shell } from './layout/shell';

/**
 * Top-level routes. Every feature lives in `features/<feature>/` and is lazy-loaded,
 * so its code is only downloaded when the user opens it.
 *
 * Auth guards sit only on /pets, /reminders and /account (BR-37, ADR-019): never on `/`.
 */
export const routes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    title: 'petInVet · cyfrowa książeczka zdrowia pupila',
    loadComponent: () => import('./features/landing/landing-page').then((m) => m.LandingPage),
  },
  {
    path: 'login',
    title: 'Log in · petInVet',
    canActivate: [guestGuard],
    loadComponent: () => import('./features/auth/login-page').then((m) => m.LoginPage),
  },
  {
    path: 'register',
    title: 'Sign up · petInVet',
    canActivate: [guestGuard],
    loadComponent: () => import('./features/auth/register-page').then((m) => m.RegisterPage),
  },
  {
    // Layout route: the app shell wraps every feature, the public landing page above does not.
    path: '',
    component: Shell,
    children: [
      {
        path: 'pets',
        canActivate: [authGuard],
        loadChildren: () => import('./features/pets/pets.routes').then((m) => m.PETS_ROUTES),
      },
      {
        path: 'accept-invite',
        canActivate: [authGuard],
        loadChildren: () =>
          import('./features/pets/accept-invite.routes').then((m) => m.ACCEPT_INVITE_ROUTES),
      },
      {
        path: 'reminders',
        canActivate: [authGuard],
        loadChildren: () =>
          import('./features/reminders/reminders.routes').then((m) => m.REMINDERS_ROUTES),
      },
      {
        path: 'account',
        canActivate: [authGuard],
        loadChildren: () =>
          import('./features/account/account.routes').then((m) => m.ACCOUNT_ROUTES),
      },
      {
        path: '**',
        title: 'Page not found · petInVet',
        loadComponent: () => import('./features/not-found/not-found').then((m) => m.NotFound),
      },
    ],
  },
];
