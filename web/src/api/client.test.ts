import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, api, setUnauthorizedHandler } from './client';

function jsonResponse(body: unknown, init: ResponseInit = {}): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json', ...init.headers },
    ...init,
  });
}

describe('api client', () => {
  const fetchMock = vi.fn<typeof fetch>();

  beforeEach(() => {
    fetchMock.mockReset();
    vi.stubGlobal('fetch', fetchMock);
    setUnauthorizedHandler(null);
  });

  afterEach(() => {
    setUnauthorizedHandler(null);
    vi.unstubAllGlobals();
  });

  it('sends same-origin credentials and background refresh header when requested', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ ok: true }));

    await api.overview(undefined, true);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(url).toBe('/api/overview');
    expect(init?.method).toBe('GET');
    expect(init?.credentials).toBe('same-origin');
    const headers = init?.headers as Record<string, string>;
    expect(headers.Accept).toBe('application/json');
    expect(headers['X-Fritz-Background-Refresh']).toBe('1');
  });

  it('omits background refresh header for foreground requests', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ ok: true }));

    await api.overview();

    const [, init] = fetchMock.mock.calls[0]!;
    const headers = init?.headers as Record<string, string>;
    expect(headers['X-Fritz-Background-Refresh']).toBeUndefined();
  });

  it('sends JSON Content-Type and body for POST /api/auth/login', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ username: 'viewer', rights: ['read'] }));

    const user = await api.login({ username: 'viewer', password: 'secret-value' });

    expect(user).toEqual({ username: 'viewer', rights: ['read'] });
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(url).toBe('/api/auth/login');
    expect(init?.method).toBe('POST');
    expect(init?.credentials).toBe('same-origin');
    const headers = init?.headers as Record<string, string>;
    expect(headers['Content-Type']).toBe('application/json');
    expect(init?.body).toBe(JSON.stringify({ username: 'viewer', password: 'secret-value' }));
  });

  it('parses ApiError fields including retry_after_seconds, block_time_seconds, and Retry-After header', async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(
        {
          error: 'Too many login attempts',
          code: 'rate_limited',
          retry_after_seconds: 15,
          block_time_seconds: 42,
        },
        {
          status: 429,
          headers: { 'Retry-After': '30' },
        },
      ),
    );

    let caught: unknown;
    try {
      await api.login({ username: 'viewer', password: 'wrong' });
    } catch (err) {
      caught = err;
    }

    expect(caught).toBeInstanceOf(ApiError);
    const apiErr = caught as ApiError;
    expect(apiErr.status).toBe(429);
    expect(apiErr.message).toBe('Too many login attempts');
    expect(apiErr.code).toBe('rate_limited');
    expect(apiErr.retryAfterSeconds).toBe(42);
  });

  it('uses Retry-After header when error body omits numeric retry fields', async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(
        { error: 'Please wait', code: 'throttled' },
        { status: 429, headers: { 'Retry-After': '19' } },
      ),
    );

    await expect(api.overview()).rejects.toMatchObject({
      name: 'ApiError',
      status: 429,
      message: 'Please wait',
      code: 'throttled',
      retryAfterSeconds: 19,
    });
  });

  it('falls back cleanly when error response body is non-JSON', async () => {
    fetchMock.mockResolvedValueOnce(
      new Response('Bad Gateway', {
        status: 502,
        headers: { 'Content-Type': 'text/plain' },
      }),
    );

    await expect(api.overview()).rejects.toMatchObject({
      name: 'ApiError',
      status: 502,
      message: 'Request failed with status 502',
      retryAfterSeconds: 0,
    });
  });

  it('triggers unauthorized handler on 401 for protected endpoints', async () => {
    const onUnauthorized = vi.fn();
    setUnauthorizedHandler(onUnauthorized);
    fetchMock.mockResolvedValueOnce(jsonResponse({ error: 'Unauthorized' }, { status: 401 }));

    await expect(api.overview()).rejects.toBeInstanceOf(ApiError);
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });

  it('does not trigger unauthorized handler on 401 for authMe or login', async () => {
    const onUnauthorized = vi.fn();
    setUnauthorizedHandler(onUnauthorized);
    fetchMock.mockResolvedValueOnce(jsonResponse({ error: 'Not signed in' }, { status: 401 }));
    fetchMock.mockResolvedValueOnce(jsonResponse({ error: 'Invalid credentials' }, { status: 401 }));

    await expect(api.authMe()).rejects.toBeInstanceOf(ApiError);
    await expect(api.login({ username: 'viewer', password: 'bad' })).rejects.toBeInstanceOf(ApiError);
    expect(onUnauthorized).not.toHaveBeenCalled();
  });

  it('requests GET /api/devices with optional background header', async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse({
        hosts: [],
        summary: { total: 0, active: 0, offline: 0, lan: 0, wifi: 0, guest: 0, vpn: 0 },
      }),
    );

    const res = await api.devices(undefined, true);
    expect(res.hosts).toEqual([]);
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(url).toBe('/api/devices');
    expect(init?.method).toBe('GET');
    const headers = init?.headers as Record<string, string>;
    expect(headers['X-Fritz-Background-Refresh']).toBe('1');
  });

  it('includes sort_by and sort_dir query params on api.logs only when provided', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ total: 0, limit: 50, offset: 0, entries: [] }));
    fetchMock.mockResolvedValueOnce(jsonResponse({ total: 0, limit: 50, offset: 0, entries: [] }));

    await api.logs({ category: 'all', q: 'dhcp', limit: 50, offset: 0 });
    await api.logs({
      category: 'wifi',
      q: '',
      limit: 25,
      offset: 50,
      sort_by: 'message',
      sort_dir: 'asc',
    });

    const firstUrl = String(fetchMock.mock.calls[0]![0]);
    const secondUrl = String(fetchMock.mock.calls[1]![0]);

    expect(firstUrl).toBe('/api/logs?category=all&q=dhcp&limit=50&offset=0');
    expect(secondUrl).toBe(
      '/api/logs?category=wifi&q=&limit=25&offset=50&sort_by=message&sort_dir=asc',
    );
  });
});
