import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, catchError, finalize, firstValueFrom, map, of, shareReplay, tap } from 'rxjs';
import { AuthService } from '../../api/api/auth.service';
import { AuthSession } from '../../api/model/auth-session';
import { User } from '../../api/model/user';

/**
 * The signed-in session. The access token lives in memory only (never localStorage, BR-04);
 * the refresh token is an HttpOnly cookie that the browser sends by itself.
 */
@Injectable({ providedIn: 'root' })
export class Session {
  private readonly api = inject(AuthService);
  private readonly userState = signal<User | null>(null);
  private token: string | null = null;
  private inflightRefresh: Observable<AuthSession> | null = null;
  private restored: Promise<void> | null = null;

  readonly user = this.userState.asReadonly();
  readonly isAuthenticated = computed(() => this.userState() !== null);

  accessToken(): string | null {
    return this.token;
  }

  login(email: string, password: string): Observable<User> {
    return this.api.login({ loginRequest: { email, password } }).pipe(map((s) => this.adopt(s)));
  }

  register(email: string, password: string, displayName?: string): Observable<User> {
    return this.api
      .register({ registerRequest: { email, password, displayName: displayName || undefined } })
      .pipe(map((s) => this.adopt(s)));
  }

  /** Rotates the refresh cookie and returns a new access token. Concurrent calls share one request. */
  refresh(): Observable<AuthSession> {
    if (!this.inflightRefresh) {
      this.inflightRefresh = this.api.refresh({}).pipe(
        tap((s) => this.adopt(s)),
        finalize(() => (this.inflightRefresh = null)),
        shareReplay({ bufferSize: 1, refCount: false }),
      );
    }
    return this.inflightRefresh;
  }

  /** Tries to resume a session from the refresh cookie once per page load. Never rejects. */
  restore(): Promise<void> {
    this.restored ??= firstValueFrom(
      this.refresh().pipe(
        map(() => undefined),
        catchError(() => of(undefined)),
      ),
      { defaultValue: undefined },
    );
    return this.restored;
  }

  /** Revokes the session on the server (always succeeds there) and forgets it locally. */
  logout(): Observable<void> {
    return this.api.logout({}).pipe(
      catchError(() => of(undefined)),
      map(() => undefined),
      finalize(() => this.clear()),
    );
  }

  /** Forgets the session locally, e.g. when a refresh fails. */
  clear(): void {
    this.token = null;
    this.userState.set(null);
    this.restored = Promise.resolve();
  }

  private adopt(session: AuthSession): User {
    this.token = session.accessToken;
    this.userState.set(session.user);
    this.restored = Promise.resolve();
    return session.user;
  }
}
