<script lang="ts">
  import { onMount } from 'svelte'
  import { claudeLabel, idleMinutes, needsYou } from '../lib/activity'
  import Actions from '../lib/Actions.svelte'
  import { api, get, message, type Port } from '../lib/api'
  import { cloud, keep, loadBoxes } from '../lib/cloud.svelte'
  import Copy from '../lib/Copy.svelte'
  import Dialog from '../lib/Dialog.svelte'
  import { duration, keyLabel } from '../lib/format'
  import { app, go } from '../lib/state.svelte'
  import Terminal from '../lib/Terminal.svelte'

  let { id }: { id: string } = $props()
  const box = $derived(cloud.boxes?.find((b) => b.id === id))
  const error = $derived(cloud.error)
  const now = $derived(cloud.now)
  // The list may be older than a sandbox that was just made.
  let fresh = $state(false)
  const missing = $derived(fresh && !box && !error)
  let shells = $state<number[]>([])
  let tab = $state<number>(0) // 0 is Claude, others are shells
  let next = 1
  let ports = $state<Port[]>([])
  let port = $state('')
  let portError = $state('')
  let portBusy = $state(false)
  let sshSetup = $state(false)

  onMount(() => void loadBoxes().then(() => (fresh = true)))

  const running = $derived(box?.status === 'running')
  $effect(() => {
    if (running) void loadPorts()
  })
  async function loadPorts() {
    ports = await get<Port[]>(`/sandboxes/${id}/ports`).catch(() => [])
  }
  async function setPort(method: 'POST' | 'DELETE', n: string | number) {
    portBusy = true
    portError = ''
    try {
      await api(method, `/sandboxes/${id}/ports/${n}`)
      port = ''
      await loadPorts()
    } catch (e) {
      portError = message(e)
    } finally {
      portBusy = false
    }
  }

  function addShell() {
    shells.push(next)
    tab = next++
  }
  function closeShell(n: number) {
    shells = shells.filter((s) => s !== n)
    if (tab === n) tab = 0
  }
  const editor = $derived(`vscode://vscode-remote/ssh-remote+${id}@sbx_cloud${app.meta?.workspace ?? ''}`)
  const idle = $derived(box ? idleMinutes(box, now) : null)
  const left = $derived(box?.expires ? Date.parse(box.expires) - now : null)
</script>

