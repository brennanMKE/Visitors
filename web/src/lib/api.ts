export type Role = 'admin' | 'reader' | 'none';

export interface Me {
  sub: string;
  email?: string;
  name?: string;
  role: Role;
  ownerConfigured: boolean;
  invites: boolean; // reader invites are available
  issuerHost?: string; // the sign-in provider's host, e.g. accounts.sstools.co
}

export interface Reader {
  sub: string;
  email?: string;
  name?: string;
  label?: string;
  reports: string[]; // "<site>/<report>"
  addedAt: string;
}

export interface Invite {
  id: string;
  label: string;
  reports: string[];
  createdAt: string;
  expiresAt: string;
  expired: boolean;
}

export interface Report {
  name: string; // "latest" or an ISO week, "2026-W48"
  modified: string;
  size: number;
  json: boolean; // GoAccess also wrote <name>.json
}

export interface Site {
  name: string;
  reports: Report[];
}

/** A 401 means the session ended (expired, or signed out elsewhere). */
export class SignedOut extends Error {}

/** A non-2xx answer, carrying the server's {"error": "..."} message. */
export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: { Accept: 'application/json', ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (res.status === 401) throw new SignedOut();
  if (!res.ok) {
    let msg = `${path}: ${res.status}`;
    try {
      const j = (await res.json()) as { error?: string };
      if (j.error) msg = j.error;
    } catch {
      // not JSON
    }
    throw new APIError(msg, res.status);
  }
  return (res.status === 204 ? undefined : await res.json()) as T;
}

const getJSON = <T>(path: string) => call<T>('GET', path);

export const fetchMe = () => getJSON<Me>('/api/me');
export const fetchSites = () => getJSON<{ sites: Site[] }>('/api/sites').then((r) => r.sites);

export const acceptInvite = (token: string) => call<Reader>('POST', '/api/invites/accept', { token });

export const fetchAccess = () => getJSON<{ readers: Reader[]; invites: Invite[] }>('/api/admin/access');
export const createInvite = (label: string, reports: string[]) =>
  call<{ invite: Invite; url: string }>('POST', '/api/admin/invites', { label, reports });
export const revokeInvite = (id: string) => call<void>('DELETE', `/api/admin/invites/${encodeURIComponent(id)}`);
export const setReaderReports = (sub: string, reports: string[]) =>
  call<Reader>('PUT', `/api/admin/readers/${encodeURIComponent(sub)}`, { reports });
export const removeReader = (sub: string) => call<void>('DELETE', `/api/admin/readers/${encodeURIComponent(sub)}`);

/** The token in an invite link's path, /invite/<token>, if this is one. */
export function inviteToken(pathname: string): string | undefined {
  const m = /^\/invite\/([A-Za-z0-9_-]+)\/?$/.exec(pathname);
  return m?.[1];
}

export function reportURL(site: string, report: string, format: 'html' | 'json' = 'html'): string {
  return `/reports/${encodeURIComponent(site)}/${encodeURIComponent(report)}.${format}`;
}

/** Sends the browser to sign in, returning here afterwards. */
export function signIn(): void {
  const back = location.pathname + location.search + location.hash;
  location.assign(`/auth/login?return_to=${encodeURIComponent(back)}`);
}
