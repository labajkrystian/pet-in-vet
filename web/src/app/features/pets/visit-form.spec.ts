import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router, withComponentInputBinding } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { provideApi } from '../../api/provide-api';
import { App } from '../../app';
import { routes } from '../../app.routes';
import { authInterceptor } from '../../core/auth/auth.interceptor';
import { toMinor } from './visit-form-page';

const user = { id: 'u1', email: 'ola@example.com', displayName: 'Ola' };
const empty = { items: [], page: { limit: 100 } };
const T = '2026-01-01T00:00:00Z';
const visit = {
  id: 'v1',
  petId: 'p1',
  visitedOn: '2026-03-01',
  type: 'illness',
  reason: '',
  diagnosis: '',
  notes: '',
  createdBy: 'u1',
  updatedBy: 'u1',
  createdAt: T,
  updatedAt: T,
};

async function start() {
  const view = await render(App, {
    providers: [
      provideRouter(routes, withComponentInputBinding()),
      provideHttpClient(withInterceptors([authInterceptor])),
      provideHttpClientTesting(),
      provideApi(''),
    ],
  });
  const http = TestBed.inject(HttpTestingController);
  const nav = view.navigate('/pets/p1/visits/new');
  (await vi.waitFor(() => http.expectOne('/api/v1/auth/refresh'))).flush({
    accessToken: 't',
    expiresIn: 900,
    user,
  });
  await nav;
  (await vi.waitFor(() => http.expectOne((r) => r.url === '/api/v1/clinics'))).flush(empty);
  (await vi.waitFor(() => http.expectOne((r) => r.url === '/api/v1/vets'))).flush(empty);
  return { http, router: TestBed.inject(Router) };
}

describe('visit form', () => {
  it('converts decimal cost to minor units', () => {
    expect(toMinor('12.5')).toBe(1250);
    expect(toMinor('12,05')).toBe(1205);
    expect(toMinor('7')).toBe(700);
    expect(toMinor('0.29')).toBe(29);
  });

  it('keeps the save button in a sticky, thumb-reachable action bar', async () => {
    await start();
    const save = await screen.findByRole('button', { name: 'Save visit' });
    expect(save.closest('.sticky-actions')).not.toBeNull();
  });

  it('shows validation messages and sends nothing while invalid', async () => {
    const { http } = await start();
    await userEvent.click(await screen.findByRole('button', { name: 'Save visit' }));
    expect(await screen.findByText('Choose the type of visit.')).toBeTruthy();

    await userEvent.selectOptions(screen.getByLabelText('Type'), 'illness');
    await userEvent.type(screen.getByLabelText('Cost'), 'abc');
    await userEvent.click(screen.getByRole('button', { name: 'Add treatment' }));
    await userEvent.click(screen.getByRole('button', { name: 'Save visit' }));
    expect(await screen.findByText(/up to 2 decimals/i)).toBeTruthy();
    expect(await screen.findByText('Enter the medication name.')).toBeTruthy();
    http.expectNone('/api/v1/pets/p1/visits');
  });

  it('logs a visit with a treatment', async () => {
    const { http, router } = await start();
    await userEvent.selectOptions(await screen.findByLabelText('Type'), 'illness');
    await userEvent.type(screen.getByLabelText('Reason'), 'Limping');
    await userEvent.type(screen.getByLabelText('Cost'), '120.50');
    await userEvent.click(screen.getByRole('button', { name: 'Add treatment' }));
    await userEvent.type(screen.getByLabelText('Medication'), 'Amoxicillin');
    await userEvent.type(screen.getByLabelText('Dosage'), '250 mg');
    await userEvent.click(screen.getByRole('button', { name: 'Save visit' }));

    const created = await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/visits'));
    expect(created.request.method).toBe('POST');
    expect(created.request.body).toMatchObject({
      type: 'illness',
      reason: 'Limping',
      costMinor: 12050,
      costCurrency: 'PLN',
    });
    created.flush(visit, { status: 201, statusText: 'Created' });

    const treatment = await vi.waitFor(() =>
      http.expectOne('/api/v1/pets/p1/visits/v1/treatments'),
    );
    expect(treatment.request.body).toEqual({ medication: 'Amoxicillin', dosage: '250 mg' });
    treatment.flush(
      { id: 't1', visitId: 'v1', medication: 'Amoxicillin' },
      { status: 201, statusText: 'Created' },
    );
    await vi.waitFor(() => expect(router.url).toBe('/pets/p1'));
  });

  it('keeps the visit when a treatment fails and retries only the treatment', async () => {
    const { http } = await start();
    await userEvent.selectOptions(await screen.findByLabelText('Type'), 'check-up');
    await userEvent.click(screen.getByRole('button', { name: 'Add treatment' }));
    await userEvent.type(screen.getByLabelText('Medication'), 'Drops');
    await userEvent.click(screen.getByRole('button', { name: 'Save visit' }));
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/visits'))).flush(visit, {
      status: 201,
      statusText: 'Created',
    });
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/visits/v1/treatments'))).flush(
      { type: 'about:blank', title: 'Server error', status: 500 },
      { status: 500, statusText: 'Server Error' },
    );
    expect(await screen.findByText(/the visit was saved/i)).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Save visit' }));
    await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/visits/v1/treatments'));
    http.expectNone('/api/v1/pets/p1/visits');
  });
});
