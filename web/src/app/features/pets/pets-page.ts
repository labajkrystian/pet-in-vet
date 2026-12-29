import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { RouterLink } from '@angular/router';
import { PetsService } from '../../api/api/pets.service';
import { Pet } from '../../api/model/pet';
import { problemMessage } from '../../core/auth/problem-message';
import { EmptyState, Skeleton } from '../../shared/ui/ui';
import { petInitial } from './pet-initial';

@Component({
  selector: 'app-pets-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, MatButtonModule, MatCheckboxModule, EmptyState, Skeleton],
  styleUrl: './pets.scss',
  template: `
    <div class="header">
      <h1>Pets</h1>
      <a mat-flat-button routerLink="new">Add pet</a>
    </div>
    <mat-checkbox [checked]="includeArchived()" (change)="toggleArchived($event.checked)">
      Show archived pets
    </mat-checkbox>

    @if (error()) {
      <p class="error" role="alert">{{ error() }}</p>
    }
    @if (!loaded() && !error()) {
      <ul class="pet-list" aria-busy="true" aria-label="Loading pets">
        @for (n of skeletonRows; track n) {
          <li class="skeleton-card">
            <app-skeleton width="3rem" height="3rem" [circle]="true" />
            <div class="skeleton-lines">
              <app-skeleton width="40%" height="1rem" />
              <app-skeleton width="25%" height="0.8rem" />
            </div>
          </li>
        }
      </ul>
    }
    @if (loaded() && pets().length === 0 && !error()) {
      <app-empty-state
        title="Your pets will live here"
        text="No pets yet. Add your first pet to start its vet history."
        image="landing/owner-pets.webp"
      />

    }
    <ul class="pet-list">
      @for (pet of pets(); track pet.id) {
        <li>
          <a class="pet-card" [routerLink]="[pet.id]">
            <span class="avatar" aria-hidden="true">{{ initial(pet.name) }}</span>
            <span>
              <span class="pet-name">{{ pet.name }}</span>
              <span class="muted">{{ pet.species }}{{ pet.breed ? ' · ' + pet.breed : '' }}</span>
            </span>
            @if (pet.archivedAt) {
              <span class="badge muted">Archived</span>
            }
          </a>
        </li>
      }
    </ul>
    @if (nextCursor()) {
      <button mat-stroked-button type="button" [disabled]="busy()" (click)="load(false)">
        Load more
      </button>
    }
  `,
})
export class PetsPage {
  private readonly api = inject(PetsService);

  protected readonly pets = signal<Pet[]>([]);
  protected readonly nextCursor = signal<string | undefined>(undefined);
  protected readonly includeArchived = signal(false);
  protected readonly loaded = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly initial = petInitial;
  protected readonly skeletonRows = [1, 2, 3];

  constructor() {
    this.load(true);
  }

  protected toggleArchived(value: boolean): void {
    this.includeArchived.set(value);
    this.load(true);
  }

  protected load(reset: boolean): void {
    this.busy.set(true);
    this.error.set('');
    this.api
      .listPets({
        includeArchived: this.includeArchived() || undefined,
        cursor: reset ? undefined : this.nextCursor(),
      })
      .subscribe({
        next: (res) => {
          this.pets.update((current) => (reset ? res.items : [...current, ...res.items]));
          this.nextCursor.set(res.page.nextCursor ?? undefined);
          this.loaded.set(true);
          this.busy.set(false);
        },
        error: (err: unknown) => {
          this.busy.set(false);
          this.error.set(problemMessage(err, 'Could not load your pets. Please try again.'));
        },
      });
  }
}
