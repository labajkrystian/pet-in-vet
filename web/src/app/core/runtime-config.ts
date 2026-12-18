import { InjectionToken } from '@angular/core';

/**
 * Settings that differ per environment and are read when the app starts, not baked into the build.
 * The same build runs everywhere: in the web container nginx serves `/config.json` from env vars
 * (see web/nginx/default.conf.template); `ng serve` and Capacitor use the default in public/config.json.
 */
export interface RuntimeConfig {
  /** Base URL of the petInVet API, without a trailing slash, e.g. `https://api.petinvet.app`. */
  apiBaseUrl: string;
}

export const RUNTIME_CONFIG = new InjectionToken<RuntimeConfig>('RUNTIME_CONFIG');

export const RUNTIME_CONFIG_URL = 'config.json';

/** Used when config.json is missing or unreadable, matching the local API (`make dev`, HTTP_ADDR=:8080). */
export const DEFAULT_RUNTIME_CONFIG: RuntimeConfig = { apiBaseUrl: 'http://localhost:8080' };

/** Fetches config.json, bypassing the HTTP cache. Falls back to the defaults so the app always boots. */
export async function loadRuntimeConfig(fetchFn: typeof fetch = fetch): Promise<RuntimeConfig> {
  try {
    const res = await fetchFn(RUNTIME_CONFIG_URL, { cache: 'no-store' });
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`);
    }
    return parseRuntimeConfig(await res.json());
  } catch (err) {
    console.warn(`Could not load ${RUNTIME_CONFIG_URL}, using defaults`, err);
    return DEFAULT_RUNTIME_CONFIG;
  }
}

export function parseRuntimeConfig(raw: unknown): RuntimeConfig {
  const apiBaseUrl = (raw as Partial<RuntimeConfig> | null)?.apiBaseUrl;
  if (typeof apiBaseUrl !== 'string' || apiBaseUrl.trim() === '') {
    throw new Error('config.json has no apiBaseUrl');
  }
  return { apiBaseUrl: apiBaseUrl.trim().replace(/\/+$/, '') };
}
