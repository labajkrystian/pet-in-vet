import { Routes } from '@angular/router';

export const PETS_ROUTES: Routes = [
  {
    path: '',
    title: 'Pets · petInVet',
    loadComponent: () => import('./pets-page').then((m) => m.PetsPage),
  },
  {
    path: 'new',
    title: 'Add pet · petInVet',
    loadComponent: () => import('./pet-form-page').then((m) => m.PetFormPage),
  },
  {
    path: ':petId/edit',
    title: 'Edit pet · petInVet',
    loadComponent: () => import('./pet-form-page').then((m) => m.PetFormPage),
  },
  {
    path: ':petId/health',
    title: 'Health · petInVet',
    loadComponent: () => import('./pet-health-page').then((m) => m.PetHealthPage),
  },
  {
    path: ':petId/visits/new',
    title: 'Log a visit · petInVet',
    loadComponent: () => import('./visit-form-page').then((m) => m.VisitFormPage),
  },
  {
    path: ':petId/history',
    title: 'History · petInVet',
    loadComponent: () => import('./timeline-page').then((m) => m.TimelinePage),
  },
  {
    path: ':petId',
    title: 'Pet · petInVet',
    loadComponent: () => import('./pet-profile-page').then((m) => m.PetProfilePage),
  },
];
