<script lang="ts">
  import { api, get, message, post, type Sandbox, type Work } from './api'
  import Dialog from './Dialog.svelte'
  import { changing, losses } from './format'

  let { box, onchange, compact = false, ondeleted }: { box: Sandbox; onchange: () => Promise<unknown> | void; compact?: boolean; ondeleted?: () => void } = $props()

  let busy = $state('')
  let error = $state('')
  let ask = $state<'' | 'stop' | 'delete'>('')
  let checking = $state(false)
  const wait = $derived(changing(box.status))
  let work = $state<string[] | null>(null)
  let checkError = $state('')

  async function act(label: string, f: () => Promise<unknown>) {
    busy = label
    error = ''
    try {
      await f()
      await onchange()
      return true
    } catch (e) {
      error = message(e)
      return false
    } finally {
      busy = ''
    }
  }

  async function check() {
    checking = true
    checkError = ''
    work = null
    try {
      work = losses(await get<Work>(`/sandboxes/${box.id}/work`))
    } catch (e) {
      checkError = message(e)
    } finally {
      checking = false
    }
  }

  function open(what: 'stop' | 'delete') {
    ask = what
    work = null
    checkError = ''
    // Looking inside a stopped sandbox would start it, so that is left to the user.
    if (box.status === 'running') void check()
  }

  async function confirm() {
    const what = ask
    ask = ''
    const ok = await act(what === 'stop' ? 'Stopping…' : 'Deleting…', () =>
      what === 'stop' ? post(`/sandboxes/${box.id}/stop`) : api('DELETE', `/sandboxes/${box.id}`),
    )
    if (ok && what === 'delete') ondeleted?.()
  }
</script>

<div class={["row", { compact }]}>
  {#if busy}
    <span class="muted" role="status">{busy}</span>
  {:else}
    {#if box.status === 'running'}
      {#if box.expires}<button class="small" onclick={() => act('Adding time…', () => post(`/sandboxes/${box.id}/extend`, { minutes: 60 }))}>Add 1 h</button>{/if}
      <button class="small" onclick={() => open('stop')}>Stop</button>
    {:else if box.status === 'stopped'}
      <button class="small" onclick={() => act('Starting…', () => post(`/sandboxes/${box.id}/start`))}>Start</button>
    {/if}
    <button class="small danger" disabled={wait} title={wait ? `You can delete it when it is no longer ${box.status}` : undefined} onclick={() => open('delete')}>Delete</button>
  {/if}
</div>
{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if ask}
  <Dialog title={ask === 'stop' ? `Stop ${box.name}?` : `Delete ${box.name}?`} onclose={() => (ask = '')}>
    <p>{ask === 'stop' ? 'Files are kept and you can start it again. You are not charged for compute while it is stopped.' : 'The sandbox and all its files are removed for good.'}</p>
    {#if checking}
      <p class="muted" role="status">Looking for work that is not pushed…</p>
    {:else if work?.length}
      <div class="notice">
        <strong>{ask === 'delete' ? 'This work will be lost:' : 'Not on GitHub yet:'}</strong>
        <ul>{#each work as w (w)}<li>{w}</li>{/each}</ul>
      </div>
    {:else if work}
      <p>✓ Everything is committed and pushed.</p>
    {:else if checkError}
      <p class="error">Could not check for unpushed work: {checkError}</p>
    {:else if ask === 'delete'}
      <div class="notice stack">
        <p>It is stopped, so I cannot see whether everything is pushed.</p>
        <div><button class="small" onclick={check}>Start it and check</button></div>
      </div>
    {/if}
    <div class="row">
      <button class={ask === 'delete' ? 'danger' : 'primary'} disabled={checking || wait} onclick={confirm}>
        {wait ? `Wait, it is ${box.status}…` : ask === 'stop' ? 'Stop sandbox' : work?.length ? 'Delete anyway' : 'Delete sandbox'}
      </button>
      <button onclick={() => (ask = '')}>Cancel</button>
    </div>
  </Dialog>
{/if}

<style>
  .compact { flex-wrap: nowrap; justify-content: flex-end; }
  ul { margin: 0.3rem 0 0; padding-left: 1.2rem; }
</style>
