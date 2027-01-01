<script lang="ts">
  import { onMount } from 'svelte'
  import { api, ApiError, get, message, post, type Meta, type Sandbox, type Spec, type Template } from '../lib/api'
  import Dialog from '../lib/Dialog.svelte'
  import { dollars, freeName, keyLabel, packageNames, toName } from '../lib/format'
  import Info from '../lib/Info.svelte'
  import Logins from '../lib/Logins.svelte'
  import SpecForm from '../lib/SpecForm.svelte'
  import { app, go } from '../lib/state.svelte'

  let { meta, mode, template }: { meta: Meta; mode: 'sandbox' | 'template'; template: string } = $props()

  let spec = $state<Spec | null>(null)
  let source = $state<Template | null>(null)
  let name = $state('')
  let description = $state('')
  let errors = $state<Record<string, string>>({})
  let error = $state('')
  let busy = $state(false)
  let taken: string[] = []
  let named = false
  let saving = $state(false)
  let saved = $state('')

  onMount(async () => {
    const start = $state.snapshot(meta.defaults) as Spec
    try {
      if (template) {
        const all = await get<{ templates: Template[] }>('/templates')
        source = all.templates.find((t) => t.id === template) ?? null
        if (!source) throw new Error('This template no longer exists.')
        Object.assign(start, source.spec)
        name = source.name
        description = source.description
      }
      start.env ??= []
      start.packages ??= []
      start.network = { allow: start.network?.allow ?? [], deny: start.network?.deny ?? [] }
      start.repo.mode ||= 'none'
    } catch (e) {
      error = message(e)
      return
    }
    spec = start
    if (mode === 'sandbox') {
      taken = await get<Sandbox[]>('/sandboxes').then((l) => l.map((b) => b.name), () => [])
      suggest(source ? toName(source.name) : 'sandbox')
    }
  })

  function suggest(base: string) {
    const clean = toName(base)
    if (spec && !named && clean.length > 1) spec.name = freeName(clean, taken)
  }

  function show(e: unknown) {
    errors = e instanceof ApiError ? e.fields : {}
    error = Object.keys(errors).length ? 'Some choices need another look: ' + message(e) : message(e)
  }

  async function submit() {
    if (!spec) return
    busy = true
    error = ''
    errors = {}
    try {
      if (mode === 'sandbox') {
        const { id } = await post<{ id: string }>('/launches', { spec, template })
        go('/launches/' + id)
      } else {
        await api(template ? 'PUT' : 'POST', '/templates' + (template ? '/' + template : ''), { name, description, spec })
        go('/templates')
      }
    } catch (e) {
      show(e)
    } finally {
      busy = false
    }
  }

  async function saveAs() {
    try {
      const t = await post<Template>('/templates', { name, description, spec })
      saved = t.name
      saving = false
      error = ''
    } catch (e) {
      saving = false
      show(e)
    }
  }

  const perHour = $derived((meta.sizes.find((s) => s.id === spec?.size)?.cpus ?? 0) * meta.pricePerCpuHour)
  const blocked = $derived(mode === 'sandbox' ? app.checks.filter((c) => c.state === 'missing' && (c.id === 'docker' || c.id === 'claude' || (spec?.repo.mode !== 'none' && (c.id === 'github' || c.id === 'github-access')))) : [])
</script>

<h1>{mode === 'sandbox' ? (source ? `New sandbox from ${source.name}` : 'New sandbox') : template ? `Edit ${source?.name ?? 'template'}` : 'New template'}</h1>

