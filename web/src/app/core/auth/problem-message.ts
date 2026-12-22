import { HttpErrorResponse } from '@angular/common/http';
import { Problem } from '../../api/model/problem';

/** Turns an API error (RFC 9457 problem) into a short message safe to show to the user. */
export function problemMessage(err: unknown, fallback: string): string {
  if (!(err instanceof HttpErrorResponse)) return fallback;
  if (err.status === 0) return 'Cannot reach the server. Check your connection and try again.';
  if (err.status === 429) return 'Too many attempts. Please wait a moment and try again.';
  const problem = err.error as Partial<Problem> | null;
  const fields = problem?.errors?.map((e) => e.message).join(' ');
  return fields || problem?.detail || fallback;
}
