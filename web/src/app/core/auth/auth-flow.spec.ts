import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { App } from '../../app';
import { routes } from '../../app.routes';
import { provideApi } from '../../api/provide-api';
import { authInterceptor } from './auth.interceptor';
import { Session } from './session';

const user = { id: '1', email: 'ola@example.com', displayName: 'Ola' };
const session = (token: string) => ({ accessToken: token, expiresIn: 900, user });

describe('auth flow (sign up, log out, log in)', () => {
  async function start() {
    const view = await render(App, {
      providers: [
        provideRouter(routes),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
        provideApi(''),
      ],
    });
    const http = TestBed.inject(HttpTestingController);
    const router = TestBed.inject(Router);
    return { view, http, router };
  }

  it('registers, reaches the app, logs out and logs back in', async () => {
    const { view, http, router } = await start();
    const nav = view.navigate('/pets');

    // Guard tries to resume a session from the cookie; there is none.
    const refresh = await vi.waitFor(() => http.expectOne('/api/v1/auth/refresh'));
    refresh.flush({ title: 'x', status: 401 }, { status: 401, statusText: 'Unauthorized' });
    await nav;
    expect(router.url).toBe('/login?returnUrl=%2Fpets');

    // Go to sign up and create the account.
    await userEvent.click(await screen.findByRole('link', { name: 'Sign up' }));
    await userEvent.type(await screen.findByLabelText(/display name/i), 'Ola');
    await userEvent.type(screen.getByLabelText(/email/i), 'ola@example.com');
    await userEvent.type(screen.getByLabelText(/password/i), 'correct horse battery');
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }));

    const reg = await vi.waitFor(() => http.expectOne('/api/v1/auth/register'));
    expect(reg.request.withCredentials).toBe(true);
    expect(reg.request.body).toEqual({
      email: 'ola@example.com',
      password: 'correct horse battery',
      displayName: 'Ola',
    });
    reg.flush(session('token-1'));
    expect(await screen.findByRole('heading', { level: 1, name: 'Pets' })).toBeTruthy();
    expect(router.url).toBe('/pets');

    // Log out: server call, then back to /login; /pets is guarded again.
    await userEvent.click(screen.getByRole('button', { name: /log out/i }));
    http.expectOne('/api/v1/auth/logout').flush(null, { status: 204, statusText: 'No Content' });
    expect(await screen.findByRole('heading', { level: 1, name: 'Log in' })).toBeTruthy();
    expect(TestBed.inject(Session).isAuthenticated()).toBe(false);

    // Log in again.
    await userEvent.type(screen.getByLabelText(/email/i), 'ola@example.com');
    await userEvent.type(screen.getByLabelText(/password/i), 'correct horse battery');
    await userEvent.click(screen.getByRole('button', { name: 'Log in' }));
    http.expectOne('/api/v1/auth/login').flush(session('token-2'));
    expect(await screen.findByRole('heading', { level: 1, name: 'Pets' })).toBeTruthy();
    // The pet list loads on each visit to /pets; answer those, then nothing else may be pending.
    http.match('/api/v1/pets').forEach((r) => r.flush({ items: [], page: {} }));
    http.verify();
  });

  it('shows the same message for a failed login and stays on the page', async () => {
    const { view, http, router } = await start();
    const nav = view.navigate('/login');
    const refresh = await vi.waitFor(() => http.expectOne('/api/v1/auth/refresh'));
    refresh.flush(null, { status: 401, statusText: 'Unauthorized' });
    await nav;

    await userEvent.type(await screen.findByLabelText(/email/i), 'ola@example.com');
    await userEvent.type(screen.getByLabelText(/password/i), 'wrong');
    await userEvent.click(screen.getByRole('button', { name: 'Log in' }));
    http.expectOne('/api/v1/auth/login').flush(
      { type: 'about:blank', title: 'Unauthorized', status: 401, detail: 'Invalid email or password.' },
      { status: 401, statusText: 'Unauthorized' },
    );
    expect((await screen.findByRole('alert')).textContent).toContain('Invalid email or password.');
    expect(router.url).toBe('/login');
  });
});

describe('authInterceptor', () => {
  function setup() {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
        provideApi(''),
      ],
    });
    return {
      http: TestBed.inject(HttpTestingController),
      client: TestBed.inject(HttpClient),
      session: TestBed.inject(Session),
    };
  }

  it('adds the access token, refreshes once on 401 and retries the request', async () => {
    const { http, client, session: s } = setup();
    s.login('ola@example.com', 'pw').subscribe();
    http.expectOne('/api/v1/auth/login').flush(session('old'));

    const results: unknown[] = [];
    client.get('/api/v1/pets').subscribe((r) => results.push(r));
    client.get('/api/v1/other').subscribe((r) => results.push(r));

    const first = http.expectOne('/api/v1/pets');
    const second = http.expectOne('/api/v1/other');
    expect(first.request.headers.get('Authorization')).toBe('Bearer old');
    first.flush(null, { status: 401, statusText: 'Unauthorized' });
    second.flush(null, { status: 401, statusText: 'Unauthorized' });

    // Both 401s share a single refresh call.
    const refresh = http.expectOne('/api/v1/auth/refresh');
    expect(refresh.request.withCredentials).toBe(true);
    expect(refresh.request.headers.has('Authorization')).toBe(false);
    refresh.flush(session('new'));

    const retryA = http.expectOne('/api/v1/pets');
    const retryB = http.expectOne('/api/v1/other');
    expect(retryA.request.headers.get('Authorization')).toBe('Bearer new');
    retryA.flush(['pet']);
    retryB.flush(['other']);
    expect(results).toEqual([['pet'], ['other']]);
    http.verify();
  });

  it('forgets the session and goes to /login when the refresh fails', async () => {
    const { http, client, session: s } = setup();
    const router = TestBed.inject(Router);
    const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
    s.login('ola@example.com', 'pw').subscribe();
    http.expectOne('/api/v1/auth/login').flush(session('old'));

    let failed = false;
    client.get('/api/v1/pets').subscribe({ error: () => (failed = true) });
    http.expectOne('/api/v1/pets').flush(null, { status: 401, statusText: 'Unauthorized' });
    http.expectOne('/api/v1/auth/refresh').flush(null, { status: 401, statusText: 'Unauthorized' });

    expect(failed).toBe(true);
    expect(s.isAuthenticated()).toBe(false);
    expect(navigate).toHaveBeenCalledWith(['/login'], expect.anything());
  });

  it('never stores tokens in web storage', () => {
    const { http, session: s } = setup();
    s.login('ola@example.com', 'pw').subscribe();
    http.expectOne('/api/v1/auth/login').flush(session('secret-token'));
    expect(JSON.stringify({ ...localStorage })).not.toContain('secret-token');
    expect(JSON.stringify({ ...sessionStorage })).not.toContain('secret-token');
  });
});
