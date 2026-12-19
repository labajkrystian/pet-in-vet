import { BreakpointObserver } from '@angular/cdk/layout';
import { provideRouter, Router } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import { of } from 'rxjs';
import { App } from './app';
import { routes } from './app.routes';

function wideScreen() {
  return { provide: BreakpointObserver, useValue: { observe: () => of({ matches: false, breakpoints: {} }) } };
}

async function renderAppAt(url: string) {
  const view = await render(App, { providers: [provideRouter(routes), wideScreen()] });
  await view.navigate(url);
  return { ...view, router: view.fixture.debugElement.injector.get(Router) };
}

describe('App routing', () => {
  it('shows the public landing page at the empty path, outside the shell', async () => {
    const { router } = await renderAppAt('/');
    expect(router.url).toBe('/');
    expect(await screen.findByRole('heading', { level: 1, name: /historia zdrowia/i })).toBeTruthy();
    expect(screen.queryByRole('navigation', { name: 'Main' })).toBeNull();
    expect(screen.getAllByRole('link', { name: /otwórz/i })[0].getAttribute('href')).toBe('/pets');
  });

  it.each([
    ['/pets', 'Pets'],
    ['/reminders', 'Reminders'],
    ['/account', 'Account'],
  ])('lazy-loads %s inside the shell', async (url, heading) => {
    await renderAppAt(url);
    expect(await screen.findByRole('heading', { level: 1, name: heading })).toBeTruthy();
    expect(screen.getByRole('navigation', { name: 'Main' })).toBeTruthy();
  });

  it('shows a not-found page for unknown URLs', async () => {
    await renderAppAt('/no-such-page');
    expect(await screen.findByRole('heading', { level: 1, name: 'Page not found' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Go to my pets' }).getAttribute('href')).toBe('/pets');
  });

  it('defines every top-level feature as a lazy route', () => {
    const shell = routes.find((r) => r.children);
    const features = (shell?.children ?? []).filter((r) => r.path && r.path !== '**');
    expect(features.map((r) => r.path)).toEqual(['pets', 'reminders', 'account']);
    for (const route of features) {
      expect(route.loadChildren).toBeTypeOf('function');
      expect(route.component).toBeUndefined();
    }
  });
});
