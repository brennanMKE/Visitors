export interface Me {
  sub: string;
  email?: string;
  name?: string;
  owner: boolean;
  ownerConfigured: boolean;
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

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path, { credentials: 'same-origin', headers: { Accept: 'application/json' } });
  if (res.status === 401) throw new SignedOut();
  if (!res.ok) throw new Error(`${path}: ${res.status}`);
  return res.json() as Promise<T>;
}

export const fetchMe = () => getJSON<Me>('/api/me');
export const fetchSites = () => getJSON<{ sites: Site[] }>('/api/sites').then((r) => r.sites);

export function reportURL(site: string, report: string, format: 'html' | 'json' = 'html'): string {
  return `/reports/${encodeURIComponent(site)}/${encodeURIComponent(report)}.${format}`;
}

/** Sends the browser to sign in, returning here afterwards. */
export function signIn(): void {
  const back = location.pathname + location.search + location.hash;
  location.assign(`/auth/login?return_to=${encodeURIComponent(back)}`);
}
