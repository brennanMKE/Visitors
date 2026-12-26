<script lang="ts">
  import type { Site } from './api';
  import { reportLabel } from './route';
  import { buildPicker } from './sites';

  interface Props {
    sites: Site[];
    /** Grants, "<site>/<report>". */
    selected: string[];
  }

  let { sites, selected = $bindable() }: Props = $props();

  let filter = $state('');
  const chosen = $derived(new Set(selected));
  const picker = $derived(buildPicker(sites, new Set(), filter));
  // Grants for reports that no longer exist (an old week rotated out) stay
  // selected but can't be shown as chips; count them so they aren't a surprise.
  const known = $derived(new Set(sites.flatMap((s) => s.reports.map((r) => `${s.name}/${r.name}`))));
  const missing = $derived(selected.filter((g) => !known.has(g)).length);

  const key = (site: string, report: string) => `${site}/${report}`;

  function toggle(g: string) {
    selected = chosen.has(g) ? selected.filter((x) => x !== g) : [...selected, g];
  }

  function setSite(site: Site, on: boolean) {
    const keys = site.reports.map((r) => key(site.name, r.name));
    const rest = selected.filter((g) => !keys.includes(g));
    selected = on ? [...rest, ...keys] : rest;
  }

  const countIn = (site: Site) => site.reports.filter((r) => chosen.has(key(site.name, r.name))).length;
</script>

<div class="chooser">
  <div class="top">
    <input type="search" placeholder="Filter sites" aria-label="Filter sites" bind:value={filter} />
    <span class="muted">{selected.length} report{selected.length === 1 ? '' : 's'} selected</span>
  </div>
  {#if missing}
    <p class="muted note">{missing} selected report{missing === 1 ? ' no longer exists' : 's no longer exist'}.</p>
  {/if}
  <div class="list">
    {#each picker.groups as g (g.domain)}
      <section>
        <h4>{g.domain}</h4>
        {#each g.sites as s (s.name)}
          {@const n = countIn(s)}
          <div class="site">
            <div class="name">
              <span>{s.name}</span>
              <button type="button" class="link" onclick={() => setSite(s, n < s.reports.length)}>
                {n < s.reports.length ? 'All' : 'None'}
              </button>
            </div>
            <div class="chips">
              {#each s.reports as r (r.name)}
                {@const g = key(s.name, r.name)}
                <label class="chip" class:on={chosen.has(g)}>
                  <input type="checkbox" checked={chosen.has(g)} onchange={() => toggle(g)} />
                  {reportLabel(r.name)}
                </label>
              {/each}
            </div>
          </div>
        {/each}
      </section>
    {:else}
      <p class="muted note">No site matches “{filter}”.</p>
    {/each}
  </div>
</div>

<style>
  .chooser {
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--bg);
  }

  .top {
    display: flex;
    gap: 0.75rem;
    align-items: center;
    padding: 0.6rem;
    border-bottom: 1px solid var(--line);
  }

  input[type='search'] {
    flex: 1;
    min-width: 0;
    font: inherit;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--panel);
    color: var(--text);
  }

  .list {
    max-height: 22rem;
    overflow-y: auto;
    padding: 0 0.6rem 0.6rem;
  }

  h4 {
    margin: 0.75rem 0 0.3rem;
    font-size: 0.72rem;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--muted);
  }

  .site {
    padding: 0.35rem 0;
    border-top: 1px solid var(--line);
  }

  .name {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    margin-bottom: 0.3rem;
    font-weight: 600;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.2rem 0.55rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--panel);
    cursor: pointer;
    font-size: 0.9em;
  }

  .chip.on {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
  }

  .chip input {
    margin: 0;
  }

  .link {
    background: none;
    border: 0;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-weight: normal;
  }

  .muted {
    color: var(--muted);
  }

  .note {
    margin: 0.5rem 0.6rem;
  }
</style>
