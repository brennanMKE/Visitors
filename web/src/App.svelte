<script lang="ts">
  import { onMount } from 'svelte';
  import {
    acceptInvite,
    fetchMe,
    fetchSites,
    inviteToken,
    reportURL,
    signIn,
    SignedOut,
    type Me,
    type Site,
  } from './lib/api';
  import AdminPanel from './lib/AdminPanel.svelte';
  import { adminHash, hashFor, isAIReport, parseHash, periodLabel, reportLabel, type Route } from './lib/route';
  import SitePicker from './lib/SitePicker.svelte';
  import { loadPins, savePins } from './lib/sites';

  let me = $state<Me | null>(null);
  let sites = $state<Site[]>([]);
  let route = $state<Route>(parseHash(location.hash));
  let error = $state('');
  let loading = $state(true);
  let copied = $state(false);
  let pins = $state<Set<string>>(loadPins());

  // An invite link, /invite/<token>: the SPA is served there and redeems it.
  let token = $state(inviteToken(location.pathname));
  let accepting = $state(false);
  let inviteError = $state('');

  const isAdmin = $derived(me?.role === 'admin');
  const canRead = $derived(me?.role === 'admin' || me?.role === 'reader');
  const showAdmin = $derived(isAdmin && !!me?.invites && !!route.admin);

  // No site in the URL: the first pinned one, else the first alphabetically.
  const fallback = $derived(
    sites.filter((s) => pins.has(s.name)).sort((a, b) => a.name.localeCompare(b.name))[0] ?? sites[0],
  );
  const site = $derived(sites.find((s) => s.name === route.site) ?? fallback);
  const report = $derived(site?.reports.find((r) => r.name === route.report) ?? site?.reports[0]);

  // The report menu in two sections, People then AI agents (only if the site has any).
  const reportGroups = $derived(
    [
      { label: 'People', reports: site?.reports.filter((r) => !isAIReport(r.name)) ?? [] },
      { label: 'AI agents', reports: site?.reports.filter((r) => isAIReport(r.name)) ?? [] },
    ].filter((g) => g.reports.length),
  );
  // The same period on the other side, for the People / AI agents switch.
  const counterpart = $derived.by(() => {
    if (!site || !report) return undefined;
    const other = isAIReport(report.name) ? report.name.replace(/-ai$/, '') : `${report.name}-ai`;
    return site.reports.find((r) => r.name === other);
  });

  async function load() {
    loading = true;
    error = '';
    try {
      me = await fetchMe();
      sites = me.role === 'admin' || me.role === 'reader' ? await fetchSites() : [];
    } catch (e) {
      if (e instanceof SignedOut) return signIn();
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    const onHash = () => (route = parseHash(location.hash));
    addEventListener('hashchange', onHash);
    load();
    return () => removeEventListener('hashchange', onHash);
  });

  function leaveInvite() {
    token = undefined;
    history.replaceState(null, '', '/');
  }

  async function accept() {
    if (!token) return;
    accepting = true;
    inviteError = '';
    try {
      await acceptInvite(token);
      leaveInvite();
      await load();
    } catch (e) {
      if (e instanceof SignedOut) return signIn();
      inviteError = e instanceof Error ? e.message : String(e);
    } finally {
      accepting = false;
    }
  }

  async function copySub() {
    if (!me) return;
    await navigator.clipboard.writeText(me.sub);
    copied = true;
    setTimeout(() => (copied = false), 1500);
  }

  function togglePin(name: string) {
    const next = new Set(pins);
    if (!next.delete(name)) next.add(name);
    pins = next;
    savePins(next);
  }

  const fmtDate = (iso: string) =>
    new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
</script>

