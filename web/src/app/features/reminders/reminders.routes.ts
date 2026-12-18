import { Routes } from '@angular/router';

export const REMINDERS_ROUTES: Routes = [
  {
    path: '',
    title: 'Reminders · petInVet',
    loadComponent: () => import('./reminders-page').then((m) => m.RemindersPage),
  },
];
