import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import {
  AbstractControl,
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  ValidationErrors,
  Validators,
} from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { Router, RouterLink } from '@angular/router';
import { PetsService } from '../../api/api/pets.service';
import { Pet } from '../../api/model/pet';
import { PetCreate } from '../../api/model/pet-create';
import { PetSex } from '../../api/model/pet-sex';
import { PetUpdate } from '../../api/model/pet-update';
import { problemMessage } from '../../core/auth/problem-message';

/** Local date as YYYY-MM-DD (birth dates carry no time zone, BR-33). */
function today(): string {
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function notInFuture(control: AbstractControl<string>): ValidationErrors | null {
  return control.value && control.value > today() ? { future: true } : null;
}

/** Create (`/pets/new`) and edit (`/pets/:petId/edit`) form; limits from BR-55. */
@Component({
  selector: 'app-pet-form-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  styleUrl: './pets.scss',
  template: `
    <h1>{{ petId() ? 'Edit pet' : 'Add pet' }}</h1>
    @if (loading()) {
      <p>Loading…</p>
    } @else {
      <form [formGroup]="form" (ngSubmit)="submit()" novalidate>
        <mat-form-field appearance="outline">
          <mat-label>Name</mat-label>
          <input matInput formControlName="name" maxlength="100" required />
          @if (form.controls.name.touched && form.controls.name.invalid) {
            <mat-error>Enter the pet's name.</mat-error>
          }
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Species</mat-label>
          <input matInput formControlName="species" maxlength="50" required />
          @if (form.controls.species.touched && form.controls.species.invalid) {
            <mat-error>Enter the species, for example dog or cat.</mat-error>
          }
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Breed</mat-label>
          <input matInput formControlName="breed" maxlength="100" />
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Sex</mat-label>
          <mat-select formControlName="sex">
            <mat-option value="unknown">Unknown</mat-option>
            <mat-option value="male">Male</mat-option>
            <mat-option value="female">Female</mat-option>
          </mat-select>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Birth date</mat-label>
          <input matInput type="date" formControlName="birthOn" [max]="maxDate" />
          @if (form.controls.birthOn.invalid) {
            <mat-error>Birth date cannot be in the future.</mat-error>
          }
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Microchip</mat-label>
          <input matInput formControlName="microchip" maxlength="50" />
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Allergies</mat-label>
          <textarea matInput formControlName="allergies" maxlength="2000" rows="3"></textarea>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Chronic conditions</mat-label>
          <textarea
            matInput
            formControlName="chronicConditions"
            maxlength="2000"
            rows="3"
          ></textarea>
        </mat-form-field>
        @if (error()) {
          <p class="error" role="alert">{{ error() }}</p>
        }
        <div class="actions">
          <button mat-flat-button type="submit" [disabled]="busy()">Save</button>
          <a mat-button [routerLink]="petId() ? ['/pets', petId()] : ['/pets']">Cancel</a>
        </div>
      </form>
    }
  `,
})
export class PetFormPage implements OnInit {
  private readonly api = inject(PetsService);
  private readonly router = inject(Router);

  /** Bound from the `:petId` route parameter; absent when creating. */
  readonly petId = input<string | undefined>();

  protected readonly maxDate = today();
  protected readonly loading = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected readonly form = new FormGroup({
    name: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.maxLength(100)],
    }),
    species: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.maxLength(50)],
    }),
    breed: new FormControl('', { nonNullable: true, validators: [Validators.maxLength(100)] }),
    sex: new FormControl<PetSex>(PetSex.Unknown, { nonNullable: true }),
    birthOn: new FormControl('', { nonNullable: true, validators: [notInFuture] }),
    microchip: new FormControl('', { nonNullable: true, validators: [Validators.maxLength(50)] }),
    allergies: new FormControl('', { nonNullable: true, validators: [Validators.maxLength(2000)] }),
    chronicConditions: new FormControl('', {
      nonNullable: true,
      validators: [Validators.maxLength(2000)],
    }),
  });

  ngOnInit(): void {
    const id = this.petId();
    if (!id) return;
    this.loading.set(true);
    this.api.getPet({ petId: id }).subscribe({
      next: (pet) => {
        this.form.setValue({
          name: pet.name,
          species: pet.species,
          breed: pet.breed,
          sex: pet.sex,
          birthOn: pet.birthOn ?? '',
          microchip: pet.microchip,
          allergies: pet.allergies,
          chronicConditions: pet.chronicConditions,
        });
        this.loading.set(false);
      },
      error: (err: unknown) => {
        this.loading.set(false);
        this.error.set(problemMessage(err, 'Could not load this pet.'));
      },
    });
  }

  protected submit(): void {
    if (this.form.invalid) {
      this.form.markAllAsTouched();
      return;
    }
    this.busy.set(true);
    this.error.set('');
    const v = this.form.getRawValue();
    const id = this.petId();
    const observer = {
      next: (pet: Pet) => void this.router.navigate(['/pets', pet.id]),
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(problemMessage(err, 'Could not save the pet. Please try again.'));
      },
    };
    if (id) {
      const petUpdate: PetUpdate = {
        name: v.name.trim(),
        species: v.species.trim(),
        breed: v.breed.trim(),
        sex: v.sex,
        birthOn: v.birthOn || null,
        microchip: v.microchip.trim(),
        allergies: v.allergies.trim(),
        chronicConditions: v.chronicConditions.trim(),
      };
      this.api.updatePet({ petId: id, petUpdate }).subscribe(observer);
    } else {
      const petCreate: PetCreate = {
        name: v.name.trim(),
        species: v.species.trim(),
        breed: v.breed.trim(),
        sex: v.sex,
        microchip: v.microchip.trim(),
        allergies: v.allergies.trim(),
        chronicConditions: v.chronicConditions.trim(),
        ...(v.birthOn ? { birthOn: v.birthOn } : {}),
      };
      this.api.createPet({ petCreate }).subscribe(observer);
    }
  }
}
