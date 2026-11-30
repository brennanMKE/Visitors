import { describe, expect, it } from 'vitest';
import type { Site } from './api';
import { baseDomain, buildPicker, subdomain } from './sites';

const site = (name: string): Site => ({ name, reports: [] });
const names = (list: Site[]) => list.map((s) => s.name);

describe('baseDomain', () => {
  it('takes the last two labels', () => {
    expect(baseDomain('accounts.sstools.co')).toBe('sstools.co');
    expect(baseDomain('sstools.co')).toBe('sstools.co');
    expect(baseDomain('a.b.example.com')).toBe('example.com');
  });

  it('knows two-label suffixes', () => {
    expect(baseDomain('www.example.co.uk')).toBe('example.co.uk');
  });

  it('splits off the subdomain', () => {
    expect(subdomain('accounts.sstools.co')).toBe('accounts');
    expect(subdomain('sstools.co')).toBe('');
  });
});

describe('buildPicker', () => {
  const sites = ['www.shouteureka.com', 'go.sstools.co', 'sstools.co', 'accounts.sstools.co', 'photos.shouteureka.com', 'beerbeerbeer.me'].map(site);

  it('groups by base domain, bare domain first, then subdomains', () => {
    const p = buildPicker(sites, new Set());
    expect(p.pinned).toEqual([]);
    expect(p.groups.map((g) => g.domain)).toEqual(['beerbeerbeer.me', 'shouteureka.com', 'sstools.co']);
    expect(names(p.groups[2].sites)).toEqual(['sstools.co', 'accounts.sstools.co', 'go.sstools.co']);
    expect(names(p.groups[1].sites)).toEqual(['photos.shouteureka.com', 'www.shouteureka.com']);
  });

  it('moves pinned sites to the top and out of their group', () => {
    const p = buildPicker(sites, new Set(['go.sstools.co', 'beerbeerbeer.me']));
    expect(names(p.pinned)).toEqual(['beerbeerbeer.me', 'go.sstools.co']);
    expect(p.groups.map((g) => g.domain)).toEqual(['shouteureka.com', 'sstools.co']);
    expect(names(p.groups[1].sites)).toEqual(['sstools.co', 'accounts.sstools.co']);
  });

  it('filters by name', () => {
    const p = buildPicker(sites, new Set(['go.sstools.co']), 'SSTOOLS');
    expect(names(p.pinned)).toEqual(['go.sstools.co']);
    expect(p.groups.map((g) => g.domain)).toEqual(['sstools.co']);
  });
});
