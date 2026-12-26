// Hash routes: #/<site> and #/<site>/<report>. The server only ever serves
// index.html at /, so nothing here depends on server-side routing.

export interface Route {
  site?: string;
  report?: string;
  /** #/admin: the access screen. No site is named "admin" (sites have dots). */
  admin?: boolean;
}

export const adminHash = '#/admin';

export function parseHash(hash: string): Route {
  const parts = hash.replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent);
  if (parts[0] === 'admin') return { admin: true };
  return { site: parts[0], report: parts[1] };
}

export function hashFor(site: string, report?: string): string {
  const s = encodeURIComponent(site);
  return report ? `#/${s}/${encodeURIComponent(report)}` : `#/${s}`;
}

/** The AI-agent half of a report: "2026-W48-ai", "latest-ai". */
export const isAIReport = (name: string) => name.endsWith('-ai');

/** The period alone: "2026-W48" and "2026-W48-ai" → "Week 48, 2026"; "latest" → "All time". */
export function periodLabel(name: string): string {
  const base = name.replace(/-ai$/, '');
  if (base === 'latest') return 'All time';
  const m = /^(\d{4})-W(\d{2})$/.exec(base);
  return m ? `Week ${Number(m[2])}, ${m[1]}` : name;
}

/** "2026-W48" → "Week 48, 2026"; "latest-ai" → "All time · AI agents". */
export function reportLabel(name: string): string {
  return isAIReport(name) ? `${periodLabel(name)} · AI agents` : periodLabel(name);
}
