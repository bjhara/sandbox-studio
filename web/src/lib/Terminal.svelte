<script lang="ts">
  import { FitAddon } from '@xterm/addon-fit'
  import { Terminal } from '@xterm/xterm'
  import '@xterm/xterm/css/xterm.css'

  let { kind, id = '', height = '100%', onexit }: { kind: string; id?: string; height?: string; onexit?: (code: number) => void } = $props()
  let ended = $state('')
  let attempt = $state(0)

  function start(node: HTMLElement) {
    const term = new Terminal({
      fontFamily: "'Cascadia Mono', 'SF Mono', Menlo, Consolas, monospace",
      fontSize: 14,
      cursorBlink: true,
      scrollback: 5000,
      theme: { background: '#0a1416', foreground: '#dbe7e5', cursor: '#f3b94d', selectionBackground: '#2d5a61' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(node)
    fit.fit()

    const q = new URLSearchParams({ kind, id, cols: String(term.cols), rows: String(term.rows) })
    const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/terminal?${q}`)
    ws.binaryType = 'arraybuffer'
    const bytes = new TextEncoder()
    let done = false
    const send = (data: string | Uint8Array<ArrayBuffer>) => ws.readyState === WebSocket.OPEN && ws.send(data)

    ws.onmessage = (e) => {
      if (typeof e.data !== 'string') return term.write(new Uint8Array(e.data))
      const code = Number(JSON.parse(e.data).exit)
      done = true
      ended = kind === 'claude' && code === 0 ? 'Detached. Claude keeps running in the sandbox.' : code === 0 ? 'Finished.' : `Ended with exit code ${code}.`
      onexit?.(code)
    }
    ws.onclose = () => {
      if (!done) ended = 'The connection was lost.'
    }
    term.onData((d) => send(bytes.encode(d)))
    term.onBinary((d) => send(Uint8Array.from(d, (c) => c.charCodeAt(0))))
    term.onResize(({ cols, rows }) => send(JSON.stringify({ cols, rows })))
    // Ctrl+C copies when text is selected; Ctrl+V pastes. Everything else goes to the sandbox.
    term.attachCustomKeyEventHandler((e) => {
      // xterm.js sends the same for Enter with and without Shift or Ctrl. Claude takes what Ctrl+J sends as a new line.
      if (kind === 'claude' && e.key === 'Enter' && (e.shiftKey || e.ctrlKey) && !e.altKey && !e.metaKey && !e.isComposing) {
        if (e.type === 'keydown') {
          e.preventDefault() // or a keypress follows, which sends Enter after all
          term.input('\n')
        }
        return false
      }
      if (e.type !== 'keydown' || !e.ctrlKey || e.altKey) return true
      if (e.key === 'c' && term.hasSelection()) {
        void navigator.clipboard.writeText(term.getSelection())
        term.clearSelection()
        return false
      }
      return e.key !== 'v'
    })
    const watch = new ResizeObserver(() => node.clientWidth && fit.fit())
    watch.observe(node)
    term.focus()

    return () => {
      done = true
      watch.disconnect()
      ws.close()
      term.dispose()
    }
  }

  function again() {
    ended = ''
    attempt++
  }
</script>

<div class="frame" style:height>
  {#key attempt}
    <div class="term" {@attach start}></div>
  {/key}
  {#if ended}
    <div class="ended">
      <span>{ended}</span>
      <button class="small" onclick={again}>{kind === 'claude' || kind === 'shell' ? 'Reconnect' : 'Run again'}</button>
    </div>
  {/if}
</div>

<style>
  .frame { display: flex; flex-direction: column; min-height: 0; background: #0a1416; border-radius: 10px; overflow: hidden; }
  .term { flex: 1; min-height: 0; }
  /* The fit addon only accounts for padding on this element, not on its parent. */
  .term :global(.xterm) { height: 100%; padding: 0.6rem 0 0.4rem 0.7rem; }
  .ended { display: flex; justify-content: space-between; align-items: center; gap: 1rem; padding: 0.5rem 0.75rem; background: var(--surface); border: 1px solid var(--line); border-radius: 0 0 10px 10px; }
</style>
