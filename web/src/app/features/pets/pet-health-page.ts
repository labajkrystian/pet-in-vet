import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { EMPTY, expand, map, Observable, reduce } from 'rxjs';
import { VaccinationList } from '../../api/model/vaccination-list';
import { WeightEntryList } from '../../api/model/weight-entry-list';
import { VaccinationsService } from '../../api/api/vaccinations.service';
import { WeightsService } from '../../api/api/weights.service';
import { Vaccination } from '../../api/model/vaccination';
import { WeightEntry } from '../../api/model/weight-entry';
import { problemMessage } from '../../core/auth/problem-message';
import { Card, EmptyState, Skeleton } from '../../shared/ui/ui';
import { CHART_H, CHART_W, chartPoints, dueState, formatKg, todayIso } from './health-logic';

@Component({
  selector: 'app-pet-health-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, Card, EmptyState, Skeleton],
  styleUrl: './pet-health.scss',
  template: `
    <a class="back" [routerLink]="['/pets', petId()]">← Back to pet</a>
    <h1>Health</h1>
    @if (error()) {
      <p class="piv-error" role="alert">{{ error() }}</p>
    }

    <h2>Vaccinations</h2>
    @if (!vaccinations()) {
      <div aria-busy="true" aria-label="Loading vaccinations"><app-skeleton height="4rem" /></div>
    } @else if (!vaccinations()!.length) {
      <app-empty-state
        title="No vaccinations yet"
        text="Recorded vaccines and their next due dates show up here."
      />
    } @else {
      <ul class="vaccines">
        @for (v of vaccinations(); track v.id) {
          <li class="vaccine" [attr.data-due]="state(v)">
            <app-card>
              <div class="vaccine-row">
                <strong>{{ v.vaccine }}</strong>
                @switch (state(v)) {
                  @case ('overdue') {
                    <span class="badge overdue">Overdue</span>
                  }
                  @case ('soon') {
                    <span class="badge soon">Due soon</span>
                  }
                }
              </div>
              <p class="piv-muted">
                Given {{ v.givenOn }}@if (v.batchNumber) {
                  · batch {{ v.batchNumber }}
                }
              </p>
              @if (v.nextDueOn) {
                <p>
                  Next due: <time [attr.datetime]="v.nextDueOn">{{ v.nextDueOn }}</time>
                </p>
              }
            </app-card>
          </li>
        }
      </ul>
    }

    <h2>Weight</h2>
    @if (!weights()) {
      <div aria-busy="true" aria-label="Loading weight"><app-skeleton height="12rem" /></div>
    } @else if (!weights()!.length) {
      <app-empty-state title="No weight entries yet" text="Weights are shown as a chart over time." />
    } @else {
      <app-card>
        <svg
          class="chart"
          [attr.viewBox]="'0 0 ' + w + ' ' + h"
          role="img"
          [attr.aria-label]="'Weight over time, ' + points().length + ' entries'"
        >
          <polyline class="line" [attr.points]="line()" />
          @for (p of points(); track $index) {
            <circle class="dot" [attr.cx]="p.x" [attr.cy]="p.y" r="4">
              <title>{{ p.label }}</title>
            </circle>
          }
        </svg>
        <p class="piv-muted">Latest: {{ latest() }}</p>
      </app-card>
    }
  `,
})
export class PetHealthPage implements OnInit {
  private readonly vaccApi = inject(VaccinationsService);
  private readonly weightApi = inject(WeightsService);

  readonly petId = input.required<string>();
  protected readonly vaccinations = signal<Vaccination[] | undefined>(undefined);
  protected readonly weights = signal<WeightEntry[] | undefined>(undefined);
  protected readonly error = signal('');
  protected readonly w = CHART_W;
  protected readonly h = CHART_H;
  private readonly today = todayIso();

  protected readonly points = computed(() => chartPoints(this.weights() ?? []));
  protected readonly line = computed(() =>
    this.points()
      .map((p) => `${p.x},${p.y}`)
      .join(' '),
  );
  protected readonly latest = computed(() => {
    const list = [...(this.weights() ?? [])].sort((a, b) => b.measuredOn.localeCompare(a.measuredOn));
    return list.length ? formatKg(list[0].weightGrams) : '';
  });

  ngOnInit(): void {
    const petId = this.petId();
    this.vaccApi
      .listVaccinations({ petId, limit: 100 })
      .pipe(
        expand((r: VaccinationList): Observable<VaccinationList> =>
          r.page.nextCursor
            ? this.vaccApi.listVaccinations({ petId, limit: 100, cursor: r.page.nextCursor })
            : EMPTY,
        ),
        map((r) => r.items),
        reduce((all, items) => [...all, ...items], [] as Vaccination[]),
      )
      .subscribe({
        next: (items) => this.vaccinations.set(items),
        error: (err: unknown) => this.error.set(problemMessage(err, 'Could not load vaccinations.')),
      });
    this.weightApi
      .listWeightEntries({ petId, limit: 100 })
      .pipe(
        expand((r: WeightEntryList): Observable<WeightEntryList> =>
          r.page.nextCursor
            ? this.weightApi.listWeightEntries({ petId, limit: 100, cursor: r.page.nextCursor })
            : EMPTY,
        ),
        map((r) => r.items),
        reduce((all, items) => [...all, ...items], [] as WeightEntry[]),
      )
      .subscribe({
        next: (items) => this.weights.set(items),
        error: (err: unknown) => this.error.set(problemMessage(err, 'Could not load weight entries.')),
      });
  }

  protected state(v: Vaccination) {
    return dueState(v.nextDueOn, this.today);
  }
}
