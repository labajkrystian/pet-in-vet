import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { RouterLink } from '@angular/router';
import { ClinicsService } from '../../api/api/clinics.service';
import { Clinic } from '../../api/model/clinic';
import { Vet } from '../../api/model/vet';
import { problemMessage } from '../../core/auth/problem-message';
import { Card, EmptyState, Skeleton } from '../../shared/ui/ui';
import { ClinicDirectory } from './clinic-directory';
import { ContactForm, ContactValue } from './contact-form';

/** What the single open inline form is doing. */
type Editor =
  | { kind: 'addClinic' }
  | { kind: 'editClinic'; clinic: Clinic }
  | { kind: 'addVet'; clinicId: string }
  | { kind: 'editVet'; vet: Vet };

/** Clinics and vets management at /account/clinics (BR-14, BR-62, BR-63, BR-72, BR-73). */
@Component({
  selector: 'app-clinics-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButtonModule, RouterLink, Card, EmptyState, Skeleton, ContactForm],
  styles: `
    :host {
      display: block;
      max-width: 44rem;
      margin: 0 auto;
    }
    .head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--piv-space-3);
    }
    .list,
    .vets {
      list-style: none;
      padding: 0;
      margin: 0;
      display: flex;
      flex-direction: column;
      gap: var(--piv-space-4);
    }
    .vets {
      margin-top: var(--piv-space-3);
      gap: var(--piv-space-2);
    }
    .vets li {
      padding: var(--piv-space-3);
      background: var(--piv-surface-alt);
      border-radius: var(--piv-radius-sm);
    }
    .row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--piv-space-2);
    }
    h2,
    h3 {
      margin: 0;
      font-size: var(--piv-text-md);
    }
    p {
      margin: 0;
      color: var(--piv-muted);
    }
  `,
  template: `
    <a class="piv-link" routerLink="/account">← Account</a>
    <div class="head">
      <h1 class="piv-page-title">Clinics and vets</h1>
      <button mat-flat-button type="button" (click)="open({ kind: 'addClinic' })">
        Add clinic
      </button>
    </div>
    @if (error()) {
      <p class="piv-error" role="alert">{{ error() }}</p>
    }
    @if (editor()?.kind === 'addClinic') {
      <app-card>
        <app-contact-form
          label="Clinic"
          submitLabel="Save clinic"
          [withAddress]="true"
          [busy]="busy()"
          (saved)="save($event)"
          (cancelled)="editor.set(null)"
        />
      </app-card>
    }
    @if (loading()) {
      <div aria-busy="true" aria-label="Loading clinics">
        <app-skeleton height="6rem" />
      </div>
    } @else if (clinics().length === 0 && editor()?.kind !== 'addClinic') {
      <app-empty-state
        title="No clinics saved yet"
        text="Save the clinics and vets you visit, then pick them when you log a visit."
        image="landing/clinic-building.webp"
      />
    } @else {
      <ul class="list">
        @for (c of clinics(); track c.id) {
          <li>
            <app-card>
              @if (isEditing('editClinic', c.id)) {
                <app-contact-form
                  label="Clinic"
                  submitLabel="Save changes"
                  [withAddress]="true"
                  [initial]="c"
                  [busy]="busy()"
                  (saved)="save($event)"
                  (cancelled)="editor.set(null)"
                />
              } @else {
                <div class="row">
                  <h2>{{ c.name }}</h2>
                  <span>
                    <button
                      mat-button
                      type="button"
                      (click)="open({ kind: 'editClinic', clinic: c })"
                    >
                      Edit {{ c.name }}
                    </button>
                    @if (confirmingDelete() === c.id) {
                      <button mat-flat-button type="button" (click)="removeClinic(c)">
                        Confirm delete {{ c.name }}
                      </button>
                      <button mat-button type="button" (click)="confirmingDelete.set(null)">
                        Keep
                      </button>
                    } @else {
                      <button mat-button type="button" (click)="confirmingDelete.set(c.id)">
                        Delete {{ c.name }}
                      </button>
                    }
                  </span>
                </div>
                @if (confirmingDelete() === c.id) {
                  <p role="alert">Deleting this clinic also deletes its vets.</p>
                }
                @if (c.address) {
                  <p>{{ c.address }}</p>
                }
                @if (c.phone || c.email) {
                  <p>{{ c.phone }} {{ c.email }}</p>
                }
              }
              <ul class="vets" [attr.aria-label]="'Vets at ' + c.name">
                @for (v of vetsOf(c.id); track v.id) {
                  <li>
                    @if (isEditing('editVet', v.id)) {
                      <app-contact-form
                        label="Vet"
                        submitLabel="Save changes"
                        [initial]="v"
                        [busy]="busy()"
                        (saved)="save($event)"
                        (cancelled)="editor.set(null)"
                      />
                    } @else {
                      <div class="row">
                        <span>
                          {{ v.name }}
                          @if (v.phone || v.email) {
                            <span class="piv-muted">· {{ v.phone }} {{ v.email }}</span>
                          }
                        </span>
                        <span>
                          <button
                            mat-button
                            type="button"
                            (click)="open({ kind: 'editVet', vet: v })"
                          >
                            Edit {{ v.name }}
                          </button>
                          <button mat-button type="button" (click)="removeVet(v)">
                            Delete {{ v.name }}
                          </button>
                        </span>
                      </div>
                    }
                  </li>
                }
              </ul>
              @if (isAddingVet(c.id)) {
                <app-contact-form
                  label="Vet"
                  submitLabel="Save vet"
                  [busy]="busy()"
                  (saved)="save($event)"
                  (cancelled)="editor.set(null)"
                />
              } @else {
                <button
                  mat-stroked-button
                  type="button"
                  (click)="open({ kind: 'addVet', clinicId: c.id })"
                >
                  Add vet to {{ c.name }}
                </button>
              }
            </app-card>
          </li>
        }
      </ul>
    }
  `,
})
export class ClinicsPage implements OnInit {
  private readonly api = inject(ClinicsService);
  private readonly directory = inject(ClinicDirectory);

