<script lang="ts">
  // compact shows only the button. The text appears if the browser refuses to copy it.
  let { text, label = 'Copy', compact = false }: { text: string; label?: string; compact?: boolean } = $props()
  let state = $state<'' | 'copied' | 'refused'>('')
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      state = 'copied'
      setTimeout(() => (state = ''), 1800)
    } catch {
      state = 'refused'
    }
  }
</script>

{#if compact && state !== 'refused'}
  <button class="plain small bare" title={text} onclick={copy} aria-live="polite">{state === 'copied' ? 'Copied' : label}</button>
{:else}
  <div class="copy">
    <code>{text}</code>
    <button class="small" onclick={copy} aria-live="polite">{state === 'copied' ? 'Copied' : state === 'refused' ? 'Select and copy' : label}</button>
  </div>
{/if}

<style>
  .copy { display: flex; gap: 0.5rem; align-items: center; background: var(--sunken); border-radius: var(--radius); padding: 0.35rem 0.35rem 0.35rem 0.7rem; }
  code { flex: 1; min-width: 0; overflow-wrap: anywhere; user-select: all; }
  .bare { min-height: 1.6rem; min-width: 5rem; padding: 0; justify-content: start; font-size: 0.88rem; }
  .bare:hover { text-decoration: underline; }
</style>
