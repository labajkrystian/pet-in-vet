import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { Router, RouterLink } from '@angular/router';
import { PetsService } from '../../api/api/pets.service';
import { Pet } from '../../api/model/pet';
import { PetRole } from '../../api/model/pet-role';
import { problemMessage } from '../../core/auth/problem-message';
import { DocumentsPanel } from './documents-panel';
import { MembersPanel } from './members-panel';
import { Card, Skeleton } from '../../shared/ui/ui';
import { petInitial } from './pet-initial';

@Component({
  selector: 'app-pet-profile-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, MatButtonModule, MembersPanel, DocumentsPanel, Card, Skeleton],
  styleUrl: './pets.scss',
  template: `
    <a class="back" routerLink="/pets">← All pets</a>
    @if (error()) {
      <p class="error" role="alert">{{ error() }}</p>
    }
    @if (!pet() && !error()) {
      <div class="profile-top" aria-busy="true" aria-label="Loading pet">
        <app-skeleton width="50%" height="2rem" />
        <app-skeleton width="5rem" height="5rem" [circle]="true" />
      </div>
      <app-skeleton height="10rem" />
    }
    @if (pet(); as p) {
      <div class="profile-top">
        <h1>{{ p.name }}</h1>
        <span class="avatar large" aria-hidden="true">{{ initial(p.name) }}</span>
      </div>
      @if (p.archivedAt) {
        <p class="muted">This pet is archived. Its history is kept.</p>
      }
      <app-card>
      <dl>
        <dt>Species</dt>
        <dd>{{ p.species }}</dd>
        @if (p.breed) {
          <dt>Breed</dt>
          <dd>{{ p.breed }}</dd>
        }
        <dt>Sex</dt>
        <dd>{{ p.sex }}</dd>
        @if (p.birthOn) {
          <dt>Birth date</dt>
          <dd>{{ p.birthOn }}</dd>
        }
        @if (p.microchip) {
          <dt>Microchip</dt>
          <dd>{{ p.microchip }}</dd>
        }
        @if (p.allergies) {
          <dt>Allergies</dt>
          <dd>{{ p.allergies }}</dd>
        }
        @if (p.chronicConditions) {
          <dt>Chronic conditions</dt>
          <dd>{{ p.chronicConditions }}</dd>
        }
      </dl>
      </app-card>
      <div class="actions">
        <a mat-stroked-button routerLink="health">Vaccinations &amp; weight</a>
        <a mat-stroked-button routerLink="history">History</a>
      </div>
      @if (canEdit(p)) {
        <div class="actions">
          <a mat-flat-button routerLink="visits/new">Log a visit</a>
          <a mat-stroked-button routerLink="edit">Edit</a>
          @if (p.role === 'owner' && !p.archivedAt) {
            @if (confirming()) {
              <span>Archive {{ p.name }}?</span>
              <button mat-flat-button type="button" [disabled]="busy()" (click)="archive(p)">
                Yes, archive
              </button>
              <button mat-button type="button" (click)="confirming.set(false)">Keep</button>
            } @else {
              <button mat-stroked-button type="button" (click)="confirming.set(true)">
                Archive
              </button>
            }
          }
        </div>
      }
      <app-card><app-documents-panel [petId]="p.id" [canEdit]="canEdit(p)" /></app-card>
      <app-card><app-members-panel [petId]="p.id" [role]="p.role" /></app-card>
    }
  `,
})
export class PetProfilePage implements OnInit {
  private readonly api = inject(PetsService);
  private readonly router = inject(Router);

  readonly petId = input.required<string>();
  protected readonly pet = signal<Pet | undefined>(undefined);
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly confirming = signal(false);
  protected readonly initial = petInitial;

  ngOnInit(): void {
    this.api.getPet({ petId: this.petId() }).subscribe({
      next: (pet) => this.pet.set(pet),
      error: (err: unknown) => this.error.set(problemMessage(err, 'Could not load this pet.')),
    });
  }

  protected canEdit(pet: Pet): boolean {
    return pet.role === PetRole.Owner || pet.role === PetRole.Editor;
  }

  protected archive(pet: Pet): void {
    this.busy.set(true);
    this.error.set('');
    this.api.archivePet({ petId: pet.id }).subscribe({
      next: () => void this.router.navigate(['/pets']),
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(problemMessage(err, 'Could not archive the pet. Please try again.'));
      },
    });
  }
}
