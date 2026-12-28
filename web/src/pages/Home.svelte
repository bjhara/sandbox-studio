<script lang="ts">
  import { onMount } from 'svelte'
  import { get, type Launch, type Template } from '../lib/api'
  import { claudeLabel, hourly, idleMinutes, needsYou } from '../lib/activity'
  import Actions from '../lib/Actions.svelte'
  import { cloud, holdClaude, keep, loadBoxes, notices, setNotices } from '../lib/cloud.svelte'
  import Copy from '../lib/Copy.svelte'
  import { ago, dollars, duration, packageNames } from '../lib/format'
  import Logins from '../lib/Logins.svelte'
  import { app, poll } from '../lib/state.svelte'

  let templates = $state<Template[]>([])
  let launches = $state<Launch[]>([])
  const boxes = $derived(cloud.boxes)
  const now = $derived(cloud.now)

  onMount(() => {
    get<{ templates: Template[] }>('/templates').then((t) => (templates = t.templates), () => {})
    void loadBoxes()
    return poll(async () => (launches = await get<Launch[]>('/launches')), 4000)
  })

  const rate = $derived(app.meta?.pricePerCpuHour ?? 0)
  const total = $derived((boxes ?? []).reduce((sum, b) => sum + hourly(b, rate), 0))
  const important = $derived(app.checks.filter((c) => c.state === 'missing'))
  // A sandbox that is not finished is marked in the list below as well.
  const active = $derived(
    launches.filter((l) => l.status === 'running' || (l.status === 'failed' && (l.interrupted || now - Date.parse(l.startedAt) < 3600_000) && (!l.sandboxId || l.kind === 'prebuild' || boxes?.some((b) => b.id === l.sandboxId)))),
  )
  const dot = (s: string) => (s === 'running' ? 'running' : s === 'stopped' ? '' : s === 'error' || s === 'failed' ? 'error' : 'busy')
</script>

