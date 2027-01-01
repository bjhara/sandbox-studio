<script lang="ts">
  import { get, message, type Meta, type Repo, type Spec } from './api'
  import { ago, dollars, required, sizeLabel } from './format'
  import Info from './Info.svelte'
  import { app } from './state.svelte'

  let {
    spec = $bindable(),
    meta,
    mode,
    errors,
    onrepo,
  }: { spec: Spec; meta: Meta; mode: 'sandbox' | 'template'; errors: Record<string, string>; onrepo?: (name: string) => void } = $props()

  const lifetimes: [string, string][] = [
    ['1h', '1 hour'], ['2h', '2 hours'], ['4h', '4 hours'], ['8h', '8 hours'], ['12h', '12 hours'], ['24h', '24 hours'], ['none', 'No deadline'],
  ]
  const idleTimes: [string, string][] = [['30m', 'After 30 minutes'], ['1h', 'After 1 hour'], ['2h', 'After 2 hours'], ['4h', 'After 4 hours'], ['never', 'Never']]
  const detachChoices: [string, string][] = [
    ['ctrl-x,ctrl-d', 'Ctrl+X, Ctrl+D'], ['ctrl-p,ctrl-q', 'Ctrl+P, Ctrl+Q'], ['ctrl-]', 'Ctrl+]'], ['ctrl-\\', 'Ctrl+\\ (sbx default)'],
  ]
  const models: [string, string][] = [['', 'Claude Code’s default'], ['fable', 'Fable'], ['opus', 'Opus'], ['sonnet', 'Sonnet'], ['haiku', 'Haiku']]
  const efforts: [string, string][] = [['', 'Default'], ['low', 'Low'], ['medium', 'Medium'], ['high', 'High'], ['xhigh', 'Extra high'], ['max', 'Maximum']]
  const permissions: [string, string][] = [
    ['bypassPermissions', 'Work without asking'], ['auto', 'Auto: a safety check reviews each action'],
    ['acceptEdits', 'Edit files freely, ask before commands'], ['plan', 'Plan first'], ['default', 'Ask before each action'],
  ]

  const limited = $derived(app.checks.some((c) => c.id === 'github-access' && c.limited))
  const perHour = $derived((meta.sizes.find((s) => s.id === spec.size)?.cpus ?? 0) * meta.pricePerCpuHour)
  const hours = $derived(/^\d+h$/.test(spec.ttl) ? parseInt(spec.ttl) : 0)
  const groups = $derived([...new Set(meta.packages.map((p) => p.group))])
  const extra = $derived(required(spec.packages, meta.packages))
  const chosen = $derived(new Map(spec.packages.map((p) => [p.id, p])))
  const toolsMayBeSlow = $derived(spec.size === 'micro' && spec.packages.length > 2)

  function toggle(id: string, on: boolean) {
    if (on) spec.packages.push({ id, version: '' })
    else spec.packages = spec.packages.filter((p) => p.id !== id)
  }

  let repos = $state<Repo[] | null>(null)
  let repoError = $state('')
  let branches = $state<string[]>([])
  const repo = $derived(repos?.find((r) => r.full_name === spec.repo.fullName))

  $effect(() => {
    if (mode === 'sandbox' && spec.repo.mode === 'existing' && !repos && !repoError) {
      get<Repo[]>('/repos').then((r) => (repos = r), (e) => (repoError = message(e)))
    }
  })
  $effect(() => {
    branches = []
    const name = repo?.full_name
    if (name) get<string[]>(`/repos/${name}/branches`).then((b) => { if (repo?.full_name === name) branches = b }, () => {})
  })

  const lines = (v: string) => v.split(/[\s,]+/).filter(Boolean)
  let allow = $state((spec.network.allow ?? []).join('\n'))
  let deny = $state((spec.network.deny ?? []).join('\n'))
  const advancedInUse = $derived(Boolean(spec.env.length || spec.setup || allow || deny))
  const customKeys = $derived(!detachChoices.some(([v]) => v === spec.detachKeys))
</script>

