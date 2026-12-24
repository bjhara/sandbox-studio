import { get, message, type Check, type Meta } from './api'

/** The current address. Links are plain <a> elements handled in App.svelte. */
export const route = $state({ path: location.pathname, query: new URLSearchParams(location.search) })

function sync() {
  route.path = location.pathname
  route.query = new URLSearchParams(location.search)
}
addEventListener('popstate', sync)

export function go(to: string, replace = false) {
  history[replace ? 'replaceState' : 'pushState'](null, '', to)
  sync()
  scrollTo(0, 0)
}

export const app = $state<{ meta: Meta | null; checks: Check[]; checking: boolean; error: string }>({
  meta: null,
  checks: [],
  checking: false,
  error: '',
})

export async function loadMeta() {
  try {
    app.meta = await get<Meta>('/meta')
  } catch (e) {
    app.error = message(e)
  }
}

export async function loadChecks() {
  app.checking = true
  try {
    app.checks = await get<Check[]>('/checks')
  } catch {
    app.checks = []
  } finally {
    app.checking = false
  }
}

/**
 * Runs f now and then every ms, or as often as ms() says, while the page is visible or hidden() is true.
 * Returns a stop function.
 */
export function poll(f: () => Promise<unknown>, ms: number | (() => number), hidden = () => false): () => void {
  let stopped = false
  let timer = 0
  const tick = async () => {
    if (!document.hidden || hidden()) await f().catch(() => {})
    if (!stopped) timer = setTimeout(tick, typeof ms === 'number' ? ms : ms())
  }
  const wake = () => {
    if (!document.hidden) {
      clearTimeout(timer)
      void tick()
    }
  }
  document.addEventListener('visibilitychange', wake)
  void tick()
  return () => {
    stopped = true
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', wake)
  }
}
