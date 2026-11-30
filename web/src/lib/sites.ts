// Site picker model: pinned sites first, then every other site grouped by its
// base domain. Groups sort by domain; inside a group the bare domain comes
// first, then subdomains alphabetically.

import type { Site } from './api';

// Public suffixes with two labels that sites could plausibly use. Anything
// else takes the last two labels as its base domain.
const twoLabelSuffixes = new Set(['co.uk', 'org.uk', 'ac.uk', 'com.au', 'net.au', 'org.au', 'co.nz', 'co.jp', 'com.br']);

/** "accounts.sstools.co" → "sstools.co"; "www.example.co.uk" → "example.co.uk". */
export function baseDomain(host: string): string {
  const labels = host.toLowerCase().split('.').filter(Boolean);
  const n = twoLabelSuffixes.has(labels.slice(-2).join('.')) ? 3 : 2;
  return labels.slice(-n).join('.');
}

/** The part before the base domain: "accounts" for accounts.sstools.co, "" for the bare domain. */
export function subdomain(host: string): string {
  const base = baseDomain(host);
  return host.length > base.length ? host.slice(0, host.length - base.length - 1) : '';
}

export interface Group {
  domain: string;
  sites: Site[];
}

export interface Picker {
  pinned: Site[];
  groups: Group[];
}

const byName = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' }).compare;

function bySubdomain(a: Site, b: Site): number {
  return byName(subdomain(a.name), subdomain(b.name)); // "" (bare domain) sorts first
}

/**
 * Splits sites into pinned (alphabetical) and grouped. A pinned site appears
 * only in the pinned list. `filter` keeps sites whose name contains it.
 */
export function buildPicker(sites: Site[], pins: ReadonlySet<string>, filter = ''): Picker {
  const q = filter.trim().toLowerCase();
  const shown = q ? sites.filter((s) => s.name.toLowerCase().includes(q)) : sites;

  const pinned = shown.filter((s) => pins.has(s.name)).sort((a, b) => byName(a.name, b.name));

  const groups = new Map<string, Site[]>();
  for (const s of shown) {
    if (pins.has(s.name)) continue;
    const d = baseDomain(s.name);
    groups.set(d, [...(groups.get(d) ?? []), s]);
  }

  return {
    pinned,
    groups: [...groups]
      .sort(([a], [b]) => byName(a, b))
      .map(([domain, list]) => ({ domain, sites: list.sort(bySubdomain) })),
  };
}

// Pins live in this browser's localStorage. The SPA itself isn't sandboxed
// (only the reports are), so storage is available; failures fall back to none.
const pinKey = 'visitors.pins';

export function loadPins(): Set<string> {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(pinKey) ?? '[]');
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);
  } catch {
    return new Set();
  }
}

export function savePins(pins: ReadonlySet<string>): void {
  try {
    localStorage.setItem(pinKey, JSON.stringify([...pins].sort()));
  } catch {
    // Private mode or storage full: pins last for this page only.
  }
}
