import { Routes } from '@angular/router';

export const ACCOUNT_ROUTES: Routes = [
  {
    path: '',
    title: 'Account · petInVet',
    loadComponent: () => import('./account-page').then((m) => m.AccountPage),
  },
  {
    // BR-72: a child of the guarded /account route.
    path: 'clinics',
    title: 'Clinics and vets · petInVet',
    loadComponent: () => import('../clinics/clinics-page').then((m) => m.ClinicsPage),
  },
];
