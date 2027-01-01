<script lang="ts">
  import { help, type Topic } from './help'

  // Keep this outside the label of the setting, or a click on the label opens it.
  let { topic }: { topic: Topic } = $props()
  const id = $props.id()
  const { title, text } = $derived(help[topic])
</script>

<button type="button" class="info" popovertarget={id} aria-label="About {title}">
  <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.75" /><path d="M8 7.6v3.4M8 5v.01" /></svg>
</button>
<div {id} popover class="about">
  <h3>{title}</h3>
  {#each text as paragraph (paragraph)}<p>{paragraph}</p>{/each}
</div>

<style>
  .info {
    position: relative; flex: none; width: 1rem; height: 1rem; min-height: 0; padding: 0; border: 0; border-radius: 50%;
    background: none; color: var(--quiet);
  }
  svg { width: 100%; height: 100%; fill: none; stroke: currentColor; stroke-width: 1.2; stroke-linecap: round; }
  path { stroke-width: 1.6; }
  /* Easier to hit than it looks. */
  .info::after { content: ''; position: absolute; inset: -0.45rem; }
  .info:hover, .info:has(+ :popover-open) { color: var(--accent); }
  .about {
    width: min(26rem, calc(100vw - 2rem)); max-height: calc(100dvh - 2rem); overflow: auto; padding: 1rem 1.15rem;
    border: 1px solid var(--line); border-radius: 12px; background: var(--surface); color: var(--ink);
    box-shadow: 0 8px 28px rgb(5 15 17 / 0.25); font-size: 0.92rem;
  }
  .about p { margin-top: 0.55rem; }
  /* Browsers without this show it in the middle of the page. */
  @supports (position-area: bottom) {
    .about { inset: auto; margin: 0.4rem 0; position-area: bottom span-right; position-try-fallbacks: flip-block, flip-inline, flip-block flip-inline, --middle; }
  }
  /* A low window may have no room above or below the button. */
  @position-try --middle { position-area: none; inset: 0; margin: auto; }
  @media (max-width: 40rem) {
    .about { position-area: none; inset: auto 1rem 1rem; width: auto; margin: 0; }
  }
</style>
