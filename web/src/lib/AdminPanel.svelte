<script lang="ts">
  import { onMount } from 'svelte';
  import {
    createInvite,
    fetchAccess,
    removeReader,
    revokeInvite,
    setReaderReports,
    type Invite,
    type Reader,
    type Site,
  } from './api';
  import ReportChooser from './ReportChooser.svelte';

  interface Props {
    sites: Site[];
    /** Where the provider lives, for the "they also need an account" note. */
    issuerHost: string;
  }

  let { sites, issuerHost }: Props = $props();

  let readers = $state<Reader[]>([]);
  let invites = $state<Invite[]>([]);
  let error = $state('');
  let loading = $state(true);

  // New invite
  let label = $state('');
  let chosen = $state<string[]>([]);
  let creating = $state(false);
  let created = $state<{ url: string; label: string } | null>(null);
  let copied = $state(false);

  // Editing one reader's reports
  let editing = $state<string | null>(null);
  let editReports = $state<string[]>([]);

  async function load() {
    try {
      ({ readers, invites } = await fetchAccess());
      error = '';
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loading = false;
    }
  }

  onMount(load);

  async function run(action: () => Promise<unknown>) {
    error = '';
    try {
      await action();
      await load();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function invite() {
    creating = true;
    await run(async () => {
      const res = await createInvite(label, chosen);
      created = { url: res.url, label: res.invite.label };
      copied = false;
      label = '';
      chosen = [];
    });
    creating = false;
  }

  async function copy(text: string) {
    await navigator.clipboard.writeText(text);
    copied = true;
    setTimeout(() => (copied = false), 1500);
  }

  function startEdit(r: Reader) {
    editing = r.sub;
    editReports = [...r.reports];
  }

  async function saveEdit(sub: string) {
    await run(() => setReaderReports(sub, editReports));
    editing = null;
  }

  function remove(r: Reader) {
    if (confirm(`Remove ${who(r)}? They lose access to every report.`)) run(() => removeReader(r.sub));
  }

  function revoke(i: Invite) {
    if (confirm(`Revoke the invite${i.label ? ` for ${i.label}` : ''}? The link stops working.`)) run(() => revokeInvite(i.id));
  }

  const who = (r: Reader) => r.name || r.email || r.label || r.sub;
  const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;
  const fmtDate = (iso: string) => new Date(iso).toLocaleDateString(undefined, { dateStyle: 'medium' });
</script>

<div class="admin">
  <h2>Access</h2>
  <p class="muted intro">
    You're the admin and can read every report. Invite others to read specific reports; each invite link works once and
    expires after 14 days.
  </p>

  {#if error}<p class="error" role="alert">{error}</p>{/if}

  <section class="card">
    <h3>Invite someone</h3>
    <label class="field">
      <span>Who is it for?</span>
      <input type="text" bind:value={label} placeholder="Name or email, for your own reference" maxlength="120" />
    </label>
    <ReportChooser {sites} bind:selected={chosen} />
    <div class="actions">
      <button type="button" class="primary" disabled={creating} onclick={invite}>
        {creating ? 'Creating…' : `Create invite link${chosen.length ? ` for ${plural(chosen.length, 'report')}` : ''}`}
      </button>
      {#if !chosen.length}<span class="muted">An invite with no reports can be given reports later.</span>{/if}
    </div>

    {#if created}
      <div class="created" role="status">
        <p>
          <strong>Invite link{created.label ? ` for ${created.label}` : ''}</strong> — copy it now; it isn't shown again.
        </p>
        <p class="link-row">
          <code>{created.url}</code>
          <button type="button" onclick={() => copy(created!.url)}>{copied ? 'Copied' : 'Copy'}</button>
        </p>
        <p class="muted">
          They also need an account at <strong>{issuerHost}</strong>. Sign-up there needs a registration code, so send
          one along with the link.
        </p>
      </div>
    {/if}
  </section>

  <section class="card">
    <h3>Readers</h3>
    {#if loading}
      <p class="muted">Loading…</p>
    {:else if !readers.length}
      <p class="muted">Nobody else has access yet.</p>
    {:else}
      <ul class="rows">
        {#each readers as r (r.sub)}
          <li>
            <div class="row">
              <div class="who">
                <strong>{who(r)}</strong>
                <span class="muted">
                  {#if r.email && r.email !== who(r)}{r.email} · {/if}{plural(r.reports.length, 'report')} · since {fmtDate(
                    r.addedAt,
                  )}
                </span>
              </div>
              {#if editing !== r.sub}
                <div class="buttons">
                  <button type="button" onclick={() => startEdit(r)}>Edit reports</button>
                  <button type="button" class="danger" onclick={() => remove(r)}>Remove</button>
                </div>
              {/if}
            </div>
            {#if editing === r.sub}
              <div class="edit">
                <ReportChooser {sites} bind:selected={editReports} />
                <div class="actions">
                  <button type="button" class="primary" onclick={() => saveEdit(r.sub)}>Save</button>
                  <button type="button" onclick={() => (editing = null)}>Cancel</button>
                </div>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  {#if invites.length}
    <section class="card">
      <h3>Pending invites</h3>
      <ul class="rows">
        {#each invites as i (i.id)}
          <li>
            <div class="row">
              <div class="who">
                <strong>{i.label || 'Unnamed invite'}</strong>
                <span class="muted">
                  {plural(i.reports.length, 'report')} · created {fmtDate(i.createdAt)} ·
                  {#if i.expired}<span class="expired">expired</span>{:else}expires {fmtDate(i.expiresAt)}{/if}
                </span>
              </div>
              <div class="buttons">
                <button type="button" class="danger" onclick={() => revoke(i)}>{i.expired ? 'Delete' : 'Revoke'}</button>
              </div>
            </div>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</div>

<style>
  .admin {
    flex: 1;
    overflow-y: auto;
    padding: 1.5rem 1.25rem 3rem;
  }

  .admin > * {
    max-width: 52rem;
    margin-left: auto;
    margin-right: auto;
  }

  h2 {
    margin-top: 0;
    font-size: 1.25rem;
  }

  .intro {
    margin-bottom: 1.25rem;
  }

  .card {
    padding: 1.1rem 1.25rem;
    margin-bottom: 1.25rem;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 10px;
  }

  h3 {
    margin: 0 0 0.8rem;
    font-size: 1rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin-bottom: 0.8rem;
  }

  .field input {
    font: inherit;
    padding: 0.45rem 0.65rem;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg);
    color: var(--text);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    align-items: center;
    margin-top: 0.8rem;
  }

  button {
    padding: 0.4rem 0.8rem;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg);
    cursor: pointer;
  }

  button:hover {
    border-color: var(--accent);
  }

  button:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }

  .danger:hover {
    border-color: #c0392b;
    color: #c0392b;
  }

  .created {
    margin-top: 1rem;
    padding: 0.8rem 1rem;
    border: 1px solid var(--accent);
    border-radius: 8px;
    background: var(--accent-soft);
  }

  .created p {
    margin: 0.3rem 0;
  }

  .link-row {
    display: flex;
    gap: 0.6rem;
    align-items: center;
  }

  .link-row code {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .rows {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  .rows li + li {
    border-top: 1px solid var(--line);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
    align-items: center;
    justify-content: space-between;
    padding: 0.6rem 0;
  }

  .who {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .buttons {
    display: flex;
    gap: 0.5rem;
  }

  .edit {
    padding-bottom: 0.8rem;
  }

  .muted {
    color: var(--muted);
  }

  .expired {
    color: #c0392b;
  }

  .error {
    padding: 0.6rem 0.9rem;
    border: 1px solid #c0392b;
    border-radius: 8px;
    color: #c0392b;
  }
</style>
