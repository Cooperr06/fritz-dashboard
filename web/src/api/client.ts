import type {
  ApiErrorBody,
  AuthUser,
  DeviceDetailResponse,
  DevicesResponse,
  DslResponse,
  InternetResponse,
  LogCategory,
  LoginRequest,
  LogsResponse,
  NetworkResponse,
  OverviewResponse,
  SmartHomeResponse,
  SystemResponse,
  TelephonyResponse,
  TimeRange,
  WifiResponse,
} from '../types/api';

export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly retryAfterSeconds: number;

  constructor(status: number, message: string, code?: string, retryAfterSeconds = 0) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.retryAfterSeconds = retryAfterSeconds;
  }
}

type UnauthorizedHandler = () => void;

let unauthorizedHandler: UnauthorizedHandler | null = null;

export function setUnauthorizedHandler(handler: UnauthorizedHandler | null): void {
  unauthorizedHandler = handler;
}

export function triggerUnauthorized(): void {
  if (unauthorizedHandler) {
    unauthorizedHandler();
  }
}

async function parseErrorResponse(res: Response): Promise<ApiError> {
  const headerRetry = Number.parseInt(res.headers.get('Retry-After') ?? '0', 10);
  let body: Partial<ApiErrorBody> = {};
  try {
    body = (await res.json()) as Partial<ApiErrorBody>;
  } catch {
    // Non-JSON error body; keep status fallback message.
  }

  const retrySeconds = Math.max(
    0,
    Number.isFinite(body.retry_after_seconds) ? Number(body.retry_after_seconds) : 0,
    Number.isFinite(body.block_time_seconds) ? Number(body.block_time_seconds) : 0,
    Number.isFinite(headerRetry) ? headerRetry : 0,
  );

  const message =
    typeof body.error === 'string' && body.error.trim().length > 0
      ? body.error
      : `Request failed with status ${res.status}`;

  return new ApiError(res.status, message, body.code, retrySeconds);
}

interface RequestOptions {
  method?: 'GET' | 'POST';
  body?: unknown;
  signal?: AbortSignal;
  skipUnauthorizedRedirect?: boolean;
  background?: boolean;
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const {
    method = 'GET',
    body,
    signal,
    skipUnauthorizedRedirect = false,
    background = false,
  } = options;

  const headers: Record<string, string> = {
    Accept: 'application/json',
  };
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  if (background) {
    headers['X-Fritz-Background-Refresh'] = '1';
  }

  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    signal,
  });

  if (!res.ok) {
    const err = await parseErrorResponse(res);
    if (res.status === 401 && !skipUnauthorizedRedirect && unauthorizedHandler) {
      unauthorizedHandler();
    }
    throw err;
  }

  return (await res.json()) as T;
}

export const api = {
  authMe(signal?: AbortSignal): Promise<AuthUser> {
    return request<AuthUser>('/api/auth/me', {
      signal,
      skipUnauthorizedRedirect: true,
    });
  },

  login(payload: LoginRequest, signal?: AbortSignal): Promise<AuthUser> {
    return request<AuthUser>('/api/auth/login', {
      method: 'POST',
      body: payload,
      signal,
      skipUnauthorizedRedirect: true,
    });
  },

  logout(): Promise<{ status: string }> {
    return request<{ status: string }>('/api/auth/logout', {
      method: 'POST',
      skipUnauthorizedRedirect: true,
    });
  },

  overview(signal?: AbortSignal, background = false): Promise<OverviewResponse> {
    return request<OverviewResponse>('/api/overview', { signal, background });
  },

  internet(range: TimeRange, signal?: AbortSignal, background = false): Promise<InternetResponse> {
    return request<InternetResponse>(`/api/internet?range=${encodeURIComponent(range)}`, {
      signal,
      background,
    });
  },

  dsl(range: TimeRange, signal?: AbortSignal, background = false): Promise<DslResponse> {
    return request<DslResponse>(`/api/dsl?range=${encodeURIComponent(range)}`, {
      signal,
      background,
    });
  },

  network(range: TimeRange, signal?: AbortSignal, background = false): Promise<NetworkResponse> {
    return request<NetworkResponse>(`/api/network?range=${encodeURIComponent(range)}`, {
      signal,
      background,
    });
  },

  deviceDetail(
    mac: string,
    signal?: AbortSignal,
    background = false,
  ): Promise<DeviceDetailResponse> {
    return request<DeviceDetailResponse>(`/api/network/device?mac=${encodeURIComponent(mac)}`, {
      signal,
      background,
    });
  },

  devices(signal?: AbortSignal, background = false): Promise<DevicesResponse> {
    return request<DevicesResponse>('/api/devices', { signal, background });
  },

  wifi(range: TimeRange, signal?: AbortSignal, background = false): Promise<WifiResponse> {
    return request<WifiResponse>(`/api/wifi?range=${encodeURIComponent(range)}`, {
      signal,
      background,
    });
  },

  system(range: TimeRange, signal?: AbortSignal, background = false): Promise<SystemResponse> {
    return request<SystemResponse>(`/api/system?range=${encodeURIComponent(range)}`, {
      signal,
      background,
    });
  },

  logs(
    params: {
      category: LogCategory;
      q: string;
      limit: number;
      offset: number;
      sort_by?: 'ts' | 'category' | 'message';
      sort_dir?: 'asc' | 'desc';
    },
    signal?: AbortSignal,
    background = false,
  ): Promise<LogsResponse> {
    const query = new URLSearchParams({
      category: params.category,
      q: params.q,
      limit: String(params.limit),
      offset: String(params.offset),
    });
    if (params.sort_by) {
      query.set('sort_by', params.sort_by);
    }
    if (params.sort_dir) {
      query.set('sort_dir', params.sort_dir);
    }
    return request<LogsResponse>(`/api/logs?${query.toString()}`, { signal, background });
  },

  telephony(signal?: AbortSignal, background = false): Promise<TelephonyResponse> {
    return request<TelephonyResponse>('/api/telephony', { signal, background });
  },

  smarthome(signal?: AbortSignal, background = false): Promise<SmartHomeResponse> {
    return request<SmartHomeResponse>('/api/smarthome', { signal, background });
  },
};
