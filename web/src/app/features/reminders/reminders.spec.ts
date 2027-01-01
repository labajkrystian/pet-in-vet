import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { render, screen } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { provideApi } from '../../api/provide-api';
import { RemindersPage } from './reminders-page';

const reminder = (id: string, dueOn: string, title: string) => ({
  id,
  petId: 'p1',
  petName: 'Rex',
  kind: 'vaccination',
  dueOn,
  title,
  dismissed: false,
  createdAt: '2026-01-01T00:00:00Z',
});

async function setup(items: unknown[]) {
  await render(RemindersPage, {
    providers: [provideHttpClient(), provideHttpClientTesting(), provideApi('')],
  });
  const http = TestBed.inject(HttpTestingController);
  (await vi.waitFor(() => http.expectOne((r) => r.url === '/api/v1/reminders'))).flush({
    items,
    page: { limit: 20 },
  });
  return http;
}

const two = [reminder('r1', '2000-01-01', 'Rabies'), reminder('r2', '2999-01-01', 'Booster')];

describe('reminders page', () => {
  it('lists reminders and marks overdue ones', async () => {
    await setup(two);
    expect(await screen.findByText('Vaccination: Rabies')).toBeTruthy();
    expect(screen.getByText(/Overdue since/)).toBeTruthy();
    expect(screen.getByText('Vaccination: Booster')).toBeTruthy();
  });

  it('dismisses a reminder and removes it from the list', async () => {
    const http = await setup(two);
    await userEvent.click(
      await screen.findByRole('button', { name: 'Dismiss Vaccination: Rabies' }),
    );
    const req = http.expectOne('/api/v1/reminders/r1');
    expect(req.request.method).toBe('PATCH');
    expect(req.request.body).toEqual({ dismissed: true });
    req.flush({ ...reminder('r1', '2000-01-01', 'Rabies'), dismissed: true });
    await vi.waitFor(() => expect(screen.queryByText('Vaccination: Rabies')).toBeNull());
    expect(screen.getByText('Vaccination: Booster')).toBeTruthy();
  });

  it('snoozes a reminder with a future timestamp', async () => {
    const http = await setup(two);
    await userEvent.click(
      await screen.findByRole('button', { name: 'Snooze Vaccination: Booster for a week' }),
    );
    const req = http.expectOne('/api/v1/reminders/r2');
    expect(new Date(req.request.body.snoozedUntil).getTime()).toBeGreaterThan(Date.now());
    req.flush(reminder('r2', '2999-01-01', 'Booster'));
    await vi.waitFor(() => expect(screen.queryByText('Vaccination: Booster')).toBeNull());
  });

  it('shows the empty state when nothing is due', async () => {
    await setup([]);
    expect(await screen.findByText('Nothing due yet')).toBeTruthy();
  });
});
