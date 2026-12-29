import { Routes } from '@angular/router';

export const ACCEPT_INVITE_ROUTES: Routes = [
  {
    path: '',
    title: 'Accept invite · petInVet',
    loadComponent: () => import('./accept-invite-page').then((m) => m.AcceptInvitePage),
  },
];