  protected readonly clinics = signal<Clinic[]>([]);
  protected readonly vets = signal<Vet[]>([]);
  protected readonly loading = signal(true);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly editor = signal<Editor | null>(null);
  protected readonly confirmingDelete = signal<string | null>(null);

  ngOnInit(): void {
    this.directory.clinics().subscribe({
      next: (c) => {
        this.clinics.set(c);
        this.loading.set(false);
      },
      error: (e: unknown) => this.fail(e, 'Could not load clinics.'),
    });
    this.directory.vets().subscribe({
      next: (v) => this.vets.set(v),
      error: (e: unknown) => this.fail(e, 'Could not load vets.'),
    });
  }

  protected vetsOf(clinicId: string): Vet[] {
    return this.vets().filter((v) => v.clinicId === clinicId);
  }

  protected open(e: Editor): void {
    this.error.set('');
    this.confirmingDelete.set(null);
    this.editor.set(e);
  }

  protected isEditing(kind: 'editClinic' | 'editVet', id: string): boolean {
    const e = this.editor();
    if (e?.kind === 'editClinic' && kind === 'editClinic') return e.clinic.id === id;
    if (e?.kind === 'editVet' && kind === 'editVet') return e.vet.id === id;
    return false;
  }

  protected isAddingVet(clinicId: string): boolean {
    const e = this.editor();
    return e?.kind === 'addVet' && e.clinicId === clinicId;
  }

  private fail(err: unknown, fallback: string): void {
    this.loading.set(false);
    this.busy.set(false);
    this.error.set(problemMessage(err, fallback));
  }

  protected save(v: ContactValue): void {
    const e = this.editor();
    if (!e) return;
    this.busy.set(true);
    this.error.set('');
    const done = (): void => {
      this.busy.set(false);
      this.editor.set(null);
    };
    const failed = (err: unknown): void => this.fail(err, 'Could not save. Try again.');
    switch (e.kind) {
      case 'addClinic':
        this.api
          .createClinic({
            clinicCreate: { name: v.name, address: v.address, phone: v.phone, email: v.email },
          })
          .subscribe({
            next: (c) => {
              this.clinics.update((l) => [c, ...l]);
              done();
            },
            error: failed,
          });
        break;
      case 'editClinic':
        this.api
          .updateClinic({
            clinicId: e.clinic.id,
            clinicUpdate: { name: v.name, address: v.address, phone: v.phone, email: v.email },
          })
          .subscribe({
            next: (c) => {
              this.clinics.update((l) => l.map((x) => (x.id === c.id ? c : x)));
              done();
            },
            error: failed,
          });
        break;
      case 'addVet':
        this.api
          .createVet({
            clinicId: e.clinicId,
            vetCreate: { name: v.name, phone: v.phone, email: v.email },
          })
          .subscribe({
            next: (vet) => {
              this.vets.update((l) => [vet, ...l]);
              done();
            },
            error: failed,
          });
        break;
      case 'editVet':
        this.api
          .updateVet({
            vetId: e.vet.id,
            vetUpdate: { name: v.name, phone: v.phone, email: v.email },
          })
          .subscribe({
            next: (vet) => {
              this.vets.update((l) => l.map((x) => (x.id === vet.id ? vet : x)));
              done();
            },
            error: failed,
          });
        break;
    }
  }

  protected removeClinic(c: Clinic): void {
    this.api.deleteClinic({ clinicId: c.id }).subscribe({
      next: () => {
        this.clinics.update((l) => l.filter((x) => x.id !== c.id));
        this.vets.update((l) => l.filter((x) => x.clinicId !== c.id));
        this.confirmingDelete.set(null);
      },
      error: (e: unknown) => this.fail(e, 'Could not delete the clinic.'),
    });
  }

  protected removeVet(v: Vet): void {
    this.api.deleteVet({ vetId: v.id }).subscribe({
      next: () => this.vets.update((l) => l.filter((x) => x.id !== v.id)),
      error: (e: unknown) => this.fail(e, 'Could not delete the vet.'),
    });
  }
}
