import { ChangeDetectionStrategy, Component } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { RouterLink } from '@angular/router';

@Component({
  selector: 'app-not-found',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButtonModule, RouterLink],
  template: `
    <h1>Page not found</h1>
    <p>This page does not exist.</p>
    <a mat-flat-button routerLink="/pets">Go to my pets</a>
  `,
})
export class NotFound {}
