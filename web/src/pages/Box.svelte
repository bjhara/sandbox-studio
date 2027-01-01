<script lang="ts">
  import { onMount } from 'svelte'
  import { claudeLabel, idleMinutes, needsYou } from '../lib/activity'
  import Actions from '../lib/Actions.svelte'
  import { api, get, message, post, type Network, type Port } from '../lib/api'
  import { cloud, holdClaude, keep, loadBoxes, opened } from '../lib/cloud.svelte'
  import Copy from '../lib/Copy.svelte'
  import Dialog from '../lib/Dialog.svelte'
  import { ago, duration, keyLabel } from '../lib/format'
  import { app, go, poll } from '../lib/state.svelte'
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
  const held = $derived(box && holdClaude(box))
  let ports = $state<Port[]>([])
  let port = $state('')
  let portError = $state('')
  let portBusy = $state(false)
  let sshSetup = $state(false)

  onMount(() => void loadBoxes().then(() => (fresh = true)))

  const running = $derived(box?.status === 'running')
  $effect(() => {
    if (running && !held) opened.add(id)
  })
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

  let network = $state<Network | null>(null)
  let networkError = $state('')
  let allowing = $state('')
  // A host that can only be allowed by removing these rules.
  let asking = $state<{ host: string; patterns: string[] } | null>(null)
  $effect(() => {
    if (running) return poll(loadNetwork, 30_000)
  })
  async function loadNetwork() {
    try {
      network = await get<Network>(`/sandboxes/${id}/network`)
      networkError = ''
    } catch (e) {
      networkError = message(e)
    }
  }
  async function allow(host: string, agreed: string[] = []) {
    allowing = host
    asking = null
    try {
      const { patterns } = await post<{ patterns: string[] }>(`/sandboxes/${id}/network`, { host, agreed })
      if (patterns.length) asking = { host, patterns }
      else await loadNetwork()
    } catch (e) {
      networkError = message(e)
    } finally {
      allowing = ''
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
          <div class={["screen", { off: tab !== 0 }]}>
            {#if held}
              <div class="empty panel">
                <p>Claude has not been given its first task yet. The launch does that at the end, but the task is lost if you open Claude before.</p>
                <div class="row">
                  <a class="button primary" href="/launches/{box.task}">Go to the launch</a>
                  <button onclick={() => opened.add(id)}>Open Claude without the task</button>
                </div>
              </div>
            {:else}
              <Terminal kind="claude" {id} />
            {/if}
          </div>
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
        {#if held}
          <p class="hint">The command shows up here when Claude has been given its first task.</p>
        {:else}
          <Copy text={box.attach} />
          <p class="hint">{keyLabel(box.detachKeys)} leaves the session and keeps Claude working. The keys work here too.</p>
        {/if}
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
      <section class="stack tight">
        <h2>Network</h2>
        {#if network?.blocked.length}
          <p class="hint">These hosts were blocked by your Docker account or the rules of this sandbox. Allowing one takes a few minutes and only affects this sandbox.</p>
          <ul>
            {#each network.blocked as h (h.host)}
              <li>
                <span title={[h.rule, h.reason].filter(Boolean).join(': ') || undefined}><code>{h.host}</code><span class="hint">{h.waiting ? 'Allowed, wait a few minutes' : `Blocked ${h.count === 1 ? 'once' : `${h.count} times`}, ${ago(h.last_seen, now)}`}</span></span>
                {#if !h.waiting}<button class="small" aria-label="Allow {h.host}" disabled={!running || Boolean(allowing)} onclick={() => allow(h.host)}>Allow</button>{/if}
              </li>
            {/each}
          </ul>
        {:else if network}
          <p class="hint">Nothing was blocked. It takes a minute or two before something new shows up here.</p>
        {:else if !running}
          <p class="hint">Start the sandbox to see this.</p>
        {/if}
        {#if network?.allowed.length}
          <details>
            <summary>{network.allowed.length === 1 ? '1 host' : `${network.allowed.length} hosts`} reached</summary>
            <ul>{#each network.allowed as h (h.host)}<li><span><code>{h.host}</code><span class="hint">{ago(h.last_seen, now)}</span></span></li>{/each}</ul>
          </details>
        {/if}
        {#if networkError}<p class="error" role="alert">{networkError}</p>{/if}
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

{#if asking}
  {const ask = $derived(asking)}
  {const many = $derived(ask.patterns.length > 1)}
  <Dialog title="Allow {ask.host}?" onclose={() => (asking = null)}>
    <p>{many ? 'These rules block it, together with other hosts:' : 'This rule blocks it, together with other hosts:'}</p>
    <ul>{#each ask.patterns as p (p)}<li><code>{p}</code></li>{/each}</ul>
    <p>Docker cannot make an exception for one host, so {many ? 'the rules have' : 'the whole rule has'} to be removed from this sandbox. The other hosts can then be reached too, unless something else blocks them.</p>
    <div class="row">
      <button class="primary" onclick={() => allow(ask.host, ask.patterns)}>{many ? 'Remove the rules' : 'Remove the rule'} and allow</button>
      <button onclick={() => (asking = null)}>Cancel</button>
    </div>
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
  .screen .empty { height: 100%; align-content: center; justify-items: center; gap: 1rem; padding: 1.5rem; }
  .screen .empty p { max-width: 32rem; margin: 0; }
  .screen .row { justify-content: center; }
  aside { overflow-y: auto; align-content: start; gap: 1.75rem; }
  .soon { color: var(--sand); font-weight: 600; }
  .tight { gap: 0.6rem; }
  .port { display: flex; justify-content: space-between; align-items: center; }
  ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.5rem; }
  li { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; }
  li > span { display: grid; min-width: 0; line-height: 1.35; }
  li code { overflow-wrap: anywhere; }
  details ul { margin-top: 0.5rem; }
  summary { cursor: pointer; color: var(--muted); font-size: 0.88rem; }
  .publish { display: flex; gap: 0.5rem; }
  @media (max-width: 60rem) {
    .layout { grid-template-columns: minmax(0, 1fr); height: auto; }
    .screens, .empty { min-height: 70vh; }
  }
</style>