{#if missing}
  <h1>This sandbox no longer exists</h1>
  <p><a href="/">Go to your sandboxes</a></p>
{:else if box}
  <div class="row between">
    <div class="row">
      <span class="dot {running ? 'running' : box.status === 'stopped' ? '' : 'busy'}" aria-hidden="true"></span>
      <h1>{box.name}</h1>
      <span class="muted">
        {box.status}{#if running}, {left === null ? 'no deadline' : `${duration(left)} left`}{/if}
        {#if claudeLabel(box)}· <span class={{ soon: needsYou(box) }}>{claudeLabel(box)}</span>{/if}
        {#if box.repo}· <a href="https://github.com/{box.repo}" target="_blank" rel="noreferrer">{box.repo}</a>{/if}
      </span>
    </div>
    <Actions {box} onchange={loadBoxes} ondeleted={() => go('/')} />
  </div>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if box.launch}
    <div class="notice row between">
      <span>The launch did not finish, so packages or settings may be missing.</span>
      <a class="button small" href="/launches/{box.launch}">See what is left</a>
    </div>
  {/if}
  {#if idle !== null}
    <div class="notice row between">
      <span>Nothing is happening here, so the sandbox stops in {idle} min. Files are kept.</span>
      <button class="small" onclick={() => keep(id)}>Keep running</button>
    </div>
  {/if}

  <div class="layout">
    <div class="work">
      {#if running}
        <div class="tabs" role="tablist">
          <button role="tab" aria-selected={tab === 0} onclick={() => (tab = 0)}>Claude</button>
          {#each shells as n (n)}
            <span class="shell">
              <button role="tab" aria-selected={tab === n} onclick={() => (tab = n)}>Shell {n}</button>
              <button class="x" aria-label="Close shell {n}" onclick={() => closeShell(n)}>×</button>
            </span>
          {/each}
          <button class="plain" onclick={addShell}>Open a shell</button>
        </div>
        <div class="screens">
          <div class={["screen", { off: tab !== 0 }]}><Terminal kind="claude" {id} /></div>
          {#each shells as n (n)}<div class={["screen", { off: tab !== n }]}><Terminal kind="shell" {id} /></div>{/each}
        </div>
      {:else}
        <div class="empty panel">
          <p>{box.status === 'stopped' ? `This sandbox ${box.activity.wasIdle ? 'was stopped because it was idle' : 'is stopped'}. Start it to continue where you left off.` : `The sandbox is ${box.status}…`}</p>
        </div>
      {/if}
    </div>

    <aside class="stack">
      <section class="stack tight">
        <h2>Your own terminal</h2>
        <Copy text={box.attach} />
        <p class="hint">{keyLabel(box.detachKeys)} leaves the session and keeps Claude working. The keys work here too.</p>
      </section>
      <section class="stack tight">
        <h2>SSH and VS Code</h2>
        <Copy text={box.ssh} />
        <div class="row">
          <a class="button small" href={editor} target="_self">Open in VS Code</a>
          <button class="small" onclick={() => (sshSetup = true)}>Set up SSH</button>
        </div>
        <p class="hint">Set up SSH once on this computer first. VS Code also needs its Remote - SSH extension.</p>
      </section>
      <section class="stack tight">
        <h2>Public web address</h2>
        {#each ports as p (p.sandbox_port)}
          <div class="port">
            <a href={p.url} target="_blank" rel="noreferrer">Port {p.sandbox_port}</a>
            <button class="plain small danger" disabled={portBusy} onclick={() => setPort('DELETE', p.sandbox_port)}>Close</button>
          </div>
        {/each}
        <form class="publish" onsubmit={(e) => { e.preventDefault(); void setPort('POST', port) }}>
          <input inputmode="numeric" pattern="[0-9]+" required placeholder="3000" aria-label="Port" bind:value={port} disabled={!running} />
          <button class="small" disabled={!running || portBusy}>Open port</button>
        </form>
        {#if portError}<p class="error" role="alert">{portError}</p>{/if}
        <p class="hint">Anyone with the address can reach it.</p>
      </section>
    </aside>
  </div>
{:else if error}
  <div class="notice bad" role="alert">{error}</div>
{:else}
  <p class="muted">Loading…</p>
{/if}

{#if sshSetup}
  <Dialog title="Set up SSH" wide onclose={() => (sshSetup = false)}>
    <p>This adds a <code>sbx_cloud</code> entry to the SSH configuration on this computer. You only need it once, and again after updating sbx.</p>
    <Terminal kind="ssh-setup" height="16rem" />
    <form method="dialog"><button>Close</button></form>
  </Dialog>
{/if}

<style>
  .layout { display: grid; grid-template-columns: minmax(0, 1fr) 19rem; gap: 1.5rem; height: calc(100vh - 9.5rem); min-height: 26rem; }
  .work { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
  .tabs { display: flex; gap: 0.25rem; align-items: center; padding-bottom: 0.5rem; overflow-x: auto; }
  .tabs [role='tab'] { min-height: 2rem; border-color: transparent; background: none; color: var(--muted); }
  .tabs [aria-selected='true'] { background: var(--surface); border-color: var(--line); color: var(--ink); font-weight: 600; }
  .shell { display: inline-flex; }
  .x { min-height: 2rem; padding: 0 0.45rem; border-color: transparent; background: none; color: var(--muted); }
  .screens { position: relative; flex: 1; min-height: 0; }
  .screen { position: absolute; inset: 0; }
  .off { visibility: hidden; }
  .empty { flex: 1; display: grid; place-content: center; text-align: center; color: var(--muted); }
  aside { overflow-y: auto; align-content: start; gap: 1.75rem; }
  .soon { color: var(--sand); font-weight: 600; }
  .tight { gap: 0.6rem; }
  .port { display: flex; justify-content: space-between; align-items: center; }
  .publish { display: flex; gap: 0.5rem; }
  @media (max-width: 60rem) {
    .layout { grid-template-columns: minmax(0, 1fr); height: auto; }
    .screens, .empty { min-height: 70vh; }
  }
</style>
