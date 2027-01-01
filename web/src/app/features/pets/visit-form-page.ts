import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import {
  AbstractControl,
  FormArray,
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  ValidationErrors,
  Validators,
} from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { Router, RouterLink } from '@angular/router';
import { VisitsService } from '../../api/api/visits.service';
import { TreatmentCreate } from '../../api/model/treatment-create';
import { VisitCreate } from '../../api/model/visit-create';
import { VisitType } from '../../api/model/visit-type';
import { problemMessage } from '../../core/auth/problem-message';
import { ClinicVetPicker } from '../clinics/clinic-vet-picker';

/** Local date as YYYY-MM-DD (date-only fields carry no time zone, BR-33). */
function today(): string {
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** Cost as a decimal with up to 2 fraction digits (BR-90). */
const COST_PATTERN = /^\d+([.,]\d{1,2})?$/;

function costFormat(c: AbstractControl<string>): ValidationErrors | null {
  const v = c.value.trim();
  return v && !COST_PATTERN.test(v) ? { cost: true } : null;
}

/** Decimal text to integer minor units without floats (BR-16, BR-90). */
export function toMinor(text: string): number {
  const [whole, frac = ''] = text.trim().replace(',', '.').split('.');
  return Number(whole) * 100 + Number(frac.padEnd(2, '0'));
}

function followUpNotBeforeVisit(group: AbstractControl): ValidationErrors | null {
  const visit = group.get('visitedOn')?.value as string;
  const follow = group.get('followUpOn')?.value as string;
  return visit && follow && follow < visit ? { followUp: true } : null;
}

function endNotBeforeStart(group: AbstractControl): ValidationErrors | null {
  const start = group.get('startOn')?.value as string;
  const end = group.get('endOn')?.value as string;
  return start && end && end < start ? { range: true } : null;
}

const text = (max: number) =>
  new FormControl('', { nonNullable: true, validators: [Validators.maxLength(max)] });

function treatmentGroup() {
  return new FormGroup(
    {
      medication: new FormControl('', {
        nonNullable: true,
        validators: [
          (c: AbstractControl<string>) => (c.value.trim() ? null : { required: true }),
          Validators.maxLength(200),
        ],
      }),
      dosage: text(200),
      frequency: text(200),
      startOn: text(10),
      endOn: text(10),
      instructions: text(2000),
    },
    { validators: [endNotBeforeStart] },
  );
}

/**
 * Log a visit with its treatments (`/pets/:petId/visits/new`). Limits follow BR-74/BR-75, the cost
 * is a decimal stored as minor units with PLN as default currency (BR-90). The visit is created
 * first, then its treatments one by one; a failed treatment leaves the visit saved (BR-91).
 */
@Component({
  selector: 'app-visit-form-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    ClinicVetPicker,
  ],
  styleUrl: './pets.scss',
  styles: `
    .field {
      display: flex;
      flex-direction: column;
      gap: var(--piv-space-1);
      margin-bottom: var(--piv-space-4);
    }
    .field label {
      font-size: var(--piv-text-sm);
      color: var(--piv-muted);
    }
    select {
      font: inherit;
      font-size: 1rem; /* 16px+ stops iOS zooming into the field */
      min-height: 3rem; /* 48px touch target */
      color: var(--piv-ink);
      background: var(--piv-surface);
      border: 1px solid var(--piv-line-strong);
      border-radius: var(--piv-radius-sm);
      padding: var(--piv-space-3);
    }
    /* Save stays reachable by thumb while the long form scrolls; sits above the bottom tabs. */
    .sticky-actions {
      position: sticky;
      bottom: 0;
      z-index: 2;
      margin: var(--piv-space-4) calc(-1 * var(--piv-space-4)) 0;
      padding: var(--piv-space-3) var(--piv-space-4);
      background: var(--piv-surface);
      border-top: 1px solid var(--piv-line);
    }
    .sticky-actions button,
    .sticky-actions a {
      min-height: 3rem;
    }
    @media (min-width: 600px) {
      .sticky-actions {
        margin-inline: 0;
      }
    }
    .field-error {
      color: var(--piv-danger);
      font-size: var(--piv-text-sm);
      margin: 0;
    }
    .row {
      display: grid;
      grid-template-columns: 1fr 6rem;
      gap: var(--piv-space-3);
    }
    fieldset {
      border: 1px solid var(--piv-line);
      border-radius: var(--piv-radius-lg);
      padding: var(--piv-space-4);
      margin: 0 0 var(--piv-space-4);
    }
    legend {
      font-weight: 500;
      padding: 0 var(--piv-space-2);
    }
    details {
      margin-bottom: var(--piv-space-4);
    }
    summary {
      cursor: pointer;
      color: var(--piv-brand);
      font-weight: 500;
      min-height: 3rem;
      display: flex;
      align-items: center;
    }
  `,
  template: `
    <h1>Log a visit</h1>
    <form [formGroup]="form" (ngSubmit)="submit()" novalidate>
      <mat-form-field appearance="outline">
        <mat-label>Date</mat-label>
        <input matInput type="date" formControlName="visitedOn" required />
        @if (form.controls.visitedOn.invalid) {
          <mat-error>Enter the visit date.</mat-error>
        }
      </mat-form-field>
      <div class="field">
        <label for="visit-type">Type</label>
        <select id="visit-type" formControlName="type" aria-required="true">
          <option value="">Choose a type</option>
          @for (t of types; track t.value) {
            <option [value]="t.value">{{ t.label }}</option>
          }
        </select>
        @if (submitted() && form.controls.type.invalid) {
          <p class="field-error" role="alert">Choose the type of visit.</p>
        }
      </div>
      <mat-form-field appearance="outline">
        <mat-label>Reason</mat-label>
        <input matInput formControlName="reason" maxlength="500" />
      </mat-form-field>
      <div class="row">
        <mat-form-field appearance="outline">
          <mat-label>Cost</mat-label>
          <input matInput formControlName="cost" inputmode="decimal" placeholder="0.00" />
          @if (form.controls.cost.invalid) {
            <mat-error>Enter the cost as a number with up to 2 decimals.</mat-error>
          }
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Currency</mat-label>
          <input matInput formControlName="currency" maxlength="3" />
          @if (form.controls.currency.invalid) {
            <mat-error>Use a 3-letter code.</mat-error>
          }
        </mat-form-field>
      </div>

      <fieldset>
        <legend>Treatments</legend>
        @for (t of treatments.controls; track t; let i = $index) {
          <div [formGroup]="t" role="group" [attr.aria-label]="'Treatment ' + (i + 1)">
            <mat-form-field appearance="outline">
              <mat-label>Medication</mat-label>
              <input matInput formControlName="medication" maxlength="200" />
              @if (t.controls.medication.invalid) {
                <mat-error>Enter the medication name.</mat-error>
              }
            </mat-form-field>
            <mat-form-field appearance="outline">
              <mat-label>Dosage</mat-label>
              <input matInput formControlName="dosage" maxlength="200" />
            </mat-form-field>
            <mat-form-field appearance="outline">
              <mat-label>Frequency</mat-label>
              <input matInput formControlName="frequency" maxlength="200" />
            </mat-form-field>
            <mat-form-field appearance="outline">
              <mat-label>Start date</mat-label>
              <input matInput type="date" formControlName="startOn" />
            </mat-form-field>
            <mat-form-field appearance="outline">
              <mat-label>End date</mat-label>
              <input matInput type="date" formControlName="endOn" />
              @if (t.errors?.['range']) {
                <mat-error>The end date cannot be before the start date.</mat-error>
              }
            </mat-form-field>
            <mat-form-field appearance="outline">
              <mat-label>Instructions</mat-label>
              <textarea matInput formControlName="instructions" maxlength="2000" rows="2"></textarea>
            </mat-form-field>
            <button
              mat-button
              type="button"
              [attr.aria-label]="'Remove treatment ' + (i + 1)"
              (click)="treatments.removeAt(i)"
            >
              Remove treatment
            </button>
          </div>
        }
        <button mat-stroked-button type="button" (click)="addTreatment()">Add treatment</button>
      </fieldset>

      <details>
        <summary>More details</summary>
        <app-clinic-vet-picker [(clinicId)]="clinicId" [(vetId)]="vetId" />
        <mat-form-field appearance="outline">
          <mat-label>Diagnosis</mat-label>
          <textarea matInput formControlName="diagnosis" maxlength="2000" rows="2"></textarea>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Notes</mat-label>
          <textarea matInput formControlName="notes" maxlength="5000" rows="3"></textarea>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Follow-up date</mat-label>
          <input matInput type="date" formControlName="followUpOn" />
          @if (form.errors?.['followUp']) {
            <mat-error>The follow-up cannot be before the visit.</mat-error>
          }
        </mat-form-field>
      </details>

      @if (error()) {
        <p class="error" role="alert">{{ error() }}</p>
      }
      <div class="actions sticky-actions">
        <button mat-flat-button type="submit" [disabled]="busy()">Save visit</button>
        <a mat-button [routerLink]="['/pets', petId()]">{{ savedVisitId() ? 'Done' : 'Cancel' }}</a>
      </div>
    </form>
  `,
})
export class VisitFormPage {
  private readonly api = inject(VisitsService);
  private readonly router = inject(Router);

