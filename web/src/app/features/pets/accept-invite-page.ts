import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { Router, RouterLink } from '@angular/router';
import { SharingService } from '../../api/api/sharing.service';
import { problemMessage } from '../../core/auth/problem-message';

/** Landing page of the emailed invite link: /accept-invite?token=... (BR-11, BR-65, BR-66). */
@Component({
  selector: 'app-accept-invite-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButtonModule, RouterLink],
  styleUrl: './pets.scss',
  template: `
    <h1>Join a pet</h1>
    @if (!token()) {
      <p class="error" role="alert">This invite link is not valid.</p>
    } @else {
      <p>You were invited to share a pet on petInVet.</p>
      <button mat-flat-button type="button" [disabled]="busy()" (click)="accept()">
        Accept invite
      </button>
    }
    @if (error()) {
      <p class="error" role="alert">{{ error() }}</p>
      <a routerLink="/pets">Go to my pets</a>
    }
  `,
})
export class AcceptInvitePage {
  private readonly api = inject(SharingService);
  private readonly router = inject(Router);

  readonly token = input<string>();
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected accept(): void {
    const token = this.token();
    if (!token) return;
    this.busy.set(true);
    this.error.set('');
    this.api.acceptInvite({ token }).subscribe({
      next: (pet) => void this.router.navigate(['/pets', pet.id]),
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(problemMessage(err, 'Could not accept this invite.'));
      },
    });
  }
}
