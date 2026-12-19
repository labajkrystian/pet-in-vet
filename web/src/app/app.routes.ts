import { Routes } from '@angular/router';
import { Shell } from './layout/shell';

/**
 * Top-level routes. Every feature lives in `features/<feature>/` and is lazy-loaded,
 * so its code is only downloaded when the user opens it.
 */
export const routes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    title: 'petInVet · cyfrowa książeczka zdrowia pupila',
    loadComponent: () => import('./features/landing/landing-page').then((m) => m.LandingPage),
  },
  {
    // Layout route: the app shell wraps every feature, the public landing page above does not.
    path: '',
    component: Shell,
    children: [
      {
        path: 'pets',
        loadChildren: () => import('./features/pets/pets.routes').then((m) => m.PETS_ROUTES),
      },
      {
        path: 'reminders',
        loadChildren: () =>
          import('./features/reminders/reminders.routes').then((m) => m.REMINDERS_ROUTES),
      },
      {
        path: 'account',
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
