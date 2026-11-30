<script lang="ts">
  import { onMount } from 'svelte';
  import { fetchMe, fetchSites, reportURL, signIn, SignedOut, type Me, type Site } from './lib/api';
  import { hashFor, parseHash, reportLabel, type Route } from './lib/route';

  let me = $state<Me | null>(null);
  let sites = $state<Site[]>([]);
  let route = $state<Route>(parseHash(location.hash));
  let error = $state('');
  let loading = $state(true);
  let copied = $state(false);

  const site = $derived(sites.find((s) => s.name === route.site) ?? sites[0]);
  const report = $derived(site?.reports.find((r) => r.name === route.report) ?? site?.reports[0]);

  async function load() {
    loading = true;
    error = '';
    try {
      me = await fetchMe();
      if (me.owner) sites = await fetchSites();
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

  async function copySub() {
    if (!me) return;
    await navigator.clipboard.writeText(me.sub);
    copied = true;
    setTimeout(() => (copied = false), 1500);
  }

  const fmtDate = (iso: string) =>
    new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
</script>

<div class="shell">
  <header>
    <h1>Visitors</h1>
    {#if me}
      <div class="who">
        <span>{me.name || me.email || 'Signed in'}</span>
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
  {:else if me && !me.owner}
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
        <h2>Not authorized</h2>
        <p>This account can't view reports.</p>
      {/if}
    </div>
  {:else if sites.length === 0}
    <div class="notice card">
      <h2>No reports yet</h2>
      <p>Reports appear here after the weekly GoAccess run writes them to the reports folder.</p>
    </div>
  {:else}
    <div class="body">
      <nav aria-label="Sites">
        <ul>
          {#each sites as s (s.name)}
            <li>
              <a href={hashFor(s.name)} aria-current={s.name === site?.name ? 'page' : undefined}>{s.name}</a>
            </li>
          {/each}
        </ul>
      </nav>

      <main>
        {#if site && report}
          <div class="bar">
            <h2>{site.name}</h2>
            <label>
              <span class="muted">Report</span>
              <select
                value={report.name}
                onchange={(e) => (location.hash = hashFor(site.name, e.currentTarget.value))}
              >
                {#each site.reports as r (r.name)}
                  <option value={r.name}>{reportLabel(r.name)}</option>
                {/each}
              </select>
            </label>
            <span class="muted">Updated {fmtDate(report.modified)}</span>
            <a class="muted" href={reportURL(site.name, report.name)} target="_blank" rel="noopener">Open full page</a>
          </div>
          <!-- sandbox matches the server's CSP: scripts run, but in an opaque origin. -->
          <iframe
            title="{site.name} — {reportLabel(report.name)}"
            src={reportURL(site.name, report.name)}
            sandbox="allow-scripts"
          ></iframe>
        {/if}
      </main>
    </div>
  {/if}
</div>

<style>
  .shell {
    display: flex;
    flex-direction: column;
    height: 100%;
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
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
    display: flex;
    gap: 0.9rem;
    align-items: center;
    color: var(--muted);
  }

  .who form {
    margin: 0;
  }

  .link {
    background: none;
    border: 0;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
  }

  .body {
    display: flex;
    flex: 1;
    min-height: 0;
  }

  nav {
    width: 15rem;
    flex: none;
    overflow-y: auto;
    border-right: 1px solid var(--line);
    padding: 0.75rem 0.5rem;
  }

  nav ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  nav a {
    display: block;
    padding: 0.35rem 0.65rem;
    border-radius: 6px;
    color: var(--text);
    text-decoration: none;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  nav a:hover {
    background: var(--line);
  }

  nav a[aria-current='page'] {
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }

  main {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1.25rem;
    padding: 0.6rem 1.25rem;
    border-bottom: 1px solid var(--line);
  }

  .bar h2 {
    font-size: 1rem;
    margin: 0 auto 0 0;
  }

  .bar label {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }

  iframe {
    flex: 1;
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

  @media (max-width: 720px) {
    .body {
      flex-direction: column;
    }

    nav {
      width: auto;
      border-right: 0;
      border-bottom: 1px solid var(--line);
      max-height: 9rem;
    }
  }
</style>
