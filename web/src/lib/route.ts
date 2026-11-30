// Hash routes: #/<site> and #/<site>/<report>. The server only ever serves
// index.html at /, so nothing here depends on server-side routing.

export interface Route {
  site?: string;
  report?: string;
}

export function parseHash(hash: string): Route {
  const parts = hash.replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent);
  return { site: parts[0], report: parts[1] };
}

export function hashFor(site: string, report?: string): string {
  const s = encodeURIComponent(site);
  return report ? `#/${s}/${encodeURIComponent(report)}` : `#/${s}`;
}

/** "2026-W48" → "Week 48, 2026"; "latest" → "All time". */
export function reportLabel(name: string): string {
  if (name === 'latest') return 'All time';
  const m = /^(\d{4})-W(\d{2})$/.exec(name);
  return m ? `Week ${Number(m[2])}, ${m[1]}` : name;
}
