import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  model,
  OnInit,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { Clinic } from '../../api/model/clinic';
import { Vet } from '../../api/model/vet';
import { problemMessage } from '../../core/auth/problem-message';
import { ClinicDirectory } from './clinic-directory';

/**
 * Clinic and vet selects for the visit form (BR-15, BR-76). The vet list only offers vets of the
 * chosen clinic. Two-way bind `[(clinicId)]` and `[(vetId)]`; empty string means "none".
 */
@Component({
  selector: 'app-clinic-vet-picker',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink],
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: var(--piv-space-2);
    }
    label {
      font-size: var(--piv-text-sm);
      color: var(--piv-muted);
    }
    select {
      font: inherit;
      color: var(--piv-ink);
      background: var(--piv-surface);
      border: 1px solid var(--piv-line-strong);
      border-radius: var(--piv-radius-sm);
      padding: var(--piv-space-2) var(--piv-space-3);
    }
  `,
  template: `
    <label for="visit-clinic">Clinic</label>
    <select id="visit-clinic" [value]="clinicId()" (change)="pickClinic($any($event.target).value)">
      <option value="">No clinic</option>
      @for (c of clinics(); track c.id) {
        <option [value]="c.id" [selected]="c.id === clinicId()">{{ c.name }}</option>
      }
    </select>
    <label for="visit-vet">Vet</label>
    <select
      id="visit-vet"
      [value]="vetId()"
      [disabled]="!clinicId()"
      (change)="vetId.set($any($event.target).value)"
    >
      <option value="">No vet</option>
      @for (v of vetsOfClinic(); track v.id) {
        <option [value]="v.id" [selected]="v.id === vetId()">{{ v.name }}</option>
      }
    </select>
    @if (error()) {
      <p class="piv-error" role="alert">{{ error() }}</p>
    }
    <a class="piv-link" routerLink="/account/clinics">Manage clinics and vets</a>
  `,
})
export class ClinicVetPicker implements OnInit {
  private readonly directory = inject(ClinicDirectory);

  readonly clinicId = model('');
  readonly vetId = model('');
  protected readonly clinics = signal<Clinic[]>([]);
  protected readonly vets = signal<Vet[]>([]);
  protected readonly error = signal('');
  protected readonly vetsOfClinic = computed(() =>
    this.vets().filter((v) => v.clinicId === this.clinicId()),
  );

  ngOnInit(): void {
    this.directory.clinics().subscribe({
      next: (c) => this.clinics.set(c),
      error: (e: unknown) => this.error.set(problemMessage(e, 'Could not load clinics.')),
    });
    this.directory.vets().subscribe({
      next: (v) => this.vets.set(v),
      error: (e: unknown) => this.error.set(problemMessage(e, 'Could not load vets.')),
    });
  }

  protected pickClinic(id: string): void {
    this.clinicId.set(id);
    this.vetId.set(''); // a vet belongs to one clinic (BR-14, BR-76)
  }
}
