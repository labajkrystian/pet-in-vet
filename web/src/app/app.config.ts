import { provideHttpClient, withInterceptors } from '@angular/common/http';
import {
  ApplicationConfig,
  inject,
  provideAppInitializer,
  provideBrowserGlobalErrorListeners,
} from '@angular/core';
import { MAT_ICON_DEFAULT_OPTIONS } from '@angular/material/icon';
import { provideRouter, withComponentInputBinding } from '@angular/router';
import { provideApi } from './api/provide-api';
import { routes } from './app.routes';
import { authInterceptor } from './core/auth/auth.interceptor';
import { DeepLinks } from './core/deep-links/deep-links';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideRouter(routes, withComponentInputBinding()),
    provideHttpClient(withInterceptors([authInterceptor])),
    // Same-origin API: `ng serve` proxies /api to the Go server (proxy.conf.json).
    provideApi(''),
    // Native only: opens invite links (universal/app links) at the accept screen.
    provideAppInitializer(() => inject(DeepLinks).init()),
    // Icons come from the bundled Material Symbols font (see styles.scss).
    { provide: MAT_ICON_DEFAULT_OPTIONS, useValue: { fontSet: 'material-symbols-outlined' } },
  ],
};
