<script lang="ts">
  import { onMount } from 'svelte'
  import { api, ApiError, get, message, post, type Launch } from '../lib/api'
  import { cloud, loadBoxes } from '../lib/cloud.svelte'
  import Copy from '../lib/Copy.svelte'
  import { seconds } from '../lib/format'
  import { go, poll } from '../lib/state.svelte'

  let { id }: { id: string } = $props()
  let launch = $state<Launch | null>(null)
  let error = $state('')
  let gone = $state(false)
  let now = $state(Date.now())
  let values = $state<Record<string, string>>({})

  async function load() {
    now = Date.now()
    if (launch && launch.status !== 'running') return
    try {
      launch = await get<Launch>('/launches/' + id)
      error = ''
      if (launch.sandboxId && launch.status !== 'running') void loadBoxes()
    } catch (e) {
      error = message(e)
      gone = e instanceof ApiError && e.status === 404
    }
  }
  onMount(() => poll(load, 700))

  async function act(what: 'retry' | 'cancel') {
    error = ''
    try {
      await post(`/launches/${id}/${what}`, what === 'retry' ? { env: values } : undefined)
      launch = await get<Launch>('/launches/' + id)
    } catch (e) {
      error = message(e)
    }
  }

  async function dismiss() {
    try {
      await api('DELETE', '/launches/' + id)
      go(box ? '/' : '/templates')
    } catch (e) {
      error = message(e)
    }
  }

  const box = $derived(launch?.kind === 'sandbox')
  // Attaching opens Claude, and a launch cannot give the first task after that,
  // not even when it is tried again.
  const attach = $derived.by(() => {
    if (!launch || launch.status === 'running' || launch.steps.some((s) => s.id === 'prompt' && s.status !== 'done')) return ''
    return cloud.boxes?.find((b) => b.id === launch?.sandboxId)?.attach
  })
  const title = $derived.by(() => {
    if (!launch) return 'Launch'
    const n = launch.name
    if (!box) return { running: `Prebuilding ${n}`, done: `${n} is prebuilt`, warning: `${n} is prebuilt`, failed: `Could not prebuild ${n}` }[launch.status]
    return { running: `Launching ${n}`, done: `${n} is ready`, warning: `${n} is ready, with a problem`, failed: launch.sandboxId ? `${n} is not finished` : `${n} did not launch` }[launch.status]
  })
  const mark = { waiting: '', running: '', done: '✓', warning: '!', failed: '✕' }
</script>

{#if launch}
  <div class="row between">
    <h1 aria-live="polite">{title}</h1>
    <div class="row">
      {#if launch.status === 'running'}<button onclick={() => act('cancel')}>Cancel</button>{/if}
      {#if launch.status === 'failed'}<button class="plain" onclick={dismiss}>Dismiss</button>{/if}
      {#if (launch.status === 'failed' || launch.status === 'warning') && !launch.needs.length}<button onclick={() => act('retry')}>Try again from there</button>{/if}
      {#if box && attach}<Copy look="button" text={attach} label="Copy attach" />{/if}
      {#if box && launch.sandboxId && launch.status !== 'running'}<a class="button primary" href="/sandboxes/{launch.sandboxId}">Open sandbox</a>{/if}
      {#if !box && launch.status === 'done'}<a class="button primary" href="/templates">Back to templates</a>{/if}
    </div>
  </div>
  {#if launch.status === 'failed' && launch.sandboxId}
    <p class="muted">The sandbox exists and may cost money while it runs. Try again, or delete it from the <a href="/">list</a>.</p>
  {/if}
  {#if launch.status === 'failed' && launch.needs.length}
    <form class="notice stack" onsubmit={(e) => { e.preventDefault(); void act('retry') }}>
      <p>Type the values of these variables again to continue. The app does not save them on your computer.</p>
      {#each launch.needs as key (key)}
        <label class="field"><span class="code">{key}</span><input class="code" required autocomplete="off" spellcheck="false" bind:value={values[key]} /></label>
      {/each}
      <div><button class="primary">Try again from there</button></div>
    </form>
  {/if}
  <ol>
    {#each launch.steps as s (s.id)}
      <li class={s.status}>
        <span class="mark" aria-hidden="true">{#if s.status === 'running'}<span class="spinner spin"></span>{:else}{mark[s.status]}{/if}</span>
        <div class="body">
          <div class="row between">
            <strong>{s.title}</strong>
            {#if s.status === 'running' || Date.parse(s.endedAt) >= Date.parse(s.startedAt)}<span class="muted time">{seconds(s.startedAt, s.status === 'running' ? now : s.endedAt)}</span>{/if}
          </div>
          {#if s.error}<p class="error">{s.error}</p>{/if}
          {#if s.lines.length}
            {#if s.status === 'running' || s.id === 'check'}
              <pre>{s.lines.slice(-14).join('\n')}</pre>
            {:else}
              <details open={s.status === 'failed' || s.status === 'warning'}><summary>Details</summary><pre>{s.lines.join('\n')}</pre></details>
            {/if}
          {/if}
        </div>
      </li>
    {/each}
  </ol>
{/if}
{#if error}
  <div class="notice bad" role="alert">{error}{#if gone} <a href="/">Go to your sandboxes</a>{/if}</div>
{/if}

<style>
  ol { list-style: none; margin: 0; padding: 0.5rem 1.25rem; background: var(--surface); border: 1px solid var(--line); border-radius: 12px; }
  li { display: grid; grid-template-columns: 1.5rem minmax(0, 1fr); gap: 0.75rem; padding: 0.75rem 0; border-top: 1px solid var(--line); }
  li:first-child { border-top: 0; }
  .waiting { color: var(--muted); }
  .waiting strong { font-weight: 400; }
  .mark { width: 1.5rem; height: 1.5rem; display: grid; place-items: center; border-radius: 50%; font-size: 0.85rem; font-weight: 700; }
  .waiting .mark { border: 1px solid var(--line); }
  .done .mark { color: var(--good); background: color-mix(in oklab, var(--good) 15%, transparent); }
  .warning .mark { color: var(--sand); background: color-mix(in oklab, var(--sand) 18%, transparent); }
  .failed .mark { color: var(--bad); background: color-mix(in oklab, var(--bad) 15%, transparent); }
  .spinner { width: 1.1rem; height: 1.1rem; border: 2px solid var(--line); border-top-color: var(--accent); border-radius: 50%; }
  .time { font-variant-numeric: tabular-nums; font-size: 0.88rem; }
  pre { margin: 0.4rem 0 0; padding: 0.6rem 0.8rem; background: var(--sunken); border-radius: var(--radius); white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.5; max-height: 24rem; overflow-y: auto; }
  summary { cursor: pointer; color: var(--muted); font-size: 0.88rem; }
</style>