  readonly petId = input.required<string>();

  protected readonly types = [
    { value: VisitType.CheckUp, label: 'Check-up' },
    { value: VisitType.Illness, label: 'Illness' },
    { value: VisitType.Injury, label: 'Injury' },
    { value: VisitType.Surgery, label: 'Surgery' },
    { value: VisitType.Dental, label: 'Dental' },
    { value: VisitType.Emergency, label: 'Emergency' },
  ];
  protected readonly busy = signal(false);
  protected readonly submitted = signal(false);
  protected readonly error = signal('');
  protected readonly clinicId = signal('');
  protected readonly vetId = signal('');
  /** Set once the visit exists, so a retry only posts the treatments still missing (BR-91). */
  protected readonly savedVisitId = signal('');

  protected readonly form = new FormGroup(
    {
      visitedOn: new FormControl(today(), { nonNullable: true, validators: [Validators.required] }),
      type: new FormControl<VisitType | ''>('', {
        nonNullable: true,
        validators: [Validators.required],
      }),
      reason: text(500),
      diagnosis: text(2000),
      notes: text(5000),
      cost: new FormControl('', { nonNullable: true, validators: [costFormat] }),
      currency: new FormControl('PLN', {
        nonNullable: true,
        validators: [Validators.pattern(/^[A-Za-z]{3}$/)],
      }),
      followUpOn: text(10),
    },
    { validators: [followUpNotBeforeVisit] },
  );
  protected readonly treatments = new FormArray<ReturnType<typeof treatmentGroup>>([]);

