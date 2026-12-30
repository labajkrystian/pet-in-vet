import { inject, Injectable } from '@angular/core';
import { EMPTY, expand, map, Observable, reduce } from 'rxjs';
import { ClinicsService } from '../../api/api/clinics.service';
import { Clinic } from '../../api/model/clinic';
import { Vet } from '../../api/model/vet';

const PAGE = 100;

/** Loads the caller's whole clinic and vet directory (BR-14), following cursors (BR-35). */
@Injectable({ providedIn: 'root' })
export class ClinicDirectory {
  private readonly api = inject(ClinicsService);

  clinics(): Observable<Clinic[]> {
    return this.all((cursor) => this.api.listClinics({ cursor, limit: PAGE }));
  }

  vets(): Observable<Vet[]> {
    return this.all((cursor) => this.api.listVets({ cursor, limit: PAGE }));
  }

  private all<T>(
    page: (cursor?: string) => Observable<{ items: T[]; page: { nextCursor?: string } }>,
  ): Observable<T[]> {
    return page().pipe(
      expand((p) => (p.page.nextCursor ? page(p.page.nextCursor) : EMPTY)),
      map((p) => p.items),
      reduce((acc, items) => [...acc, ...items], [] as T[]),
    );
  }
}
