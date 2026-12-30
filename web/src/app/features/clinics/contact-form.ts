import { ChangeDetectionStrategy, Component, input, OnInit, output, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';

export interface ContactValue {
  name: string;
  address: string;
  phone: string;
  email: string;
}

let nextId = 0;

/** Small form for a clinic (with address) or a vet. Limits follow BR-62. */
@Component({
  selector: 'app-contact-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, MatButtonModule],
  template: `
    <form [formGroup]="form" (ngSubmit)="submit()" novalidate>
      <label [for]="id + '-name'">{{ label() }} name</label>
      <input [id]="id + '-name'" formControlName="name" maxlength="200" autocomplete="off" />
      @if (withAddress()) {
        <label [for]="id + '-address'">Address</label>
        <input [id]="id + '-address'" formControlName="address" maxlength="500" />
      }
      <label [for]="id + '-phone'">Phone</label>
      <input [id]="id + '-phone'" type="tel" formControlName="phone" maxlength="50" />
      <label [for]="id + '-email'">Email</label>
      <input [id]="id + '-email'" type="email" formControlName="email" maxlength="254" />
      @if (localError() || error()) {
        <p class="piv-error" role="alert">{{ localError() || error() }}</p>
      }
      <div class="actions">
        <button mat-flat-button type="submit" [disabled]="busy()">{{ submitLabel() }}</button>
        <button mat-button type="button" (click)="cancelled.emit()">Cancel</button>
      </div>
    </form>
  `,
  styles: `
    form {
      display: flex;
      flex-direction: column;
      gap: var(--piv-space-2);
    }
    label {
      font-size: var(--piv-text-sm);
      color: var(--piv-muted);
    }
    input {
      font: inherit;
      color: var(--piv-ink);
      background: var(--piv-surface);
      border: 1px solid var(--piv-line-strong);
      border-radius: var(--piv-radius-sm);
      padding: var(--piv-space-2) var(--piv-space-3);
    }
    .actions {
      display: flex;
      gap: var(--piv-space-2);
      margin-top: var(--piv-space-2);
    }
  `,
})
export class ContactForm implements OnInit {
  protected readonly id = `contact-${nextId++}`;
  /** "Clinic" or "Vet". */
  readonly label = input.required<string>();
  readonly submitLabel = input.required<string>();
  readonly withAddress = input(false);
  readonly busy = input(false);
  readonly error = input('');
  readonly initial = input<Partial<ContactValue>>({});
  readonly saved = output<ContactValue>();
  readonly cancelled = output<void>();

  protected readonly localError = signal('');
  protected readonly form = new FormGroup({
    name: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    address: new FormControl('', { nonNullable: true }),
    phone: new FormControl('', { nonNullable: true }),
    email: new FormControl('', { nonNullable: true, validators: [Validators.email] }),
  });

  ngOnInit(): void {
    this.form.patchValue(this.initial());
  }

  protected submit(): void {
    const v = this.form.getRawValue();
    const value: ContactValue = {
      name: v.name.trim(),
      address: v.address.trim(),
      phone: v.phone.trim(),
      email: v.email.trim(),
    };
    if (!value.name) {
      this.localError.set('Enter a name.');
      return;
    }
    if (this.form.controls.email.invalid) {
      this.localError.set('Enter a valid email address.');
      return;
    }
    this.localError.set('');
    this.saved.emit(value);
  }
}
