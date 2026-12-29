import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { Router } from '@angular/router';
import { SharingService } from '../../api/api/sharing.service';
import { Invite } from '../../api/model/invite';
import { Member } from '../../api/model/member';
import { PetRole } from '../../api/model/pet-role';
import { problemMessage } from '../../core/auth/problem-message';
import { Session } from '../../core/auth/session';

/** Members panel on the pet page (BR-08, BR-10, BR-11, BR-67, BR-68). */
@Component({
  selector: 'app-members-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, MatButtonModule],
  template: `
    <section aria-labelledby="members-h">
      <h2 id="members-h">Members</h2>
      @if (error()) {
        <p class="error" role="alert">{{ error() }}</p>
      }
      <ul class="member-list">
        @for (m of members(); track m.userId) {
          <li>
            <span
              >{{ m.displayName }} <span class="muted">({{ m.email }})</span></span
            >
            @if (isOwner()) {
              <select
                [attr.aria-label]="'Role of ' + m.displayName"
                (change)="changeRole(m, $any($event.target).value)"
              >
                @for (r of roles; track r) {
                  <option [value]="r" [selected]="r === m.role">{{ r }}</option>
                }
              </select>
              <button mat-button type="button" (click)="remove(m)">
                Remove {{ m.displayName }}
              </button>
            } @else {
              <span>{{ m.role }}</span>
              @if (m.userId === me()) {
                <button mat-button type="button" (click)="remove(m)">Leave</button>
              }
            }
          </li>
        }
      </ul>
      @if (isOwner()) {
        <h3>Pending invites</h3>
        <ul class="member-list">
          @for (i of invites(); track i.id) {
            <li>
              <span
                >{{ i.email }} <span class="muted">as {{ i.role }}</span></span
              >
              <button mat-button type="button" (click)="revoke(i)">
                Revoke invite for {{ i.email }}
              </button>
            </li>
          } @empty {
            <li class="muted">No pending invites.</li>
          }
        </ul>
        <form [formGroup]="form" (ngSubmit)="invite()" novalidate>
          <label for="invite-email">Invite by email</label>
          <input id="invite-email" type="email" formControlName="email" autocomplete="off" />
          <label for="invite-role">Role</label>
          <select id="invite-role" formControlName="role">
            @for (r of roles; track r) {
              <option [value]="r">{{ r }}</option>
            }
          </select>
          <button mat-flat-button type="submit" [disabled]="busy()">Send invite</button>
        </form>
        @if (notice()) {
          <p role="status">{{ notice() }}</p>
        }
      }
    </section>
  `,
  styles: `
    h2 {
      font-size: var(--piv-text-lg);
      margin-bottom: var(--piv-space-3);
    }
    h3 {
      font-size: var(--piv-text-md);
      margin: var(--piv-space-5) 0 var(--piv-space-2);
    }
    .member-list {
      list-style: none;
      padding: 0;
      margin: 0;
      display: flex;
      flex-direction: column;
      gap: var(--piv-space-2);
    }
    .member-list li {
      padding: var(--piv-space-3);
      background: var(--piv-surface-alt);
      border-radius: var(--piv-radius-sm);
    }
    .member-list li,
    form {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--piv-space-2);
    }
    form {
      margin-top: var(--piv-space-4);
    }
    select,
    input {
      font: inherit;
      color: var(--piv-ink);
      background: var(--piv-surface);
      border: 1px solid var(--piv-line-strong);
      border-radius: var(--piv-radius-sm);
      padding: var(--piv-space-2) var(--piv-space-3);
    }
    .muted {
      color: var(--piv-muted);
    }
    .error {
      color: var(--piv-danger);
      background: var(--piv-danger-soft);
      border-radius: var(--piv-radius-sm);
      padding: var(--piv-space-3) var(--piv-space-4);
    }
  `,
})
export class MembersPanel implements OnInit {
  private readonly api = inject(SharingService);
  private readonly session = inject(Session);
  private readonly router = inject(Router);

  readonly petId = input.required<string>();
  readonly role = input.required<PetRole>();
  protected readonly roles = [PetRole.Owner, PetRole.Editor, PetRole.Viewer];
  protected readonly members = signal<Member[]>([]);
  protected readonly invites = signal<Invite[]>([]);
  protected readonly error = signal('');
  protected readonly notice = signal('');
  protected readonly busy = signal(false);
  protected readonly form = new FormGroup({
    email: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.email],
    }),
    role: new FormControl<PetRole>(PetRole.Viewer, { nonNullable: true }),
  });

  protected isOwner(): boolean {
    return this.role() === PetRole.Owner;
  }

  protected me(): string | undefined {
    return this.session.user()?.id;
  }

  ngOnInit(): void {
    this.load();
  }

  private fail(err: unknown, fallback: string): void {
    this.error.set(problemMessage(err, fallback));
  }

  private load(): void {
    const petId = this.petId();
    this.api.listPetMembers({ petId }).subscribe({
      next: (l) => this.members.set(l.items),
      error: (e: unknown) => this.fail(e, 'Could not load members.'),
    });
    if (this.isOwner()) {
      this.api.listPetInvites({ petId }).subscribe({
        next: (l) => this.invites.set(l.items),
        error: (e: unknown) => this.fail(e, 'Could not load invites.'),
      });
    }
  }

  protected invite(): void {
    this.error.set('');
    this.notice.set('');
    if (this.form.invalid) {
      this.error.set('Enter a valid email address.');
      return;
    }
    this.busy.set(true);
    const { email, role } = this.form.getRawValue();
    this.api
      .invitePetMember({ petId: this.petId(), inviteCreate: { email: email.trim(), role } })
      .subscribe({
        next: (inv) => {
          this.busy.set(false);
          this.notice.set(`Invite sent to ${inv.email}.`);
          this.form.controls.email.reset('');
          this.load();
        },
        error: (e: unknown) => {
          this.busy.set(false);
          this.fail(e, 'Could not send the invite.');
        },
      });
  }

  protected changeRole(m: Member, role: PetRole): void {
    this.error.set('');
    this.api
      .updatePetMember({ petId: this.petId(), userId: m.userId, memberUpdate: { role } })
      .subscribe({
        next: () => this.load(),
        error: (e: unknown) => {
          this.fail(e, 'Could not change the role.');
          this.load();
        },
      });
  }

  protected remove(m: Member): void {
    this.error.set('');
    this.api.removePetMember({ petId: this.petId(), userId: m.userId }).subscribe({
      next: () => {
        if (m.userId === this.me()) void this.router.navigate(['/pets']);
        else this.load();
      },
      error: (e: unknown) => this.fail(e, 'Could not remove the member.'),
    });
  }

  protected revoke(i: Invite): void {
    this.error.set('');
    this.api.revokePetInvite({ petId: this.petId(), inviteId: i.id }).subscribe({
      next: () => this.load(),
      error: (e: unknown) => this.fail(e, 'Could not revoke the invite.'),
    });
  }
}
