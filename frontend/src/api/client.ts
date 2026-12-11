// Typed fetch client for the Oblak API. Every endpoint wrapper lives in src/api/.

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

async function request(path: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(`/api${path}`, {
    credentials: 'same-origin',
    ...init,
    headers: { 'Content-Type': 'application/json', ...init?.headers },
  });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new ApiError(res.status, body.error ?? res.statusText);
  }
  return res;
}

/** Calls a JSON endpoint. */
export async function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await request(path, init);
  if (res.status === 204) {
    return undefined as T;
  }
  return res.json() as Promise<T>;
}

/** Calls a plain-text endpoint (e.g. logs). */
export async function apiFetchText(path: string): Promise<string> {
  return (await request(path)).text();
}

/** True if err is an ApiError with the given HTTP status. */
export function isApiError(err: unknown, status: number): err is ApiError {
  return err instanceof ApiError && err.status === status;
}
