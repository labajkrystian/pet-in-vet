import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { render, screen } from '@testing-library/angular';
import { provideApi } from '../../api/provide-api';
import { chartPoints, dueState } from './health-logic';
import { PetHealthPage } from './pet-health-page';

const T = '2026-01-01T00:00:00Z';
const base = { petId: 'p1', createdBy: 'u', updatedBy: 'u', createdAt: T, updatedAt: T };

describe('health logic', () => {
  it('classifies due dates', () => {
    expect(dueState(undefined, '2026-06-10')).toBe('none');
    expect(dueState('2026-06-09', '2026-06-10')).toBe('overdue');
    expect(dueState('2026-06-10', '2026-06-10')).toBe('soon');
    expect(dueState('2026-06-17', '2026-06-10')).toBe('soon');
    expect(dueState('2026-06-18', '2026-06-10')).toBe('ok');
  });

  it('maps entries oldest first', () => {
    const pts = chartPoints([
      { measuredOn: '2026-02-01', weightGrams: 5000 },
      { measuredOn: '2026-01-01', weightGrams: 4000 },
    ]);
    expect(pts[0].label).toBe('2026-01-01: 4.0 kg');
    expect(pts[0].x).toBeLessThan(pts[1].x);
  });
});

describe('PetHealthPage', () => {
  it('renders the weight chart and highlights due vaccines', async () => {
    await render(PetHealthPage, {
      inputs: { petId: 'p1' },
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting(), provideApi('')],
    });
    const http = TestBed.inject(HttpTestingController);
    http
      .expectOne((r) => r.url === '/api/v1/pets/p1/vaccinations')
      .flush({
        items: [
          { ...base, id: 'v1', vaccine: 'Rabies', givenOn: '2020-01-01', batchNumber: '', nextDueOn: '2020-02-01' },
          { ...base, id: 'v2', vaccine: 'Distemper', givenOn: '2020-01-01', batchNumber: 'B1', nextDueOn: '2999-01-01' },
        ],
        page: { limit: 100 },
      });
    http
      .expectOne((r) => r.url === '/api/v1/pets/p1/weights')
      .flush({
        items: [
          { ...base, id: 'w2', measuredOn: '2026-02-01', weightGrams: 5000 },
          { ...base, id: 'w1', measuredOn: '2026-01-01', weightGrams: 4000 },
        ],
        page: { limit: 100 },
      });
    expect(await screen.findByRole('img', { name: /Weight over time, 2 entries/ })).toBeTruthy();
    expect(document.querySelectorAll('circle').length).toBe(2);
    expect(screen.getByText('Overdue')).toBeTruthy();
    expect(document.querySelector('[data-due="overdue"]')?.textContent).toContain('Rabies');
    expect(document.querySelector('[data-due="ok"]')?.textContent).toContain('Distemper');
  });
});
