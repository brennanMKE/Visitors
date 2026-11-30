<script lang="ts">
  import type { Site } from './api';
  import { buildPicker, subdomain } from './sites';

  interface Props {
    sites: Site[];
    current?: string;
    pins: ReadonlySet<string>;
    onselect: (name: string) => void;
    ontogglepin: (name: string) => void;
  }

  let { sites, current, pins, onselect, ontogglepin }: Props = $props();

  let dialog = $state<HTMLDialogElement>();
  let filter = $state('');

  const picker = $derived(buildPicker(sites, pins, filter));
  const first = $derived(picker.pinned[0] ?? picker.groups[0]?.sites[0]);

  function open() {
    filter = '';
    dialog?.showModal();
  }

  function choose(name: string) {
    dialog?.close();
    onselect(name);
  }

  // A click on the backdrop lands on the dialog element itself.
  function onDialogClick(e: MouseEvent) {
    if (e.target === dialog) dialog?.close();
  }

  function onFilterKey(e: KeyboardEvent) {
    if (e.key === 'Enter' && first) {
      e.preventDefault();
      choose(first.name);
    }
  }
</script>

{#snippet row(s: Site, label: string, rest: string)}
  <li class:current={s.name === current}>
    <button type="button" class="pick" onclick={() => choose(s.name)} aria-current={s.name === current ? 'true' : undefined}>
      <span class="label">{label}</span>{#if rest}<span class="rest">{rest}</span>{/if}
    </button>
    <button
      type="button"
      class="pin"
      class:on={pins.has(s.name)}
      aria-pressed={pins.has(s.name)}
      aria-label="{pins.has(s.name) ? 'Unpin' : 'Pin'} {s.name}"
      title={pins.has(s.name) ? 'Unpin' : 'Pin to top'}
      onclick={() => ontogglepin(s.name)}>{pins.has(s.name) ? '★' : '☆'}</button
    >
  </li>
{/snippet}

<button type="button" class="trigger" onclick={open} aria-haspopup="dialog">
  <span class="name">{current ?? 'Choose a site'}</span>
  <span class="chev" aria-hidden="true">▾</span>
</button>

<dialog bind:this={dialog} onclick={onDialogClick} aria-label="Choose a site">
  <div class="panel">
    <div class="top">
      <!-- svelte-ignore a11y_autofocus -->
      <input
        type="search"
        placeholder="Filter {sites.length} sites"
        aria-label="Filter sites"
        bind:value={filter}
        onkeydown={onFilterKey}
        autofocus
      />
      <button type="button" class="close" onclick={() => dialog?.close()} aria-label="Close">✕</button>
    </div>

    <div class="list">
      {#if picker.pinned.length}
        <section>
          <h3>Pinned</h3>
          <ul>
            {#each picker.pinned as s (s.name)}
              {@render row(s, s.name, '')}
            {/each}
          </ul>
        </section>
      {/if}

      {#each picker.groups as g (g.domain)}
        <section>
          <h3>{g.domain}</h3>
          <ul>
            {#each g.sites as s (s.name)}
              {@const sub = subdomain(s.name)}
              {@render row(s, sub || s.name, sub ? '.' + g.domain : '')}
            {/each}
          </ul>
        </section>
      {/each}

      {#if !picker.pinned.length && !picker.groups.length}
        <p class="empty">No site matches “{filter}”.</p>
      {/if}
    </div>
  </div>
</dialog>

<style>
  .trigger {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    max-width: 22rem;
    padding: 0.35rem 0.7rem;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg);
    cursor: pointer;
    font-weight: 600;
  }

  .trigger:hover {
    border-color: var(--accent);
  }

  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chev {
    color: var(--muted);
    font-size: 0.8em;
  }

  dialog {
    width: min(30rem, calc(100vw - 2rem));
    max-height: min(40rem, calc(100vh - 4rem));
    margin: 4rem auto auto;
    padding: 0;
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--panel);
    color: var(--text);
    box-shadow: 0 18px 50px rgb(0 0 0 / 0.25);
  }

  dialog::backdrop {
    background: rgb(0 0 0 / 0.35);
  }

  .panel {
    display: flex;
    flex-direction: column;
    max-height: inherit;
  }

  .top {
    display: flex;
    gap: 0.5rem;
    padding: 0.75rem;
    border-bottom: 1px solid var(--line);
  }

  input {
    flex: 1;
    min-width: 0;
    font: inherit;
    padding: 0.45rem 0.65rem;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg);
    color: var(--text);
  }

  input:focus {
    outline: 2px solid var(--accent);
    outline-offset: -1px;
  }

  .close {
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
    padding: 0 0.4rem;
  }

  .list {
    overflow-y: auto;
    padding: 0.25rem 0.5rem 0.75rem;
  }

  h3 {
    margin: 0.75rem 0.5rem 0.25rem;
    font-size: 0.75rem;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--muted);
  }

  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li {
    display: flex;
    align-items: center;
    border-radius: 7px;
  }

  li:hover,
  li:focus-within {
    background: var(--line);
  }

  li.current {
    background: var(--accent-soft);
  }

  .pick {
    flex: 1;
    min-width: 0;
    display: flex;
    padding: 0.5rem 0.6rem;
    border: 0;
    background: none;
    text-align: left;
    cursor: pointer;
    overflow: hidden;
    white-space: nowrap;
  }

  li.current .pick {
    color: var(--accent);
    font-weight: 600;
  }

  .label {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .rest {
    color: var(--muted);
    font-weight: normal;
  }

  .pin {
    flex: none;
    width: 2.5rem;
    align-self: stretch;
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
    font-size: 1.05rem;
  }

  .pin:hover,
  .pin.on {
    color: #d79a12;
  }

  .empty {
    padding: 1rem 0.5rem;
    color: var(--muted);
  }

  @media (max-width: 560px) {
    dialog {
      width: 100vw;
      max-width: 100vw;
      height: 100dvh;
      max-height: 100dvh;
      margin: 0;
      border-radius: 0;
      border: 0;
    }

    .pick {
      padding: 0.7rem 0.6rem;
    }
  }
</style>
