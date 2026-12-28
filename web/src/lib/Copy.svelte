<script lang="ts">
  // link and button hide the text. It appears if the browser refuses to copy it.
  let { text, label = 'Copy', look = 'field' }: { text: string; label?: string; look?: 'field' | 'link' | 'button' } = $props()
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

{#if look !== 'field' && state !== 'refused'}
  <button class={look === 'link' ? 'plain small bare' : 'steady'} title={text} onclick={copy} aria-live="polite">{state === 'copied' ? 'Copied' : label}</button>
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
  .steady { min-width: 7.5rem; }
  .bare:hover { text-decoration: underline; }
</style>