{#if important.length}
  <div class="notice stack">
    <h2>Set this up once</h2>
    <Logins only="missing" />
  </div>
{/if}

<section class="stack">
  <h1>Start a sandbox</h1>
  <div class="starters">
    {#each templates as t (t.id)}
      <a class="starter" href="/new?template={t.id}">
        <strong>{t.name}</strong>
        <span class="muted">{t.description || packageNames(t.spec.packages ?? [], app.meta?.packages ?? []).join(', ')}</span>
        <span class="tags">{t.spec.size}{#if t.prebuiltState === 'ready'} · prebuilt{/if}</span>
      </a>
    {/each}
    <a class="starter own" href="/new"><strong>From scratch</strong><span class="muted">Choose everything yourself</span></a>
  </div>
</section>

{#if active.length}
  <section class="stack">
    <h2>In progress</h2>
    {#each active as l (l.id)}
      <a class="launch" href="/launches/{l.id}">
        <span class="dot {l.status === 'failed' ? 'failed' : 'busy'}" aria-hidden="true"></span>
        <strong>{l.name}</strong>
        <span class="muted">{l.status === 'failed' ? 'Stopped: ' : ''}{(l.steps.find((s) => s.status === 'running') ?? l.steps.find((s) => s.status === 'failed'))?.title ?? ''}</span>
      </a>
    {/each}
  </section>
{/if}

<section class="stack">
  <div class="row between">
    <div class="row">
      <h2>Your sandboxes</h2>
      {#if total}<span class="muted" title="Docker's price for the CPUs of running sandboxes. A stopped sandbox costs nothing to run">{dollars(total)} per hour right now</span>{/if}
    </div>
    {#if notices.blocked}
      <span class="hint">Your browser blocks notifications for this page</span>
    {:else if notices.supported}
      <label class="notify"><input type="checkbox" checked={notices.on} onchange={async (e) => { const box = e.currentTarget; await setNotices(box.checked); box.checked = notices.on }} />Notify me when Claude is done or needs me</label>
    {/if}
  </div>
  {#if cloud.error}
    <p class="error" role="alert">{cloud.error}</p>
  {/if}
  {#if boxes?.length}
    <div class="scroll">
      <table>
        <thead><tr><th>Name</th><th>Status</th><th>Repository</th><th>Size</th><th>Time left</th><th><span class="hidden">Actions</span></th></tr></thead>
        <tbody>
          {#each boxes as b (b.id)}
            {const idle = $derived(idleMinutes(b, now))}
            {const left = $derived(b.expires ? Date.parse(b.expires) - now : null)}
            <tr>
              <td><a href="/sandboxes/{b.id}"><strong>{b.name}</strong></a><div class="hint">Created {ago(b.created_at, now)}</div>
                {#if b.launch}<a class="hint soon" href="/launches/{b.launch}">Launch not finished</a>{/if}
                <div class="copies">{#if !holdClaude(b)}<Copy look="link" text={b.attach} label="Copy attach" />{/if}<Copy look="link" text={b.ssh} label="Copy SSH" /></div></td>
              <td><span class="status"><span class="dot {dot(b.status)}" aria-hidden="true"></span>{b.status}</span>
                {#if claudeLabel(b)}<div class={['hint', { soon: needsYou(b) }]}>{claudeLabel(b)}{#if b.activity.claude !== 'ready'}, {ago(b.activity.claudeSince, now)}{/if}</div>{/if}</td>
              <td>{#if b.repo}<a href="https://github.com/{b.repo}" target="_blank" rel="noreferrer">{b.repo}</a>{:else}<span class="muted">–</span>{/if}</td>
              <td class="size">{b.cpus} CPU, {Math.round(b.memory_mib / 1024)} GB{#if hourly(b, rate)}<div class="hint">{dollars(hourly(b, rate))} per hour</div>{/if}</td>
              <td class={{ soon: left !== null && left < 20 * 60000 }}>
                {#if b.status === 'stopped'}<span class="muted">Paused</span>{#if b.activity.wasIdle}<div class="hint">Stopped because it was idle</div>{/if}
                {:else if left === null}No deadline
                {:else}{duration(left)}{#if b.onTimeout === 'delete'}<div class="hint">then deleted</div>{/if}{/if}
                {#if idle !== null}<div class="idle">Idle, stops in {idle} min <button class="plain small" onclick={() => keep(b.id)}>Keep running</button></div>{/if}
              </td>
              <td><Actions box={b} onchange={loadBoxes} compact /></td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if boxes}
    <p class="muted">You have no sandboxes. Pick a template above to launch one.</p>
  {:else if !cloud.error}
    <p class="muted">Loading…</p>
  {/if}
</section>

<style>
  .starters { display: grid; gap: 0.75rem; grid-template-columns: repeat(auto-fill, minmax(min(14rem, 100%), 1fr)); }
  .starter { display: grid; gap: 0.2rem; align-content: start; padding: 0.9rem 1rem; border: 1px solid var(--line); border-radius: 12px; background: var(--surface); color: var(--ink); text-decoration: none; line-height: 1.4; }
  .starter:hover { border-color: var(--accent); }
  .starter .tags { margin-top: 0.3rem; font-size: 0.85rem; color: var(--sand); }
  .own { background: none; border-style: dashed; }
  .launch { display: flex; align-items: center; gap: 0.75rem; padding: 0.7rem 1rem; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); color: var(--ink); text-decoration: none; }
  .scroll { position: relative; overflow-x: auto; border: 1px solid var(--line); border-radius: 12px; background: var(--surface); }
  table { width: 100%; min-width: 52rem; border-collapse: collapse; font-variant-numeric: tabular-nums; }
  th { text-align: left; font-size: 0.85rem; font-weight: 600; color: var(--muted); }
  th, td { padding: 0.65rem 1rem; }
  tbody tr { border-top: 1px solid var(--line); }
  .status { display: inline-flex; align-items: center; gap: 0.5rem; }
  .notify { display: inline-flex; align-items: center; gap: 0.5rem; font-weight: 400; color: var(--muted); }
  .copies { display: flex; flex-wrap: wrap; gap: 0 0.9rem; }
  .size { white-space: nowrap; }
  .idle { font-size: 0.9rem; font-weight: 400; color: var(--sand); }
  .soon { color: var(--sand); font-weight: 600; }
  .hidden { position: absolute; clip-path: inset(50%); }
</style>
