<script lang="ts">
  let { text, label = 'Copy' }: { text: string; label?: string } = $props()
  let state = $state('')
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      state = 'Copied'
    } catch {
      state = 'Select and copy'
    }
    setTimeout(() => (state = ''), 1800)
  }
</script>

<div class="copy">
  <code>{text}</code>
  <button class="small" onclick={copy} aria-live="polite">{state || label}</button>
</div>

<style>
  .copy { display: flex; gap: 0.5rem; align-items: center; background: var(--sunken); border-radius: var(--radius); padding: 0.35rem 0.35rem 0.35rem 0.7rem; }
  code { flex: 1; min-width: 0; overflow-wrap: anywhere; user-select: all; }
</style>
