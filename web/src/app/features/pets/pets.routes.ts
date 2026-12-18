import { Routes } from '@angular/router';

export const PETS_ROUTES: Routes = [
  {
    path: '',
    title: 'Pets · petInVet',
    loadComponent: () => import('./pets-page').then((m) => m.PetsPage),
  },
];
