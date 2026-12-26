import { describe, expect, it } from 'vitest';
import { hashFor, parseHash, reportLabel } from './route';

describe('route', () => {
  it('round-trips a site and report', () => {
    expect(parseHash(hashFor('logs.sstools.co', '2026-W48'))).toEqual({ site: 'logs.sstools.co', report: '2026-W48' });
  });

  it('parses empty and site-only hashes', () => {
    expect(parseHash('')).toEqual({ site: undefined, report: undefined });
    expect(parseHash('#/sstools.co')).toEqual({ site: 'sstools.co', report: undefined });
  });

  it('labels reports', () => {
    expect(reportLabel('latest')).toBe('All time');
    expect(reportLabel('2026-W05')).toBe('Week 5, 2026');
    expect(reportLabel('latest-ai')).toBe('All time · AI agents');
    expect(reportLabel('2026-W48-ai')).toBe('Week 48, 2026 · AI agents');
  });
});

describe('admin route and invite links', () => {
  it('parses #/admin', () => {
    expect(parseHash('#/admin')).toEqual({ admin: true });
  });

  it('reads an invite token from the path', async () => {
    const { inviteToken } = await import('./api');
    const t = 'AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde';
    expect(inviteToken(`/invite/${t}`)).toBe(t);
    expect(inviteToken('/')).toBeUndefined();
    expect(inviteToken('/invite/')).toBeUndefined();
    expect(inviteToken('/invite/a/b')).toBeUndefined();
  });
});