  protected addTreatment(): void {
    this.treatments.push(treatmentGroup());
  }

  protected submit(): void {
    this.submitted.set(true);
    this.form.markAllAsTouched();
    this.treatments.markAllAsTouched();
    if (this.form.invalid || this.treatments.invalid || this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    if (this.savedVisitId()) {
      this.saveTreatments(this.savedVisitId());
      return;
    }
    this.api.createVisit({ petId: this.petId(), visitCreate: this.visitBody() }).subscribe({
      next: (visit) => {
        this.savedVisitId.set(visit.id);
        this.saveTreatments(visit.id);
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(problemMessage(err, 'Could not save the visit. Please try again.'));
      },
    });
  }

  private visitBody(): VisitCreate {
    const v = this.form.getRawValue();
    const body: VisitCreate = {
      visitedOn: v.visitedOn,
      type: v.type as VisitType,
      reason: v.reason.trim(),
      diagnosis: v.diagnosis.trim(),
      notes: v.notes.trim(),
    };
    if (v.cost.trim()) {
      body.costMinor = toMinor(v.cost);
      body.costCurrency = (v.currency.trim() || 'PLN').toUpperCase();
    }
    if (v.followUpOn) body.followUpOn = v.followUpOn;
    if (this.clinicId()) body.clinicId = this.clinicId();
    if (this.vetId()) body.vetId = this.vetId();
    return body;
  }

  /** Posts the remaining treatments one by one; saved ones leave the form. */
  private saveTreatments(visitId: string): void {
    const next = this.treatments.at(0);
    if (!next) {
      void this.router.navigate(['/pets', this.petId()]);
      return;
    }
    const v = next.getRawValue();
    const treatmentCreate: TreatmentCreate = { medication: v.medication.trim() };
    if (v.dosage.trim()) treatmentCreate.dosage = v.dosage.trim();
    if (v.frequency.trim()) treatmentCreate.frequency = v.frequency.trim();
    if (v.startOn) treatmentCreate.startOn = v.startOn;
    if (v.endOn) treatmentCreate.endOn = v.endOn;
    if (v.instructions.trim()) treatmentCreate.instructions = v.instructions.trim();
    this.api.createTreatment({ petId: this.petId(), visitId, treatmentCreate }).subscribe({
      next: () => {
        this.treatments.removeAt(0);
        this.saveTreatments(visitId);
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(
          `The visit was saved, but a treatment could not be: ${problemMessage(err, 'please try again.')} Fix it and save again.`,
        );
      },
    });
  }
}
