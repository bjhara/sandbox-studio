<script lang="ts">
  import { onMount } from 'svelte'
  import './app.css'
  import { needsYou } from './lib/activity'
  import { cloud, watchBoxes } from './lib/cloud.svelte'
  import { app, go, loadChecks, loadMeta, route } from './lib/state.svelte'
  import Box from './pages/Box.svelte'
  import Edit from './pages/Edit.svelte'
  import Help from './pages/Help.svelte'
  import Home from './pages/Home.svelte'
  import Launching from './pages/Launching.svelte'
  import Settings from './pages/Settings.svelte'
  import Templates from './pages/Templates.svelte'

  onMount(() => {
    void loadMeta()
    void loadChecks()
    return watchBoxes()
  })

  function follow(e: MouseEvent) {
    const a = (e.target as Element).closest?.('a')
    if (!a || e.defaultPrevented || e.button || e.ctrlKey || e.metaKey || e.shiftKey || a.target || a.hasAttribute('download')) return
    if (a.origin !== location.origin) return
    e.preventDefault()
    go(a.pathname + a.search)
  }

  const missing = $derived(app.checks.filter((c) => c.state === 'missing').length)
  const waiting = $derived(cloud.boxes?.filter(needsYou).length ?? 0)
  const parts = $derived(route.path.split('/').filter(Boolean))
  const section = $derived(['templates', 'settings', 'help'].includes(parts[0] ?? '') ? parts[0] : 'home')
</script>

<svelte:window onclick={follow} />
<svelte:head><title>{waiting ? `(${waiting}) ` : ''}Sandbox Studio</title></svelte:head>

<header>
  <a class="brand" href="/"><img src="/favicon.svg" alt="" width="26" height="26" />Sandbox Studio</a>
  <nav aria-label="Main">
    <a href="/" aria-current={section === 'home' ? 'page' : undefined}>Sandboxes</a>
    <a href="/templates" aria-current={section === 'templates' ? 'page' : undefined}>Templates</a>
    <a href="/settings" aria-current={section === 'settings' ? 'page' : undefined}>
      Settings{#if missing}<span class="count" title="{missing} to fix">{missing}</span>{/if}
    </a>
    <a href="/help" aria-current={section === 'help' ? 'page' : undefined}>Help</a>
  </nav>
  <a class="button primary" href="/new">New sandbox</a>
</header>

<main class={{ full: parts[0] === 'sandboxes' }}>
  {#if app.error}
    <div class="notice bad" role="alert">{app.error}</div>
  {:else if app.meta}
    {#if parts.length === 0}
      <Home />
    {:else if parts[0] === 'new'}
      {#key route.query.toString()}<Edit meta={app.meta} mode="sandbox" template={route.query.get('template') ?? ''} />{/key}
    {:else if parts[0] === 'launches' && parts[1]}
      {#key parts[1]}<Launching id={parts[1]} />{/key}
    {:else if parts[0] === 'sandboxes' && parts[1]}
      {#key parts[1]}<Box id={parts[1]} />{/key}
    {:else if parts[0] === 'templates' && parts[1]}
      {#key parts[1]}<Edit meta={app.meta} mode="template" template={parts[1] === 'new' ? '' : parts[1]} />{/key}
    {:else if parts[0] === 'templates'}
      <Templates meta={app.meta} />
    {:else if parts[0] === 'settings'}
      <Settings />
    {:else if parts[0] === 'help'}
      <Help meta={app.meta} />
    {:else}
      <h1>Page not found</h1>
      <p><a href="/">Go to your sandboxes</a></p>
    {/if}
  {/if}
</main>

<style>
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 1.5rem; padding: 0.6rem 1.5rem; background: var(--surface); border-bottom: 1px solid var(--line); }
  .brand { display: flex; align-items: center; gap: 0.55rem; font-weight: 650; color: var(--ink); text-decoration: none; }
  nav { display: flex; flex-wrap: wrap; gap: 0.25rem; flex: 1; }
  nav a { padding: 0.35rem 0.7rem; border-radius: var(--radius); color: var(--muted); text-decoration: none; }
  nav a:hover { color: var(--ink); }
  nav a[aria-current] { color: var(--ink); background: var(--sunken); }
  .count { margin-left: 0.4rem; padding: 0 0.4rem; border-radius: 1rem; font-size: 0.8rem; font-weight: 650; background: var(--bad); color: var(--surface); }
  main { max-width: 68rem; margin: 0 auto; padding: 2rem 1.5rem 4rem; display: grid; gap: 1.75rem; }
  main > :global(*) { min-width: 0; }
  main.full { max-width: none; padding: 1rem 1.5rem 1rem; }
  @media (max-width: 40rem) {
    header { justify-content: space-between; padding-inline: 1rem; }
    /* A row of its own, below the name and the button. */
    nav { order: 1; flex: 0 0 100%; gap: 0; }
    nav a { padding-inline: 0.5rem; }
  }
</style>