<div class="shell">
  <header>
    <h1><a href="#/" class="home">Visitors</a></h1>
    {#if !token && !showAdmin && canRead && site && report}
      <div class="pickers">
        <SitePicker
          {sites}
          current={site.name}
          {pins}
          onselect={(name) => (location.hash = hashFor(name))}
          ontogglepin={togglePin}
        />
        <select
          aria-label="Report"
          value={report.name}
          onchange={(e) => (location.hash = hashFor(site.name, e.currentTarget.value))}
        >
          {#each reportGroups as g (g.label)}
            <optgroup label={g.label}>
              {#each g.reports as r (r.name)}
                <option value={r.name}>{periodLabel(r.name)}</option>
              {/each}
            </optgroup>
          {/each}
        </select>
        {#if counterpart}
          <a class="kind" href={hashFor(site.name, counterpart.name)}>
            {isAIReport(report.name) ? 'People' : 'AI agents'}
          </a>
        {/if}
        <span class="muted meta">Updated {fmtDate(report.modified)}</span>
        <a class="muted meta" href={reportURL(site.name, report.name)} target="_blank" rel="noopener">Open full page</a>
        {#if report.json}
          <a class="muted meta" href={reportURL(site.name, report.name, 'json')} download>Download JSON</a>
        {/if}
      </div>
    {/if}
    {#if me}
      <div class="who">
        {#if isAdmin && me.invites && !token}
          {#if showAdmin}
            <a href={site ? hashFor(site.name) : '#/'}>Reports</a>
          {:else}
            <a href={adminHash}>Access</a>
          {/if}
        {/if}
        <span class="meta">{me.name || me.email || 'Signed in'}</span>
        <form method="post" action="/auth/logout">
          <button type="submit" class="link">Sign out</button>
        </form>
      </div>
    {/if}
  </header>

  {#if loading}
    <p class="notice">Loading…</p>
  {:else if error}
    <div class="notice">
      <p>Something went wrong: <code>{error}</code></p>
      <button onclick={load}>Try again</button>
    </div>
  {:else if me && token}
    <div class="notice card">
      {#if isAdmin}
        <h2>This invite is for someone else</h2>
        <p>You're the admin and can already read every report. Send this link to the person it was made for.</p>
        <p><button onclick={leaveInvite}>Go to reports</button></p>
      {:else}
        <h2>You've been invited</h2>
        <p>
          Accept to add the reports this invite shares to
          <strong>{me.email || me.name || 'this account'}</strong>.
        </p>
        {#if inviteError}<p class="error" role="alert">{inviteError}</p>{/if}
        <p class="buttons">
          <button class="primary" disabled={accepting} onclick={accept}>{accepting ? 'Accepting…' : 'Accept invite'}</button>
          {#if canRead}<button onclick={leaveInvite}>Not now</button>{/if}
        </p>
      {/if}
    </div>
  {:else if me && !canRead}
    <div class="notice card">
      {#if !me.ownerConfigured}
        <h2>Finish setup</h2>
        <p>
          No owner is configured, so no reports are shown to anyone. To make this account the owner, set
          <code>OWNER_SUB</code> in <code>/etc/visitors/config.env</code> to this subject and restart the service:
        </p>
        <p class="sub"><code>{me.sub}</code> <button onclick={copySub}>{copied ? 'Copied' : 'Copy'}</button></p>
        {#if me.email}<p class="muted">Signed in as {me.email}.</p>{/if}
      {:else}
        <h2>No access</h2>
        <p>
          This account can't view any reports. If you were sent an invite link, open it while signed in as
          {me.email || 'this account'}.
        </p>
      {/if}
    </div>
  {:else if showAdmin}
    <AdminPanel {sites} issuerHost={me?.issuerHost ?? 'the sign-in provider'} />
  {:else if sites.length === 0}
    <div class="notice card">
      {#if isAdmin}
        <h2>No reports yet</h2>
        <p>Reports appear here after the weekly GoAccess run writes them to the reports folder.</p>
      {:else}
        <h2>Nothing shared with you yet</h2>
        <p>The admin hasn't given this account any reports. Ask them to add some.</p>
      {/if}
    </div>
  {:else if site && report}
    <!-- sandbox matches the server's CSP: scripts run in an opaque origin; downloads allowed for Export as JSON. -->
    <iframe
      title="{site.name} — {reportLabel(report.name)}"
      src={reportURL(site.name, report.name)}
      sandbox="allow-scripts allow-downloads"
    ></iframe>
  {/if}
</div>

<style>
  /* Pinned to the viewport so the outer page can never scroll: only the
     report frame scrolls. A report's scrollIntoView can otherwise nudge the
     page up under the browser's toolbar. */
  .shell {
    position: fixed;
    inset: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  header {
    flex: none;
    display: flex;
    align-items: center;
    gap: 0.6rem 1.25rem;
    padding: 0.6rem 1.25rem;
    border-bottom: 1px solid var(--line);
    background: var(--panel);
  }

  h1 {
    font-size: 1.05rem;
    margin: 0;
    letter-spacing: 0.02em;
  }

  .who {
    margin-left: auto;
    display: flex;
    gap: 0.9rem;
    align-items: center;
    color: var(--muted);
  }

  .who form {
    margin: 0;
  }

  .home {
    color: inherit;
    text-decoration: none;
  }

  .kind {
    padding: 0.3rem 0.65rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    color: var(--accent);
    text-decoration: none;
    white-space: nowrap;
  }

  .kind:hover {
    border-color: var(--accent);
  }

  .who a {
    color: var(--accent);
    text-decoration: none;
  }

  .buttons {
    display: flex;
    gap: 0.6rem;
  }

  .primary {
    padding: 0.4rem 0.9rem;
    border: 1px solid var(--accent);
    border-radius: 8px;
    background: var(--accent);
    color: #fff;
    cursor: pointer;
  }

  .primary:disabled {
    opacity: 0.6;
  }

  .error {
    color: #c0392b;
  }

  .link {
    background: none;
    border: 0;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
  }

  iframe {
    display: block;
    flex: 1;
    min-height: 0;
    width: 100%;
    border: 0;
    background: #fff;
  }

  .muted {
    color: var(--muted);
  }

  a.muted {
    text-decoration: none;
  }

  a.muted:hover {
    color: var(--accent);
  }

  .notice {
    overflow-y: auto;
    padding: 2rem 1.25rem;
  }

  .card {
    max-width: 36rem;
    margin: 3rem auto;
    padding: 1.5rem 1.75rem;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 10px;
  }

  .card h2 {
    margin-top: 0;
    font-size: 1.1rem;
  }

  .sub {
    display: flex;
    gap: 0.6rem;
    align-items: center;
    word-break: break-all;
  }

  .pickers {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
    min-width: 0;
  }

  select {
    font: inherit;
    padding: 0.35rem 0.5rem;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg);
    color: var(--text);
  }

  @media (max-width: 720px) {
    header {
      flex-wrap: wrap;
    }

    .pickers {
      order: 3;
      flex-basis: 100%;
    }

    .meta {
      display: none;
    }
  }
</style>
