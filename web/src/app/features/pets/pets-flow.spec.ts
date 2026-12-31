import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router, withComponentInputBinding } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { provideApi } from '../../api/provide-api';
import { Pet } from '../../api/model/pet';
import { PetRole } from '../../api/model/pet-role';
import { PetSex } from '../../api/model/pet-sex';
import { App } from '../../app';
import { routes } from '../../app.routes';
import { authInterceptor } from '../../core/auth/auth.interceptor';

const user = { id: 'u1', email: 'ola@example.com', displayName: 'Ola' };

function pet(over: Partial<Pet> = {}): Pet {
  return {
    id: 'p1',
    name: 'Rex',
    species: 'dog',
    breed: '',
    sex: PetSex.Unknown,
    microchip: '',
    allergies: '',
    chronicConditions: '',
    role: PetRole.Owner,
    createdBy: 'u1',
    updatedBy: 'u1',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...over,
  };
}

/** The profile page also loads the members panel (and, for owners, the pending invites). */
async function flushMembers(http: HttpTestingController, owner = true): Promise<void> {
  (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/members'))).flush({
    items: [
      {
        userId: 'u1',
        email: 'ola@example.com',
        displayName: 'Ola',
        role: owner ? 'owner' : 'viewer',
        createdAt: '2026-01-01T00:00:00Z',
      },
    ],
    page: {},
  });
  (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/documents'))).flush({
    items: [],
    page: {},
  });
  if (owner) {
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/visits'))).flush({
      items: [],
      page: {},
    });
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/invites'))).flush({
      items: [],
      page: {},
    });
  }
}

describe('pets: create, edit, archive', () => {
  async function start(role: PetRole = PetRole.Owner) {
    const view = await render(App, {
      providers: [
        provideRouter(routes, withComponentInputBinding()),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
        provideApi(''),
      ],
    });
    const http = TestBed.inject(HttpTestingController);
    const router = TestBed.inject(Router);
    const nav = view.navigate('/pets');
    // Session resumes from the refresh cookie.
    (await vi.waitFor(() => http.expectOne('/api/v1/auth/refresh'))).flush({
      accessToken: 't',
      expiresIn: 900,
      user,
    });
    await nav;
    return { http, router, role };
  }

  it('creates a pet, edits it and archives it', async () => {
    const { http, router } = await start();

    // Empty list.
    (await vi.waitFor(() => http.expectOne('/api/v1/pets'))).flush({ items: [], page: {} });
    expect(await screen.findByText(/no pets yet/i)).toBeTruthy();

    // Create.
    await userEvent.click(screen.getByRole('link', { name: 'Add pet' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Save' }));
    expect(await screen.findByText(/enter the pet's name/i)).toBeTruthy(); // validation, no request
    await userEvent.type(screen.getByLabelText(/^name/i), 'Rex');
    await userEvent.type(screen.getByLabelText(/^species/i), 'dog');
    await userEvent.type(screen.getByLabelText(/^breed/i), 'Beagle');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    const create = await vi.waitFor(() => http.expectOne('/api/v1/pets'));
    expect(create.request.method).toBe('POST');
    expect(create.request.body).toMatchObject({
      name: 'Rex',
      species: 'dog',
      breed: 'Beagle',
      sex: 'unknown',
    });
    expect(create.request.body.birthOn).toBeUndefined();
    create.flush(pet({ breed: 'Beagle' }), { status: 201, statusText: 'Created' });
    await vi.waitFor(() => expect(router.url).toBe('/pets/p1'));
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'))).flush(pet({ breed: 'Beagle' }));
    expect(await screen.findByRole('heading', { level: 1, name: 'Rex' })).toBeTruthy();
    await flushMembers(http);

    // Edit.
    await userEvent.click(screen.getByRole('link', { name: 'Edit' }));
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'))).flush(pet({ breed: 'Beagle' }));
    const name = await screen.findByLabelText(/^name/i);
    await vi.waitFor(() => expect((name as HTMLInputElement).value).toBe('Rex'));
    await userEvent.clear(name);
    await userEvent.type(name, 'Max');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    const update = await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'));
    expect(update.request.method).toBe('PATCH');
    expect(update.request.body).toMatchObject({ name: 'Max', birthOn: null });
    update.flush(pet({ name: 'Max', breed: 'Beagle' }));
    await vi.waitFor(() => expect(router.url).toBe('/pets/p1'));
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'))).flush(pet({ name: 'Max' }));
    expect(await screen.findByRole('heading', { level: 1, name: 'Max' })).toBeTruthy();
    await flushMembers(http);

    // Archive (asks for confirmation first).
    await userEvent.click(screen.getByRole('button', { name: 'Archive' }));
    await userEvent.click(screen.getByRole('button', { name: 'Yes, archive' }));
    const archive = await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'));
    expect(archive.request.method).toBe('DELETE');
    archive.flush(null, { status: 204, statusText: 'No Content' });
    await vi.waitFor(() => expect(router.url).toBe('/pets'));
    (await vi.waitFor(() => http.expectOne('/api/v1/pets'))).flush({ items: [], page: {} });
    http.verify();
  });

  it('lists pets and includes archived ones on request', async () => {
    const { http } = await start();
    (await vi.waitFor(() => http.expectOne('/api/v1/pets'))).flush({
      items: [pet({ name: 'Rex', breed: 'Beagle' })],
      page: {},
    });
    expect(await screen.findByRole('link', { name: /Rex/ })).toBeTruthy();

    await userEvent.click(screen.getByRole('checkbox', { name: /show archived/i }));
    const again = await vi.waitFor(() =>
      http.expectOne((r) => r.url === '/api/v1/pets' && r.params.get('includeArchived') === 'true'),
    );
    again.flush({
      items: [
        pet({ name: 'Rex' }),
        pet({ id: 'p2', name: 'Tom', archivedAt: '2026-02-01T00:00:00Z' }),
      ],
      page: {},
    });
    expect(await screen.findByText('Archived')).toBeTruthy();
    http.verify();
  });

  it('hides edit and archive from viewers', async () => {
    const { http } = await start();
    (await vi.waitFor(() => http.expectOne('/api/v1/pets'))).flush({
      items: [pet({ role: PetRole.Viewer })],
      page: {},
    });
    await userEvent.click(await screen.findByRole('link', { name: /Rex/ }));
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'))).flush(
      pet({ role: PetRole.Viewer }),
    );
    expect(await screen.findByRole('heading', { level: 1, name: 'Rex' })).toBeTruthy();
    await flushMembers(http, false);
    expect(screen.queryByRole('link', { name: 'Edit' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Archive' })).toBeNull();
  });
});
