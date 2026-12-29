import { BreakpointObserver } from '@angular/cdk/layout';
import { signal } from '@angular/core';
import { provideRouter, Router } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import { of } from 'rxjs';
import { App } from './app';
import { routes } from './app.routes';
import { Session } from './core/auth/session';

function fakeSession(authenticated: boolean) {
  const user = signal(authenticated ? { id: '1', email: 'a@b.pl', displayName: 'A' } : null);
  return {
    provide: Session,
    useValue: { user, isAuthenticated: () => user() !== null, restore: async () => undefined },
  };
}

function wideScreen() {
  return {
    provide: BreakpointObserver,
    useValue: { observe: () => of({ matches: false, breakpoints: {} }) },
  };
}

async function renderAppAt(url: string, authenticated = true) {
  const view = await render(App, {
    providers: [provideRouter(routes), wideScreen(), fakeSession(authenticated)],
  });
  await view.navigate(url);
  return { ...view, router: view.fixture.debugElement.injector.get(Router) };
}

describe('App routing', () => {
  it('shows the public landing page at the empty path, outside the shell and without a guard', async () => {
    const { router } = await renderAppAt('/', false);
    expect(router.url).toBe('/');
    expect(
      await screen.findByRole('heading', { level: 1, name: /historia zdrowia/i }),
    ).toBeTruthy();
    expect(screen.queryByRole('navigation', { name: 'Main' })).toBeNull();
    expect(screen.getAllByRole('link', { name: /otwórz/i })[0].getAttribute('href')).toBe('/pets');
  });

  it.each([
    ['/pets', 'Pets'],
    ['/reminders', 'Reminders'],
    ['/account', 'Account'],
  ])('lazy-loads %s inside the shell when signed in', async (url, heading) => {
    await renderAppAt(url);
    expect(await screen.findByRole('heading', { level: 1, name: heading })).toBeTruthy();
    expect(screen.getByRole('navigation', { name: 'Main' })).toBeTruthy();
  });

  it.each(['/pets', '/reminders', '/account'])(
    'redirects %s to /login with a return URL when signed out',
    async (url) => {
      const { router } = await renderAppAt(url, false);
      expect(await screen.findByRole('heading', { level: 1, name: 'Log in' })).toBeTruthy();
      expect(router.url).toBe(`/login?returnUrl=${encodeURIComponent(url)}`);
    },
  );

  it('sends a signed-in user away from /login', async () => {
    const { router } = await renderAppAt('/login');
    expect(router.url).toBe('/pets');
  });

  it('shows a not-found page for unknown URLs', async () => {
    await renderAppAt('/no-such-page');
    expect(await screen.findByRole('heading', { level: 1, name: 'Page not found' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Go to my pets' }).getAttribute('href')).toBe('/pets');
  });

  it('guards only the app features and the invite link, never the landing page', () => {
    const landing = routes.find((r) => r.path === '' && r.pathMatch === 'full');
    expect(landing?.canActivate).toBeUndefined();
    const shell = routes.find((r) => r.children);
    expect(shell?.canActivate).toBeUndefined();
    const features = (shell?.children ?? []).filter((r) => r.path && r.path !== '**');
    expect(features.map((r) => r.path)).toEqual(['pets', 'accept-invite', 'reminders', 'account']);
    for (const route of features) {
      expect(route.canActivate?.length).toBe(1);
      expect(route.loadChildren).toBeTypeOf('function');
      expect(route.component).toBeUndefined();
    }
  });
});
