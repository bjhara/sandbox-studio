import type { Sandbox } from './api'

type Kind = Sandbox['activity']['claude']

const labels: Record<Exclude<Kind, ''>, string> = {
  ready: 'Claude is ready for a task',
  working: 'Claude is working',
  waiting: 'Claude needs an answer',
  done: 'Claude is done',
  failed: 'Claude stopped with an error',
  ended: 'The Claude session was closed',
}

/** What Claude is doing in plain words, or an empty string when unknown. */
export function claudeLabel(b: Sandbox): string {
  return b.activity.claude && labels[b.activity.claude]
}

/** Claude cannot continue on its own. */
export function needsYou(b: Sandbox): boolean {
  return b.activity.claude === 'waiting' || b.activity.claude === 'failed'
}

/** The sandboxes where Claude finished or got stuck between two looks. */
export function news(before: Sandbox[] | null, after: Sandbox[]): Sandbox[] {
  return after.filter((b) => {
    const old = before?.find((x) => x.id === b.id)?.activity
    if (!old?.claude || !['waiting', 'done', 'failed'].includes(b.activity.claude)) return false
    return old.claude !== b.activity.claude || old.claudeSince !== b.activity.claudeSince
  })
}
