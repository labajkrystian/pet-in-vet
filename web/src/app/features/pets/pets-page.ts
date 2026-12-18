import { ChangeDetectionStrategy, Component } from '@angular/core';

/** Placeholder for the pet list; the real screen comes with the pets feature task. */
@Component({
  selector: 'app-pets-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <h1>Pets</h1>
    <p>Your pets and their vet history will show up here.</p>
  `,
})
export class PetsPage {}
