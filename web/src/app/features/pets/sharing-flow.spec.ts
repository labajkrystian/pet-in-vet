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

const T = '2026-01-01T00:00:00Z';
const pet = {
  id: 'p1',
  name: 'Rex',
  species: 'dog',
  breed: '',
  sex: 'unknown',
  microchip: '',
  allergies: '',
  chronicConditions: '',
  role: 'viewer',
  createdBy: 'u1',
  updatedBy: 'u1',
  createdAt: T,
  updatedAt: T,
};

async function start(user: { id: string; email: string; displayName: string }, url: string) {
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
  const nav = view.navigate(url);
  (await vi.waitFor(() => http.expectOne('/api/v1/auth/refresh'))).flush({
    accessToken: 't',
    expiresIn: 900,
    user,
  });
  await nav;
  return { http, router };
}

describe('sharing', () => {
  it('second user accepts an invite and sees the pet', async () => {
    const { http, router } = await start(
      { id: 'u2', email: 'bob@example.com', displayName: 'Bob' },
      '/accept-invite?token=abc',
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Accept invite' }));
    const accept = await vi.waitFor(() => http.expectOne('/api/v1/invites/abc/accept'));
    expect(accept.request.method).toBe('POST');
    accept.flush(pet);
    await vi.waitFor(() => expect(router.url).toBe('/pets/p1'));
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'))).flush(pet);
    expect(await screen.findByRole('heading', { level: 1, name: 'Rex' })).toBeTruthy();
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/members'))).flush({
      items: [
        {
          userId: 'u2',
          email: 'bob@example.com',
          displayName: 'Bob',
          role: 'viewer',
          createdAt: T,
        },
      ],
      page: {},
    });
    expect(await screen.findByText(/Bob/)).toBeTruthy();
  });

  it('shows the API error for an expired invite', async () => {
    const { http } = await start(
      { id: 'u2', email: 'bob@example.com', displayName: 'Bob' },
      '/accept-invite?token=old',
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Accept invite' }));
    (await vi.waitFor(() => http.expectOne('/api/v1/invites/old/accept'))).flush(
      { type: 'about:blank', title: 'Gone', status: 410, detail: 'This invite has expired.' },
      { status: 410, statusText: 'Gone' },
    );
    expect(await screen.findByText('This invite has expired.')).toBeTruthy();
  });

  it('owner invites by email with a role and revokes an invite', async () => {
    const { http } = await start(
      { id: 'u1', email: 'ola@example.com', displayName: 'Ola' },
      '/pets/p1',
    );
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1'))).flush({ ...pet, role: 'owner' });
    const members = {
      items: [
        { userId: 'u1', email: 'ola@example.com', displayName: 'Ola', role: 'owner', createdAt: T },
      ],
      page: {},
    };
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/members'))).flush(members);
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/invites'))).flush({
      items: [],
      page: {},
    });

    await userEvent.type(await screen.findByLabelText('Invite by email'), 'bob@example.com');
    await userEvent.selectOptions(screen.getByLabelText('Role'), 'editor');
    await userEvent.click(screen.getByRole('button', { name: 'Send invite' }));
    const post = await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/members'));
    expect(post.request.method).toBe('POST');
    expect(post.request.body).toEqual({ email: 'bob@example.com', role: 'editor' });
    const invite = {
      id: 'i1',
      email: 'bob@example.com',
      role: 'editor',
      expiresAt: '2026-02-01T00:00:00Z',
      createdAt: T,
    };
    post.flush(invite, { status: 201, statusText: 'Created' });
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/members'))).flush(members);
    (await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/invites'))).flush({
      items: [invite],
      page: {},
    });
    await userEvent.click(
      await screen.findByRole('button', { name: /Revoke invite for bob@example.com/ }),
    );
    const del = await vi.waitFor(() => http.expectOne('/api/v1/pets/p1/invites/i1'));
    expect(del.request.method).toBe('DELETE');
  });
});