{#snippet err(key: string)}
  {#if errors[key]}<span class="error" id="err-{key}">{errors[key]}</span>{/if}
{/snippet}

<section class="panel stack">
  <div class="with-info"><h2>GitHub repository</h2><Info topic="repoMode" /></div>
  <div class="segments" role="radiogroup" aria-label="Which repository">
    {#each [['none', 'None'], ['existing', 'Existing'], ['new', 'Create new']] as [value, label] (value)}
      <label><input type="radio" name="repo" {value} bind:group={spec.repo.mode} onchange={() => (spec.repo.fullName = '')} />{label}</label>
    {/each}
  </div>
  {#if mode === 'sandbox' && spec.repo.mode === 'existing'}
    <div class="grid">
      <div class="explained">
        <Info topic="repo" />
        <label class="field">
          <span>Repository</span>
          <input list="repos" placeholder="owner/name" autocomplete="off" spellcheck="false" aria-invalid={Boolean(errors['repo'])}
            bind:value={spec.repo.fullName} onchange={() => { spec.repo.branch = ''; onrepo?.(spec.repo.fullName.split('/')[1] ?? '') }} />
          <datalist id="repos">
            {#each repos ?? [] as r (r.full_name)}<option value={r.full_name}>{r.private ? 'Private' : 'Public'} · pushed {ago(r.pushed_at)}</option>{/each}
          </datalist>
          {@render err('repo')}
          {#if repoError}<span class="error">{repoError}</span>
          {:else if !repos}<span class="hint">Loading your repositories…</span>
          {:else}<span class="hint">Type to search your {repos.length} most recent, or enter any owner/name</span>{/if}
        </label>
      </div>
      <div class="explained">
        <Info topic="branch" />
        <label class="field">
          <span>Branch</span>
          {#if branches.length}
            <select bind:value={spec.repo.branch}>
              <option value="">{repo?.default_branch} (default)</option>
              {#each branches.filter((b) => b !== repo?.default_branch) as b (b)}<option>{b}</option>{/each}
            </select>
          {:else}
            <input placeholder="Default branch" bind:value={spec.repo.branch} spellcheck="false" />
          {/if}
          {@render err('branch')}
        </label>
      </div>
    </div>
    {#if limited}<p class="hint">Sandboxes only reach the repositories you chose for your <a href="https://github.com/settings/personal-access-tokens" target="_blank" rel="noreferrer">GitHub token</a>.</p>{/if}
  {:else if spec.repo.mode === 'new'}
    {#if mode === 'sandbox'}
      {#if limited}<p class="notice">Your GitHub token for sandboxes only reaches chosen repositories, and a new one is not among them. The launch will stop after creating it. Add it to <a href="https://github.com/settings/personal-access-tokens" target="_blank" rel="noreferrer">the token</a>, then try again from there.</p>{/if}
      <div class="grid">
        <div class="explained">
          <Info topic="repoName" />
          <label class="field">
            <span>Repository name</span>
            <input bind:value={spec.repo.fullName} spellcheck="false" autocomplete="off" aria-invalid={Boolean(errors['repo'])} onchange={() => onrepo?.(spec.repo.fullName)} />
            {@render err('repo')}
          </label>
        </div>
        <div class="explained">
          <Info topic="repoDescription" />
          <label class="field"><span>Description</span><input bind:value={spec.repo.description} placeholder="Optional" /></label>
        </div>
      </div>
    {/if}
    <div class="with-info">
      <label class="check"><input type="checkbox" bind:checked={spec.repo.public} /><span>Public <span class="hint">Anyone can see it. Leave this off for a private repository.</span></span></label>
      <Info topic="repoPublic" />
    </div>
    <div class="explained">
      <Info topic="agentsMd" />
      <label class="field">
        <span>Starter AGENTS.md</span>
        <textarea class="code" rows="6" bind:value={spec.repo.agentsMd}></textarea>
        <span class="hint">Instructions for Claude and other coding agents. Committed to the new repository with a README and a .gitignore that fits your packages. Leave empty to skip it.</span>
      </label>
    </div>
  {/if}
</section>

<section class="panel stack">
  <h2>Size and lifetime</h2>
  <div class="grid">
    <div class="explained">
      <Info topic="size" />
      <label class="field">
        <span>Size</span>
        <select bind:value={spec.size}>
          {#each meta.sizes as s (s.id)}<option value={s.id}>{sizeLabel(s, meta.pricePerCpuHour)}</option>{/each}
        </select>
        <span class="hint">{meta.sizes.find((s) => s.id === spec.size)?.note}</span>
        {@render err('size')}
      </label>
    </div>
    <div class="explained">
      <Info topic="ttl" />
      <label class="field">
        <span>Run for</span>
        <select bind:value={spec.ttl} onchange={() => { if (spec.ttl === 'none') spec.onTimeout = 'stop' }}>
          {#each lifetimes as [v, l] (v)}<option value={v}>{l}</option>{/each}
          {#if !lifetimes.some(([v]) => v === spec.ttl)}<option>{spec.ttl}</option>{/if}
        </select>
        <span class="hint">{spec.ttl === 'none' ? (spec.idleStop === 'never' ? 'Costs money until you stop it, even when idle' : 'Costs money until it is stopped') : (perHour && hours ? `Costs at most ${dollars(perHour * hours)}. ` : '') + 'You can add time later'}</span>
        {@render err('ttl')}
      </label>
    </div>
    <div class="explained">
      <Info topic="onTimeout" />
      <label class="field">
        <span>When time is up</span>
        <select bind:value={spec.onTimeout} disabled={spec.ttl === 'none'}>
          <option value="stop">Stop and keep the files</option>
          <option value="delete">Delete everything</option>
        </select>
        {#if spec.onTimeout === 'delete'}<span class="hint">Work that is not pushed will be lost</span>{/if}
        {@render err('onTimeout')}
      </label>
    </div>
    <div class="explained">
      <Info topic="idleStop" />
      <label class="field">
        <span>Stop when idle</span>
        <select bind:value={spec.idleStop}>
          {#each idleTimes as [v, l] (v)}<option value={v}>{l}</option>{/each}
          {#if !idleTimes.some(([v]) => v === spec.idleStop)}<option>{spec.idleStop}</option>{/if}
        </select>
        <span class="hint">Idle means Claude is not working and nobody is typing. Files are kept. Only while Sandbox Studio is running</span>
        {@render err('idleStop')}
      </label>
    </div>
    <div class="explained">
      <Info topic="detachKeys" />
      <label class="field">
        <span>Detach keys</span>
        <select value={customKeys ? 'custom' : spec.detachKeys} onchange={(e) => (spec.detachKeys = e.currentTarget.value === 'custom' ? 'ctrl-a,d' : e.currentTarget.value)}>
          {#each detachChoices as [v, l] (v)}<option value={v}>{l}</option>{/each}
          <option value="custom">Other…</option>
        </select>
        {#if customKeys}<input class="code" aria-label="Custom detach keys" bind:value={spec.detachKeys} spellcheck="false" />{/if}
        <span class="hint">Leaves the terminal while Claude keeps working</span>
        {@render err('detachKeys')}
      </label>
    </div>
  </div>
</section>

<section class="panel stack">
  <div class="with-info"><h2>Packages</h2><Info topic="packages" /></div>
  <p class="hint">Claude Code, git, the GitHub CLI and Docker are always there.</p>
  {@render err('packages')}
  {#if toolsMayBeSlow}<p class="notice">Installing this many packages on the micro size can take more than ten minutes. Small takes one or two.</p>{/if}
  {#each groups as g (g)}
    <fieldset>
      <legend>{g}</legend>
      <div class="packages">
        {#each meta.packages.filter((p) => p.group === g) as p (p.id)}
          {const pick = $derived(chosen.get(p.id))}
          <div class={["package", { on: pick || extra.has(p.id) }]}>
            <label class="check">
              <input type="checkbox" checked={Boolean(pick) || extra.has(p.id)} disabled={!pick && extra.has(p.id)} onchange={(e) => toggle(p.id, e.currentTarget.checked)} />
              <span><strong>{p.name}</strong><span class="hint">{!pick && extra.has(p.id) ? 'Needed by another package' : p.description}</span></span>
            </label>
            {#if pick && p.versions?.length}
              <select class="version" aria-label="{p.name} version" bind:value={pick.version}>
                {#each p.versions as v (v)}<option value={v === p.default ? '' : v}>{p.labels?.[v] ?? v}</option>{/each}
              </select>
            {/if}
          </div>
        {/each}
      </div>
    </fieldset>
  {/each}
</section>

<section class="panel stack">
  <h2>Claude</h2>
  <div class="grid">
    <div class="explained">
      <Info topic="model" />
      <label class="field">
        <span>Model</span>
        <select bind:value={spec.claude.model}>
          {#each models as [v, l] (v)}<option value={v}>{l}</option>{/each}
          {#if !models.some(([v]) => v === spec.claude.model)}<option>{spec.claude.model}</option>{/if}
        </select>
        {@render err('model')}
      </label>
    </div>
    <div class="explained">
      <Info topic="effort" />
      <label class="field"><span>Effort</span>
        <select bind:value={spec.claude.effort}>{#each efforts as [v, l] (v)}<option value={v}>{l}</option>{/each}</select>
      </label>
    </div>
    <div class="explained">
      <Info topic="permissions" />
      <label class="field"><span>Permissions</span>
        <select bind:value={spec.claude.permissionMode}>{#each permissions as [v, l] (v)}<option value={v}>{l}</option>{/each}</select>
      </label>
    </div>
  </div>
  <div class="with-info">
    <label class="check"><input type="checkbox" bind:checked={spec.sign} /><span>Sign commits <span class="hint">GitHub shows them as verified once your signing key is added</span></span></label>
    <Info topic="sign" />
  </div>
  <div class="with-info">
    <label class="check"><input type="checkbox" bind:checked={spec.claude.attribution} /><span>Let Claude credit itself <span class="hint">Off means no “Co-Authored-By” or “Generated with” lines in commits and pull requests</span></span></label>
    <Info topic="attribution" />
  </div>
  <div class="explained">
    <Info topic="instructions" />
    <label class="field">
      <span>Instructions</span>
      <textarea rows="4" bind:value={spec.claude.instructions} placeholder="How you want Claude to work, in every project in this sandbox"></textarea>
      <span class="hint">Stays in the sandbox. It is not added to your repository.</span>
    </label>
  </div>
  <div class="explained">
    <Info topic="firstPrompt" />
    <label class="field">
      <span>First task</span>
      <textarea rows="3" bind:value={spec.claude.firstPrompt} placeholder="Optional. Claude starts on this as soon as the sandbox is ready"></textarea>
    </label>
  </div>
</section>

<details class="panel" open={advancedInUse || Boolean(errors['env'] || errors['network'])}>
  <summary>Variables, setup commands and network</summary>
  <div class="stack inner">
    <div class="field">
      <div class="with-info"><span class="label">Environment variables</span><Info topic="env" /></div>
      {#each spec.env as v, i (v)}
        <div class="env">
          <input class="code" placeholder="NAME" aria-label="Variable name" bind:value={v.key} spellcheck="false" />
          <input class="code" placeholder="value" aria-label="Variable value" bind:value={v.value} spellcheck="false" />
          <button type="button" class="plain danger" onclick={() => spec.env.splice(i, 1)}>Remove</button>
        </div>
      {/each}
      <div><button type="button" class="small" onclick={() => spec.env.push({ key: '', value: '' })}>Add variable</button></div>
      {@render err('env')}
      <span class="hint">Claude can read these. In a template they are saved as plain text, so keep real secrets out of it.</span>
    </div>
    <div class="explained">
      <Info topic="setup" />
      <label class="field">
        <span>Setup commands</span>
        <textarea class="code" rows="4" bind:value={spec.setup} spellcheck="false" placeholder={'pnpm install\npnpm db:migrate'}></textarea>
        <span class="hint">Bash, run in the project folder when packages and repository are in place. Stops at the first error.</span>
      </label>
    </div>
    <div class="grid">
      <div class="explained">
        <Info topic="allow" />
        <label class="field">
          <span>Also allow these hosts</span>
          <textarea class="code" rows="3" bind:value={allow} oninput={() => (spec.network.allow = lines(allow))} spellcheck="false" placeholder="api.example.com:443"></textarea>
          <span class="hint">Only matters if your Docker account blocks hosts by default</span>
        </label>
      </div>
      <div class="explained">
        <Info topic="deny" />
        <label class="field">
          <span>Block these hosts</span>
          <textarea class="code" rows="3" bind:value={deny} oninput={() => (spec.network.deny = lines(deny))} spellcheck="false" placeholder="ads.example.com"></textarea>
        </label>
      </div>
    </div>
    {@render err('network')}
  </div>
</details>

<style>
  .segments { display: inline-flex; justify-self: start; padding: 3px; border-radius: 10px; background: var(--sunken); }
  .segments label { position: relative; padding: 0.3rem 0.95rem; border-radius: 7px; cursor: pointer; }
  .segments label:has(:checked) { background: var(--surface); box-shadow: 0 0 0 1px var(--line); font-weight: 600; }
  .segments label:has(:focus-visible) { outline: 2px solid var(--accent); }
  .segments input { position: absolute; opacity: 0; pointer-events: none; }
  fieldset { border: 0; padding: 0; margin: 0; min-width: 0; }
  legend { padding: 0; margin-bottom: 0.5rem; font-weight: 600; font-size: 0.92rem; }
  .packages { display: grid; gap: 0.5rem; grid-template-columns: repeat(auto-fill, minmax(min(17rem, 100%), 1fr)); }
  .package { display: flex; justify-content: space-between; gap: 0.5rem; align-items: center; padding: 0.55rem 0.7rem; border: 1px solid var(--line); border-radius: var(--radius); }
  .package.on { border-color: var(--accent); background: color-mix(in oklab, var(--accent) 7%, var(--surface)); }
  .package .check { flex: 1; }
  .package .check > span { display: grid; line-height: 1.35; }
  .version { width: auto !important; min-height: 1.9rem !important; padding-block: 0.1rem !important; }
  summary { cursor: pointer; font-weight: 650; }
  .inner { margin-top: 1rem; }
  .env { display: grid; grid-template-columns: 1fr 2fr auto; gap: 0.5rem; }
</style>
