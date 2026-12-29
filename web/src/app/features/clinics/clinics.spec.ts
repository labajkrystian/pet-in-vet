import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, withComponentInputBinding } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { provideApi } from '../../api/provide-api';
import { App } from '../../app';
import { routes } from '../../app.routes';
import { authInterceptor } from '../../core/auth/auth.interceptor';
import { ClinicVetPicker } from './clinic-vet-picker';

const T = '2026-01-01T00:00:00Z';
const clinic = {
  id: 'c1',
  name: 'Happy Paws',
  address: '',
  phone: '',
  email: '',
  createdBy: 'u1',
  updatedBy: 'u1',
  createdAt: T,
  updatedAt: T,
};
const vet = {
  id: 'v1',
  clinicId: 'c1',
  name: 'Dr Who',
  phone: '',
  email: '',
  createdBy: 'u1',
  updatedBy: 'u1',
  createdAt: T,
  updatedAt: T,
};
const empty = { items: [], page: { limit: 100 } };

@Component({
  imports: [ClinicVetPicker],
  template: `<app-clinic-vet-picker [(clinicId)]="clinic" [(vetId)]="vet" />
    <output>{{ clinic() }}|{{ vet() }}</output>`,
})
class Host {
  clinic = signal('');
  vet = signal('');
}

describe('clinics and vets', () => {
  it('adds a clinic and a vet on /account/clinics', async () => {
    const view = await render(App, {
      providers: [
        provideRouter(routes, withComponentInputBinding()),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
        provideApi(''),
      ],
    });
    const http = TestBed.inject(HttpTestingController);
    const nav = view.navigate('/account/clinics');
    (await vi.waitFor(() => http.expectOne('/api/v1/auth/refresh'))).flush({
      accessToken: 't',
      expiresIn: 900,
      user: { id: 'u1', email: 'a@example.com', displayName: 'Ann' },
    });
    await nav;
    (await vi.waitFor(() => http.expectOne((r) => r.url === '/api/v1/clinics'))).flush(empty);
    (await vi.waitFor(() => http.expectOne((r) => r.url === '/api/v1/vets'))).flush(empty);

    await userEvent.click(await screen.findByRole('button', { name: 'Add clinic' }));
    await userEvent.type(await screen.findByLabelText('Clinic name'), 'Happy Paws');
    await userEvent.click(screen.getByRole('button', { name: 'Save clinic' }));
    const created = await vi.waitFor(() => http.expectOne('/api/v1/clinics'));
    expect(created.request.method).toBe('POST');
    expect(created.request.body.name).toBe('Happy Paws');
    created.flush(clinic);

    await userEvent.click(await screen.findByRole('button', { name: 'Add vet to Happy Paws' }));
    await userEvent.type(await screen.findByLabelText('Vet name'), 'Dr Who');
    await userEvent.click(screen.getByRole('button', { name: 'Save vet' }));
    const createdVet = await vi.waitFor(() => http.expectOne('/api/v1/clinics/c1/vets'));
    expect(createdVet.request.body.name).toBe('Dr Who');
    createdVet.flush(vet);
    expect(await screen.findByRole('button', { name: 'Edit Dr Who' })).toBeTruthy();
  });

  it('picker chooses a clinic, then only a vet of that clinic', async () => {
    await render(Host, {
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        provideApi(''),
      ],
    });
    const http = TestBed.inject(HttpTestingController);
    http
      .expectOne((r) => r.url === '/api/v1/clinics')
      .flush({ items: [clinic], page: { limit: 100 } });
    http.expectOne((r) => r.url === '/api/v1/vets').flush({ items: [vet], page: { limit: 100 } });

    await userEvent.selectOptions(await screen.findByLabelText('Clinic'), 'c1');
    await userEvent.selectOptions(await screen.findByLabelText('Vet'), 'v1');
    expect(screen.getByRole('status').textContent).toBe('c1|v1');
  });
});
