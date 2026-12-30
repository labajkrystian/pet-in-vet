import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, withComponentInputBinding } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { provideApi } from '../../api/provide-api';
import { App } from '../../app';
import { routes } from '../../app.routes';
import { authInterceptor } from '../../core/auth/auth.interceptor';

const user = { id: 'u1', email: 'ola@example.com', displayName: 'Ola' };
const T = '2026-01-01T00:00:00Z';
const members = {
  items: [
    { userId: 'u1', email: 'ola@example.com', displayName: 'Ola', role: 'owner', createdAt: T },
    { userId: 'u2', email: 'ben@example.com', displayName: 'Ben', role: 'editor', createdAt: T },
  ],
  page: {},
};
const tl = (req: { url: string }) => req.url === '/api/v1/pets/p1/timeline';

async function open() {
  const view = await render(App, {
    providers: [
      provideRouter(routes, withComponentInputBinding()),
      provideHttpClient(withInterceptors([authInterceptor])),
      provideHttpClientTesting(),
      provideApi(''),
    ],
  });
  const http = TestBed.inject(HttpTestingController);
  const nav = view.navigate('/pets/p1/history');
  (await vi.waitFor(() => http.expectOne('/api/v1/auth/refresh'))).flush({
    accessToken: 't',
    expiresIn: 900,
    user,
  });
  await nav;
  (await vi.waitFor(() => http.expectOne((r) => r.url.endsWith('/members')))).flush(members);
  return http;
}

describe('timeline page', () => {
  it('shows entries from both members, filters, searches and loads more', async () => {
    const http = await open();
    (await vi.waitFor(() => http.expectOne(tl))).flush({
      items: [
        { id: 'a', type: 'visit', occurredOn: '2026-03-02', title: 'Limping', createdBy: 'u1' },
        { id: 'b', type: 'weight', occurredOn: '2026-03-01', title: 'Weight', createdBy: 'u2' },
      ],
      page: { nextCursor: 'c1' },
    });
    expect(await screen.findByText('Added by Ola')).toBeTruthy();
    expect(await screen.findByText('Added by Ben')).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Load more' }));
    const more = await vi.waitFor(() => http.expectOne(tl));
    expect(more.request.params.get('cursor')).toBe('c1');
    more.flush({
      items: [
        {
          id: 'c',
          type: 'vaccination',
          occurredOn: '2026-02-01',
          title: 'Rabies',
          createdBy: 'u2',
        },
      ],
      page: {},
    });
    expect(await screen.findByText('Rabies')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull();

    await userEvent.click(screen.getByLabelText('vaccination'));
    const byType = await vi.waitFor(() => http.expectOne(tl));
    expect(byType.request.params.get('type')).toBe('vaccination');
    byType.flush({ items: [], page: {} });

    await userEvent.type(screen.getByLabelText('Search'), 'rab');
    await userEvent.type(screen.getByLabelText('From'), '2026-01-01');
    await userEvent.click(screen.getByRole('button', { name: 'Apply' }));
    const q = await vi.waitFor(() => http.expectOne(tl));
    expect(q.request.params.get('q')).toBe('rab');
    expect(q.request.params.get('from')).toBe('2026-01-01');
    expect(q.request.params.get('type')).toBe('vaccination');
    q.flush({ items: [], page: {} });
    expect(await screen.findByText('Nothing here yet')).toBeTruthy();
  });
});
