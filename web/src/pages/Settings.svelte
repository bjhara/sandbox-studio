<script lang="ts">
  import { onMount } from 'svelte'
  import { api, ApiError, get, message, type Settings } from '../lib/api'
  import Copy from '../lib/Copy.svelte'
  import Logins from '../lib/Logins.svelte'
  import { app, loadChecks } from '../lib/state.svelte'

  let data = $state<Settings | null>(null)
  let error = $state('')
  let fields = $state<Record<string, string>>({})
  let saved = $state(false)

  async function load() {
    data = await get<Settings>('/settings')
  }
  onMount(() => {
    load().catch((e) => (error = message(e)))
    void loadChecks()
  })

  async function save() {
    error = ''
    fields = {}
    saved = false
    try {
      await api('PUT', '/settings', data?.settings)
      await load()
      saved = true
    } catch (e) {
      fields = e instanceof ApiError ? e.fields : {}
      error = message(e)
    }
  }
</script>

<h1>Settings</h1>

<section class="panel stack">
  <div class="row between"><h2>Logins</h2><button class="small" disabled={app.checking} onclick={loadChecks}>{app.checking ? 'Checking…' : 'Check again'}</button></div>
  <Logins />
</section>

{#if data}
  <form class="panel stack" onsubmit={(e) => { e.preventDefault(); void save() }}>
    <h2>Commits</h2>
    <p class="hint">Who commits in your sandboxes are made by. Leave empty to use the git settings on this computer.</p>
    <div class="grid">
      <label class="field"><span>Name</span><input bind:value={data.settings.gitName} placeholder={data.identity?.name ?? ''} aria-invalid={Boolean(fields['gitName'])} /></label>
      <label class="field"><span>Email</span><input bind:value={data.settings.gitEmail} placeholder={data.identity?.email ?? ''} aria-invalid={Boolean(fields['gitEmail'])} />
        <span class="hint">GitHub only shows commits as verified if this address is on your account</span></label>
    </div>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="row"><button class="primary">Save</button>{#if saved}<span role="status">Saved. New sandboxes use this.</span>{/if}</div>
  </form>

  <section class="panel stack">
    <h2>Signing key</h2>
    <p class="hint">This key was made on this computer and is copied to sandboxes that sign commits. It can only sign: it gives no access to your repositories. If a sandbox is ever compromised, delete the key on GitHub and the file <code>signing_key</code> in the folder below.</p>
    <Copy text={data.publicKey} />
  </section>
  <p class="hint">Templates and settings are in <code>{data.folder}</code>. Version {app.meta?.version}.</p>
  <p class="hint">If something goes wrong, <a href="/api/log" target="_blank">the log</a> shows what the app did. It holds no tokens or variable values, but it does name your sandboxes and repositories.</p>
{:else if error}
  <div class="notice bad" role="alert">{error}</div>
{/if}