{#if blocked.length}
  <div class="notice stack">
    <h2>Fix this first</h2>
    <Logins only="missing" />
  </div>
{/if}

{#if spec}
  <form class="layout" onsubmit={(e) => { e.preventDefault(); void submit() }}>
    <div class="stack">
      <section class="panel stack">
        {#if mode === 'sandbox'}
          <div class="explained">
            <Info topic="name" />
            <label class="field">
              <span>Name</span>
              <input bind:value={spec.name} oninput={() => (named = true)} spellcheck="false" autocomplete="off" aria-invalid={Boolean(errors['name'])} />
              {#if errors['name']}<span class="error">{errors['name']}</span>{/if}
            </label>
          </div>
        {:else}
          <label class="field">
            <span>Template name</span>
            <input bind:value={name} autocomplete="off" aria-invalid={Boolean(errors['templateName'])} />
            {#if errors['templateName']}<span class="error">{errors['templateName']}</span>{/if}
          </label>
          <label class="field"><span>Description</span><input bind:value={description} /></label>
        {/if}
      </section>
      <SpecForm bind:spec {meta} {mode} {errors} onrepo={suggest} />
    </div>

    <aside class="panel stack">
      <dl>
        {#if mode === 'sandbox'}<dt>Name</dt><dd>{spec.name || '–'}</dd>{/if}
        <dt>Repository</dt><dd>{spec.repo.mode === 'none' ? 'None' : spec.repo.mode === 'new' ? `New: ${spec.repo.fullName || '…'}` : spec.repo.fullName || 'Not chosen'}</dd>
        <dt>Size</dt><dd>{spec.size}{#if perHour}, {dollars(perHour)} per hour{/if}</dd>
        <dt>Runs for</dt><dd>{spec.ttl === 'none' ? 'No deadline' : `${spec.ttl.replace('h', ' h')}, then ${spec.onTimeout === 'stop' ? 'stops' : 'is deleted'}`}</dd>
        <dt>Stops when idle</dt><dd>{spec.idleStop === 'never' ? 'Never' : `After ${spec.idleStop.replace('m', ' min').replace('h', ' h')}`}</dd>
        <dt>Packages</dt><dd>{packageNames(spec.packages, meta.packages).join(', ') || 'None'}</dd>
        <dt>Attribution</dt><dd>{spec.claude.attribution ? 'On' : 'Off'}</dd>
        <dt>Detach</dt><dd>{keyLabel(spec.detachKeys)}</dd>
      </dl>
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      {#if saved}<p class="hint" role="status">Saved as the template {saved}.</p>{/if}
      <button class="primary" disabled={busy || blocked.length > 0}>{mode === 'sandbox' ? (busy ? 'Launching…' : 'Launch') : 'Save template'}</button>
      {#if mode === 'sandbox'}
        <button type="button" onclick={() => { name = source ? source.name + ' copy' : ''; saving = true }}>Save as template</button>
      {:else}
        <a class="button" href="/templates">Cancel</a>
      {/if}
    </aside>
  </form>
{:else if error}
  <div class="notice bad" role="alert">{error} <a href="/templates">See your templates</a></div>
{/if}

{#if saving}
  <Dialog title="Save as template" onclose={() => (saving = false)}>
    <form class="stack" onsubmit={(e) => { e.preventDefault(); void saveAs() }}>
      <label class="field"><span>Template name</span><input bind:value={name} required autocomplete="off" /></label>
      <label class="field"><span>Description</span><input bind:value={description} /></label>
      <p class="hint">Saves everything except the sandbox name and which repository to use.</p>
      <div class="row"><button class="primary">Save template</button><button type="button" onclick={() => (saving = false)}>Cancel</button></div>
    </form>
  </Dialog>
{/if}

<style>
  .layout { display: grid; gap: 1.5rem; grid-template-columns: minmax(0, 1fr) 17rem; align-items: start; }
  aside { position: sticky; top: 1rem; }
  dl { margin: 0; display: grid; gap: 0.15rem; }
  dt { color: var(--muted); font-size: 0.85rem; }
  dd { margin: 0 0 0.45rem; overflow-wrap: anywhere; line-height: 1.35; }
  @media (max-width: 52rem) {
    .layout { grid-template-columns: minmax(0, 1fr); }
    aside { position: static; }
  }
</style>
