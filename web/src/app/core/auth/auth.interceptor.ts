import { HttpErrorResponse, HttpHandlerFn, HttpInterceptorFn, HttpRequest } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, switchMap, throwError } from 'rxjs';
import { Session } from './session';

const AUTH_PATH = '/api/v1/auth/';

function withToken(req: HttpRequest<unknown>, token: string | null): HttpRequest<unknown> {
  return token ? req.clone({ setHeaders: { Authorization: `Bearer ${token}` } }) : req;
}

/**
 * Adds the access token to API calls. Auth endpoints get the refresh cookie (withCredentials)
 * and no token. On a 401 it refreshes once and retries; if that fails the user goes to /login.
 */
export const authInterceptor: HttpInterceptorFn = (req, next: HttpHandlerFn) => {
  if (!req.url.includes('/api/')) return next(req);
  if (req.url.includes(AUTH_PATH)) return next(req.clone({ withCredentials: true }));

  const session = inject(Session);
  const router = inject(Router);
  return next(withToken(req, session.accessToken())).pipe(
    catchError((err: unknown) => {
      if (!(err instanceof HttpErrorResponse) || err.status !== 401) return throwError(() => err);
      return session.refresh().pipe(
        catchError((refreshErr) => {
          session.clear();
          void router.navigate(['/login'], { queryParams: { returnUrl: router.url } });
          return throwError(() => refreshErr);
        }),
        switchMap((s) => next(withToken(req, s.accessToken))),
      );
    }),
  );
};
