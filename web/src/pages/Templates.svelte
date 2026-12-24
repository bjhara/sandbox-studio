<script lang="ts">
  import { onMount } from 'svelte'
  import { api, get, message, post, type Meta, type Template } from '../lib/api'
  import Dialog from '../lib/Dialog.svelte'
  import { ago, packageNames } from '../lib/format'
  import { go } from '../lib/state.svelte'

  let { meta }: { meta: Meta } = $props()
  let list = $state<Template[] | null>(null)
  let broken = $state<string[]>([])
  let error = $state('')
  let busy = $state('')
  let removing = $state<Template | null>(null)
  let file: HTMLInputElement

  async function load() {
    const r = await get<{ templates: Template[]; broken: string[] }>('/templates')
    list = r.templates
    broken = r.broken
  }
  onMount(() => void act('', load))

  async function act(id: string, f: () => Promise<unknown>) {
    busy = id
    error = ''
    try {
      await f()
    } catch (e) {
      error = message(e)
    } finally {
      busy = ''
    }
  }
  const prebuild = (t: Template) => act(t.id, async () => go('/launches/' + (await post<{ id: string }>(`/templates/${t.id}/prebuild`)).id))
  const drop = (t: Template) => act(t.id, async () => { await api('DELETE', `/templates/${t.id}/prebuild`); await load() })
  const remove = (t: Template) => act(t.id, async () => { removing = null; await api('DELETE', `/templates/${t.id}`); await load() })
  const pick = () => act('', async () => {
    const f = file.files?.[0]
    if (!f) return
    await post('/templates/import', await f.text()).finally(() => (file.value = ''))
    await load()
  })
</script>

<div class="row between">
  <h1>Templates</h1>
  <div class="row">
    <input bind:this={file} type="file" accept=".yaml,.yml" hidden onchange={pick} />
    <button onclick={() => file.click()}>Import</button>
    <a class="button" href="/templates/new">New template</a>
  </div>
</div>
{#if error}<div class="notice bad" role="alert">{error}</div>{/if}
{#each broken as b (b)}<div class="notice">This template file cannot be read. {b}</div>{/each}

{#if list}
  <ul>
    {#each list as t (t.id)}
      <li>
        <div class="info">
          <h2><a href="/new?template={t.id}">{t.name}</a></h2>
          {#if t.description}<p>{t.description}</p>{/if}
          <p class="hint">{t.spec.size} · {packageNames(t.spec.packages ?? [], meta.packages).join(', ') || 'no packages'}</p>
          {#if t.prebuilt}
            <p class="hint">
              {t.prebuiltState === 'ready' ? `Prebuilt ${ago(t.prebuilt.builtAt)}: launches skip the installation.` : 'The prebuilt image no longer matches this template, so it is not used.'}
              <button class="plain small" disabled={busy === t.id} onclick={() => drop(t)}>Remove image</button>
            </p>
          {/if}
        </div>
        <div class="row">
          <a class="button small" href="/new?template={t.id}">Use</a>
          <a class="button small" href="/templates/{t.id}">Edit</a>
          {#if t.spec.packages?.length}<button class="small" disabled={busy === t.id} onclick={() => prebuild(t)}>{t.prebuilt ? 'Rebuild' : 'Prebuild'}</button>{/if}
          <a class="button small" href="/api/templates/{t.id}/export" download>Export</a>
          <button class="small danger" disabled={busy === t.id} onclick={() => (removing = t)}>Delete</button>
        </div>
      </li>
    {:else}
      <li class="muted">No templates yet. Create one, or save one from the New sandbox page.</li>
    {/each}
  </ul>
  <p class="hint">Prebuilding installs a template's packages once in a temporary sandbox and keeps a copy with Docker. That takes a few minutes of compute. Templates are files in <code>{meta.folder}</code>.</p>
{/if}

{#if removing}
  {const t = $derived(removing)}
  <Dialog title="Delete {t.name}?" onclose={() => (removing = null)}>
    <p>Sandboxes you made from it are not affected.{#if t.prebuilt} Its prebuilt image is deleted too.{/if}</p>
    <div class="row"><button class="danger" onclick={() => remove(t)}>Delete template</button><button onclick={() => (removing = null)}>Cancel</button></div>
  </Dialog>
{/if}

<style>
  ul { list-style: none; margin: 0; padding: 0 1.25rem; background: var(--surface); border: 1px solid var(--line); border-radius: 12px; }
  li { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 0.75rem 1.5rem; padding: 1rem 0; border-top: 1px solid var(--line); }
  li:first-child { border-top: 0; }
  .info { flex: 1 1 20rem; min-width: 0; }
  h2 a { color: inherit; }
</style>
