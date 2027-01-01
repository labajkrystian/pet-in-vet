import { HttpClient, HttpEventType } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import { Camera, CameraResultType, CameraSource } from '@capacitor/camera';
import { Capacitor } from '@capacitor/core';
import { MatButtonModule } from '@angular/material/button';
import { DocumentsService } from '../../api/api/documents.service';
import { VisitsService } from '../../api/api/visits.service';
import { Document } from '../../api/model/document';
import { DocumentKind } from '../../api/model/document-kind';
import { Visit } from '../../api/model/visit';
import { problemMessage } from '../../core/auth/problem-message';

export const MAX_DOCUMENT_BYTES = 20 * 1024 * 1024;

/** Documents of a pet: upload to a presigned storage URL with progress, attach to a visit, open/download. */
@Component({
  selector: 'app-documents-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButtonModule],
  styles: `
    ul {
      list-style: none;
      margin: 0;
      padding: 0;
    }
    li {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--piv-space-3);
      padding: var(--piv-space-2) 0;
    }
    .name {
      flex: 1;
      min-width: 8rem;
      overflow-wrap: anywhere;
    }
    .form {
      display: flex;
      flex-wrap: wrap;
      gap: var(--piv-space-3);
      align-items: end;
      margin-top: var(--piv-space-3);
    }
    label {
      display: flex;
      flex-direction: column;
      gap: var(--piv-space-1);
      font-size: var(--piv-text-sm);
    }
    progress {
      width: 100%;
    }
  `,
  template: `
    <h2>Documents</h2>
    @if (error()) {
      <p class="piv-error" role="alert">{{ error() }}</p>
    }
    @if (docs().length === 0 && loaded()) {
      <p class="piv-muted">No documents yet.</p>
    }
    <ul>
      @for (d of docs(); track d.id) {
        <li>
          <span class="name">{{ d.filename }}</span>
          <span class="piv-muted">
            {{ d.kind }} · {{ size(d.sizeBytes) }}
            @if (d.visitId) {
              · visit {{ visitLabel(d.visitId) }}
            }
          </span>
          <button mat-stroked-button type="button" (click)="open(d)">Open</button>
          <button mat-stroked-button type="button" (click)="open(d, true)">Download</button>
        </li>
      }
    </ul>
    @if (canEdit()) {
      <div class="form">
        <label>
          File
          <input #file type="file" accept="application/pdf,image/*" (change)="pick(file)" />
        </label>
        <label>
          Kind
          <select #kind>
            @for (k of kinds; track k) {
              <option [value]="k">{{ k }}</option>
            }
          </select>
        </label>
        <label>
          Visit
          <select #visit>
            <option value="">None</option>
            @for (v of visits(); track v.id) {
              <option [value]="v.id">{{ v.visitedOn }} {{ v.reason }}</option>
            }
          </select>
        </label>
        @if (native) {
          <button mat-stroked-button type="button" [disabled]="busy()" (click)="takePhoto()">
            Take photo
          </button>
        }
        <button
          mat-flat-button
          type="button"
          [disabled]="!selected() || busy()"
          (click)="upload(kind.value, visit.value, file)"
        >
          Upload
        </button>
      </div>
      @if (busy()) {
        <progress aria-label="Upload progress" max="100" [value]="progress()"></progress>
      }
    }
  `,
})
export class DocumentsPanel implements OnInit {
  private readonly api = inject(DocumentsService);
  private readonly visitsApi = inject(VisitsService);
  private readonly http = inject(HttpClient);

  readonly petId = input.required<string>();
  readonly canEdit = input(false);

  protected readonly native = Capacitor.isNativePlatform();
  protected readonly kinds = Object.values(DocumentKind);
  protected readonly docs = signal<Document[]>([]);
  protected readonly visits = signal<Visit[]>([]);
  protected readonly loaded = signal(false);
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly progress = signal(0);
  protected readonly selected = signal<File | undefined>(undefined);

