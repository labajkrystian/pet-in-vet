import { ChangeDetectionStrategy, Component } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { RouterLink } from '@angular/router';
import { EmptyState } from '../../shared/ui/ui';

@Component({
  selector: 'app-not-found',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButtonModule, RouterLink, EmptyState],
  styles: `
    :host {
      display: block;
      max-width: 44rem;
      margin: 0 auto;
    }
  `,
  template: `
    <h1 class="piv-page-title">Page not found</h1>
    <app-empty-state
      title="This page does not exist."
      image="landing/clinic-building.webp"
    >
      <a mat-flat-button routerLink="/pets">Go to my pets</a>
    </app-empty-state>
  `,
})
export class NotFound {}
