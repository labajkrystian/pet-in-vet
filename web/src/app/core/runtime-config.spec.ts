import { DEFAULT_RUNTIME_CONFIG, loadRuntimeConfig, parseRuntimeConfig, RUNTIME_CONFIG_URL } from './runtime-config';

function fakeFetch(body: unknown, status = 200) {
  return vi.fn(async () => new Response(JSON.stringify(body), { status })) as unknown as typeof fetch;
}

describe('runtime config', () => {
  beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));
  afterEach(() => vi.restoreAllMocks());

  it('reads the API base URL from config.json without using the HTTP cache', async () => {
    const fetchFn = fakeFetch({ apiBaseUrl: 'https://api.example.test' });
    expect(await loadRuntimeConfig(fetchFn)).toEqual({ apiBaseUrl: 'https://api.example.test' });
    expect(fetchFn).toHaveBeenCalledWith(RUNTIME_CONFIG_URL, { cache: 'no-store' });
  });

  it('drops a trailing slash so callers can append paths', () => {
    expect(parseRuntimeConfig({ apiBaseUrl: 'https://api.example.test/v1/ ' }).apiBaseUrl).toBe(
      'https://api.example.test/v1',
    );
  });

  it.each([[{}], [{ apiBaseUrl: '' }], [{ apiBaseUrl: 42 }], [null]])('rejects %j', (raw) => {
    expect(() => parseRuntimeConfig(raw)).toThrow(/apiBaseUrl/);
  });

  it('falls back to the defaults when config.json is missing', async () => {
    expect(await loadRuntimeConfig(fakeFetch({}, 404))).toEqual(DEFAULT_RUNTIME_CONFIG);
  });

  it('falls back to the defaults when the request fails', async () => {
    const fetchFn = vi.fn(async () => Promise.reject(new TypeError('offline'))) as unknown as typeof fetch;
    expect(await loadRuntimeConfig(fetchFn)).toEqual(DEFAULT_RUNTIME_CONFIG);
  });
});
