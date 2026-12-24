<script lang="ts">
  import type { Snippet } from 'svelte'
  let { title, wide = false, onclose, children }: { title: string; wide?: boolean; onclose: () => void; children: Snippet } = $props()
  const open = (node: HTMLDialogElement) => { node.showModal() }
</script>

<dialog {@attach open} class={{ wide }} aria-label={title} {onclose}>
  <div class="stack">
    <h2>{title}</h2>
    {@render children()}
  </div>
</dialog>
