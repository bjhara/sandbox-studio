import { SvelteSet } from 'svelte/reactivity'
import { awaitsTask, claudeLabel, news } from './activity'
import { get, message, post, type Sandbox } from './api'
import { changing } from './format'
import { go, poll, route } from './state.svelte'

/** The user's sandboxes, kept fresh for every page. */
export const cloud = $state<{ boxes: Sandbox[] | null; error: string; now: number }>({ boxes: null, error: '', now: Date.now() })

export async function loadBoxes() {
  cloud.now = Date.now()
  try {
    const boxes = await get<Sandbox[]>('/sandboxes')
    for (const b of news(cloud.boxes, boxes)) notify(b)
    cloud.boxes = boxes
    cloud.error = ''
  } catch (e) {
    cloud.error = message(e)
  }
}

/** Sandboxes whose Claude was opened on this page. Holding it back does not help after that. */
export const opened = new SvelteSet<string>()

/** Claude should not be opened yet, because its first task would be lost. */
export function holdClaude(b: Sandbox): boolean {
  return !opened.has(b.id) && awaitsTask(b)
}

/** Counts as use, so an idle sandbox runs for another full period. */
export async function keep(id: string) {
  await post(`/sandboxes/${id}/keep`).catch((e) => (cloud.error = message(e)))
  await loadBoxes()
}

/** Keeps the list fresh, also in the background when notifications are on. */
export function watchBoxes(): () => void {
  return poll(loadBoxes, () => (cloud.boxes?.some((b) => changing(b.status)) ? 3000 : 8000), () => notices.on)
}

const KEY = 'notify'
// Browsers only offer this on https and on the computer itself.
const supported = 'Notification' in window && window.isSecureContext

export const notices = $state({
  supported,
  on: supported && Notification.permission === 'granted' && localStorage.getItem(KEY) === 'yes',
  blocked: supported && Notification.permission === 'denied',
})

export async function setNotices(on: boolean) {
  if (on) {
    const answer = await Notification.requestPermission()
    notices.blocked = answer === 'denied'
    on = answer === 'granted'
  }
  notices.on = on
  localStorage.setItem(KEY, on ? 'yes' : 'no')
}

function notify(b: Sandbox) {
  const page = `/sandboxes/${b.id}`
  const looking = route.path === page && !document.hidden && document.hasFocus()
  if (!notices.on || looking) return
  // The tag keeps several open tabs from saying the same thing twice.
  const n = new Notification(b.name, { body: claudeLabel(b), tag: `${b.id} ${b.activity.claudeSince}`, icon: '/favicon.svg' })
  n.onclick = () => {
    window.focus()
    go(page)
    n.close()
  }
}
