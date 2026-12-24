<script lang="ts">
  import { message, post, type Check } from './api'
  import Copy from './Copy.svelte'
  import Dialog from './Dialog.svelte'
  import Terminal from './Terminal.svelte'
  import { app, loadChecks } from './state.svelte'

  let { only = 'all' }: { only?: 'all' | 'missing' } = $props()
  const shown = $derived(only === 'all' ? app.checks : app.checks.filter((c) => c.state === 'missing'))

  const buttons: Record<string, string> = {
    'docker-login': 'Sign in to Docker',
    'claude-login': 'Log in to Claude',
    'github-login': 'Sign in to GitHub',
    'github-access': 'Give sandboxes access',
    'signing-key': 'Add my signing key',
  }
  const explain: Record<string, string> = {
    'docker-login': 'Follow the link in the terminal, then come back here.',
    'claude-login': 'Follow the instructions in the terminal. The login is stored with Docker and used by every new sandbox, so you only do this once.',
    'github-login': 'Follow the instructions in the terminal.',
    'signing-scope': 'GitHub asks for one extra permission before a signing key can be added. The key can only sign commits, not log in or push.',
  }
  const links: Record<string, [string, string]> = {
    'install-sbx': ['Install Docker Sandboxes', 'https://docs.docker.com/get-docker/sandboxes/'],
    'install-gh': ['Install the GitHub CLI', 'https://cli.github.com/'],
  }

  // GitHub's own form, filled in with what Claude needs to work on a repository.
  const newToken = 'https://github.com/settings/personal-access-tokens/new?' + new URLSearchParams({
    name: 'Sandbox Studio',
    description: 'Used by Claude in Docker sandboxes',
    expires_in: '90',
    contents: 'write',
    pull_requests: 'write',
    issues: 'write',
    workflows: 'write',
    actions: 'read',
  })

  let access = $state(false)
  let token = $state('')
  let accessError = $state('')
  let terminal = $state('')
  let publicKey = $state('')
  let busy = $state('')
  let error = $state('')

  async function fix(c: Check) {
    error = ''
    if (c.fix === 'github-access') {
      accessError = token = ''
      access = true
      return
    }
    if (c.fix !== 'signing-key') {
      terminal = c.fix
      return
    }
    busy = c.id
    try {
      const r = await post<{ needsScope?: boolean; publicKey?: string }>('/fix/' + c.fix)
      if (r.needsScope) {
        publicKey = r.publicKey ?? ''
        terminal = 'signing-scope'
      }
      await loadChecks()
    } catch (e) {
      error = message(e)
    } finally {
      busy = ''
    }
  }

  async function giveAccess(limited: boolean) {
    accessError = ''
    busy = 'github-access'
    try {
      await (limited ? post('/fix/github-token', { token }) : post('/fix/github-access'))
      token = ''
      access = false
      await loadChecks()
    } catch (e) {
      accessError = message(e)
    } finally {
      busy = ''
    }
  }

  async function finished(code: number) {
    if (code !== 0) return
    const was = terminal
    terminal = ''
    if (was === 'signing-scope') {
      await post('/fix/signing-key').catch((e) => (error = message(e)))
    }
    await loadChecks()
  }
</script>

<ul>
  {#each shown as c (c.id)}
    <li>
      <span class="dot {c.state}" aria-hidden="true"></span>
      <div class="text">
        <strong>{c.title}</strong>
        <span class="muted">{c.detail}</span>
      </div>
      {#if links[c.fix]}
        <a class="button small" href={links[c.fix]![1]} target="_blank" rel="noreferrer">{links[c.fix]![0]}</a>
      {:else if c.fix}
        <button class="small" disabled={busy === c.id} onclick={() => fix(c)}>{c.state === 'ok' ? 'Change' : (buttons[c.fix] ?? 'Fix')}</button>
      {/if}
    </li>
  {/each}
</ul>
{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if access}
  <Dialog title="GitHub in sandboxes" wide onclose={() => (access = false)}>
    <p>Programs in a sandbox can use this access, so it is safer to limit it to the repositories you work on there.</p>
    <form class="choice" onsubmit={(e) => { e.preventDefault(); void giveAccess(true) }}>
      <h3>Only the repositories I choose</h3>
      <ol>
        <li>
          <a href={newToken} target="_blank" rel="noreferrer">Make a token on GitHub</a>. The permissions are filled in. Choose <em>Only select repositories</em>, pick them and press <em>Generate token</em>.
        </li>
        <li><label for="token">Paste the token here</label></li>
      </ol>
      <div class="paste">
        <input id="token" type="password" autocomplete="off" spellcheck="false" placeholder="github_pat_…" required bind:value={token} />
        <button class="primary" disabled={Boolean(busy)}>Use this token</button>
      </div>
      <p class="hint">
        The token is stored with Docker, not on this computer. One token covers one account or organization. You can add repositories to it later
        <a href="https://github.com/settings/personal-access-tokens" target="_blank" rel="noreferrer">on GitHub</a> without coming back here.
      </p>
    </form>
    <div class="choice">
      <h3>Everything my GitHub login can reach</h3>
      <p class="hint">Less work, but a program in a sandbox could read and change all your repositories.</p>
      <div><button type="button" disabled={Boolean(busy)} onclick={() => giveAccess(false)}>Use my GitHub login</button></div>
    </div>
    {#if accessError}<p class="error" role="alert">{accessError}</p>{/if}
    <p class="hint">New sandboxes use what you choose here.</p>
  </Dialog>
{/if}

{#if terminal}
  <Dialog title={buttons[terminal] ?? 'One more permission'} wide onclose={() => { terminal = ''; void loadChecks() }}>
    <p>{explain[terminal]}</p>
    <Terminal kind={terminal} height="22rem" onexit={finished} />
    {#if terminal === 'signing-scope'}
      <p class="hint">
        You can also add the key yourself: choose <em>Signing key</em> as the type on
        <a href="https://github.com/settings/ssh/new" target="_blank" rel="noreferrer">GitHub's key page</a> and paste this.
      </p>
      <Copy text={publicKey} />
    {/if}
    <form method="dialog" class="row"><button>Close</button></form>
  </Dialog>
{/if}

<style>
  .choice { display: grid; gap: 0.6rem; padding: 1rem; border: 1px solid var(--line); border-radius: var(--radius); }
  h3 { margin: 0; font-size: 1rem; }
  ol { margin: 0; padding-left: 1.3rem; display: grid; gap: 0.4rem; }
  ol li { display: list-item; padding: 0; border: 0; }
  .paste { display: flex; flex-wrap: wrap; gap: 0.5rem; }
  .paste input { flex: 1; min-width: min(16rem, 100%); }
  ul { list-style: none; margin: 0; padding: 0; }
  ul li { display: flex; align-items: center; gap: 0.75rem; padding: 0.55rem 0; border-top: 1px solid var(--line); }
  ul li:first-child { border-top: 0; }
  .text { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; column-gap: 0.75rem; }
</style>
