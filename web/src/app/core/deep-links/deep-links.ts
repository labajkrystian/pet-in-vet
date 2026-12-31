import { Injectable, inject } from '@angular/core';
import { Router } from '@angular/router';
import { App as CapApp } from '@capacitor/app';
import { Capacitor } from '@capacitor/core';

/** Universal/app links open only these in-app paths; anything else is ignored. */
export const DEEP_LINK_PATHS = ['/accept-invite'];

/**
 * Turns an incoming universal link (iOS) or app link (Android) into an in-app route.
 * Returns the path + query to navigate to, or null when the link is not one we handle.
 * Only the path and query are used, never the host, so a link cannot send the router elsewhere.
 */
export function deepLinkToRoute(url: string): string | null {
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return null;
  }
  if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') {
    return null;
  }
  const path = parsed.pathname.replace(/\/+$/, '');
  if (!DEEP_LINK_PATHS.includes(path)) {
    return null;
  }
  return path + parsed.search;
}

@Injectable({ providedIn: 'root' })
export class DeepLinks {
  private readonly router = inject(Router);

  /** Starts listening on native platforms. The web path is untouched (the browser opens the URL itself). */
  init(): void {
    if (!Capacitor.isNativePlatform()) {
      return;
    }
    void CapApp.addListener('appUrlOpen', ({ url }) => this.open(url));
  }

  open(url: string): void {
    const route = deepLinkToRoute(url);
    if (route) {
      // The auth guard sends logged-out users to /login and back afterwards (BR-69, BR-49).
      void this.router.navigateByUrl(route);
    }
  }
}