  ngOnInit(): void {
    const petId = this.petId();
    this.api.listDocuments({ petId }).subscribe({
      next: (r) => {
        this.docs.set(r.items);
        this.loaded.set(true);
      },
      error: (e: unknown) => this.error.set(problemMessage(e, 'Could not load documents.')),
    });
    if (this.canEdit()) {
      this.visitsApi.listVisits({ petId }).subscribe({ next: (r) => this.visits.set(r.items) });
    }
  }

  protected size(bytes: number): string {
    return bytes >= 1024 * 1024
      ? (bytes / 1024 / 1024).toFixed(1) + ' MB'
      : Math.max(1, Math.round(bytes / 1024)) + ' KB';
  }

  protected visitLabel(id: string): string {
    return this.visits().find((v) => v.id === id)?.visitedOn ?? '';
  }

  protected pick(input: HTMLInputElement): void {
    const f = input.files?.[0];
    this.error.set('');
    if (f && f.size > MAX_DOCUMENT_BYTES) {
      this.error.set('This file is larger than 20 MB.');
      input.value = '';
      this.selected.set(undefined);
      return;
    }
    this.selected.set(f);
  }

  /** BR-107: photograph a document on native apps; the photo becomes the selected file. */
  protected async takePhoto(): Promise<void> {
    this.error.set('');
    try {
      const photo = await Camera.getPhoto({
        source: CameraSource.Camera,
        resultType: CameraResultType.Uri,
        quality: 80,
      });
      if (!photo.webPath) return;
      const blob = await (await fetch(photo.webPath)).blob();
      const ext = (photo.format || 'jpeg').toLowerCase();
      const type = blob.type || 'image/' + (ext === 'jpg' ? 'jpeg' : ext);
      const file = new File([blob], `photo-${Date.now()}.${ext}`, { type });
      if (file.size > MAX_DOCUMENT_BYTES) {
        this.error.set('This file is larger than 20 MB.');
        this.selected.set(undefined);
        return;
      }
      this.selected.set(file);
    } catch {
      // Cancelled or permission denied: nothing to upload.
    }
  }

  protected upload(kind: string, visitId: string, input: HTMLInputElement): void {
    const file = this.selected();
    if (!file) return;
    const petId = this.petId();
    const contentType = file.type || 'application/octet-stream';
    this.busy.set(true);
    this.progress.set(0);
    this.error.set('');
    const fail = (e: unknown) => {
      this.busy.set(false);
      this.error.set(problemMessage(e, 'Upload failed. Please try again.'));
    };
    this.api
      .createDocumentUploadUrl({
        petId,
        documentUploadRequest: { filename: file.name, contentType, sizeBytes: file.size },
      })
      .subscribe({
        error: fail,
        next: (u) =>
          this.http
            .put(u.uploadUrl, file, { headers: u.headers, observe: 'events', reportProgress: true })
            .subscribe({
              error: fail,
              next: (ev) => {
                if (ev.type === HttpEventType.UploadProgress && ev.total) {
                  this.progress.set(Math.round((100 * ev.loaded) / ev.total));
                } else if (ev.type === HttpEventType.Response) {
                  this.api
                    .confirmDocument({
                      petId,
                      documentConfirm: {
                        documentId: u.documentId,
                        filename: file.name,
                        contentType,
                        sizeBytes: file.size,
                        kind: kind as DocumentKind,
                        visitId: visitId || undefined,
                      },
                    })
                    .subscribe({
                      error: fail,
                      next: (doc) => {
                        this.docs.update((l) => [doc, ...l]);
                        this.busy.set(false);
                        this.selected.set(undefined);
                        input.value = '';
                      },
                    });
                }
              },
            }),
      });
  }

  protected open(d: Document, download = false): void {
    this.api.getDocumentDownloadUrl({ petId: this.petId(), documentId: d.id }).subscribe({
      next: (r) => {
        if (download) {
          const a = document.createElement('a');
          a.href = r.url;
          a.download = d.filename;
          a.rel = 'noopener';
          a.click();
        } else {
          window.open(r.url, '_blank', 'noopener');
        }
      },
      error: (e: unknown) => this.error.set(problemMessage(e, 'Could not open the document.')),
    });
  }
}
