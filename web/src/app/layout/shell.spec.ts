import { BreakpointObserver } from '@angular/cdk/layout';
import { Component, signal } from '@angular/core';
import { Router } from '@angular/router';
import { render, screen, within } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { of } from 'rxjs';
import { Session } from '../core/auth/session';
import { NAV_ITEMS } from './nav-items';
import { Shell } from './shell';

@Component({ template: '<h1>Stub page</h1>' })
class StubPage {}

const stubRoutes = [
  { path: '', pathMatch: 'full' as const, redirectTo: 'pets' },
  ...NAV_ITEMS.map((item) => ({ path: item.path.slice(1), component: StubPage })),
];

async function renderShell(smallScreen: boolean) {
  const view = await render(Shell, {
    routes: stubRoutes,
    providers: [
      { provide: Session, useValue: { user: signal(null), logout: () => of(undefined) } },
      {
        provide: BreakpointObserver,
        useValue: { observe: () => of({ matches: smallScreen, breakpoints: {} }) },
      },
    ],
  });
  await view.navigate('/pets');
  return view;
}

describe('Shell', () => {
  it('shows the app name and a skip link to the main content', async () => {
    await renderShell(false);
    expect(screen.getByRole('link', { name: 'petInVet home' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Skip to content' }).getAttribute('href')).toBe(
      '#main-content',
    );
    expect(screen.getByRole('main').id).toBe('main-content');
  });

  it('uses a side navigation list on wide screens', async () => {
    const { container } = await renderShell(false);
    expect(container.querySelector('mat-sidenav')).not.toBeNull();
    expect(container.querySelector('.bottom-tabs')).toBeNull();

    const nav = screen.getByRole('navigation', { name: 'Main' });
    const links = within(nav).getAllByRole('link');
    expect(links.map((l) => l.textContent?.trim())).toEqual(
      NAV_ITEMS.map((i) => `${i.icon}${i.label}`),
    );
  });

  it('uses bottom tabs on small screens', async () => {
    const { container } = await renderShell(true);
    expect(container.querySelector('mat-sidenav')).toBeNull();

    const nav = screen.getByRole('navigation', { name: 'Main' });
    expect(nav.classList).toContain('bottom-tabs');
    expect(within(nav).getAllByRole('link')).toHaveLength(NAV_ITEMS.length);
  });

  it.each([false, true])('marks the current tab and navigates on click (small=%s)', async (small) => {
    const { fixture } = await renderShell(small);
    const nav = screen.getByRole('navigation', { name: 'Main' });

    expect(within(nav).getByRole('link', { name: /Pets/ }).getAttribute('aria-current')).toBe('page');
    expect(within(nav).getByRole('link', { name: /Reminders/ }).hasAttribute('aria-current')).toBe(
      false,
    );

    await userEvent.click(within(nav).getByRole('link', { name: /Reminders/ }));
    await fixture.whenStable();

    expect(fixture.debugElement.injector.get(Router).url).toBe('/reminders');
    expect(within(nav).getByRole('link', { name: /Reminders/ }).getAttribute('aria-current')).toBe(
      'page',
    );
  });

  it('keeps every navigation link reachable by keyboard', async () => {
    await renderShell(true);
    const user = userEvent.setup();
    const nav = screen.getByRole('navigation', { name: 'Main' });
    const links = within(nav).getAllByRole('link');

    const focused: Element[] = [];
    for (let i = 0; i < 2 + links.length; i++) {
      await user.tab();
      focused.push(document.activeElement as Element);
    }
    for (const link of links) {
      expect(focused).toContain(link);
    }
  });

  it.each([
    ['click', async (link: HTMLElement) => userEvent.click(link)],
    [
      'Enter key',
      async (link: HTMLElement) => {
        link.focus();
        await userEvent.keyboard('{Enter}');
      },
    ],
  ])('skip link (%s) focuses main without leaving the current route', async (_how, activate) => {
    const view = await renderShell(false);
    await view.navigate('/reminders');
    const router = view.fixture.debugElement.injector.get(Router);
    expect(router.url).toBe('/reminders');

    const skip = screen.getByRole('link', { name: 'Skip to content' });
    let defaultPrevented: boolean | undefined;
    skip.addEventListener('click', (e) =>
      queueMicrotask(() => (defaultPrevented = e.defaultPrevented)),
    );

    await activate(skip);
    await view.fixture.whenStable();

    expect(defaultPrevented).toBe(true);
    expect(router.url).toBe('/reminders');
    expect(document.activeElement).toBe(screen.getByRole('main'));
  });
});
