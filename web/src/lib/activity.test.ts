import { describe, expect, it } from 'vitest'
import { awaitsTask, claudeLabel, hourly, idleMinutes, needsYou, news } from './activity'
import type { Sandbox } from './api'

const box = (id: string, claude: Sandbox['activity']['claude'], claudeSince = '1') =>
  ({ id, name: id, activity: { claude, claudeSince } }) as Sandbox

describe('activity', () => {
  it('says nothing when nothing is known', () => {
    expect(claudeLabel(box('a', ''))).toBe('')
    expect(claudeLabel(box('a', 'waiting'))).toBe('Claude needs an answer')
    expect(needsYou(box('a', 'done'))).toBe(false)
  })
  it('warns in time before an idle sandbox stops', () => {
    const at = (stopsAt: string | null, status = 'running') =>
      idleMinutes({ status, activity: { stopsAt } } as Sandbox, Date.parse('2026-12-24T12:00:00Z'))
    expect(at('2026-12-24T12:10:30Z')).toBe(11)
    expect(at('2026-12-24T11:59:00Z')).toBe(0)
    expect(at('2026-12-24T12:45:00Z')).toBeNull()
    expect(at(null)).toBeNull()
    expect(at('2026-12-24T12:10:30Z', 'stopping')).toBeNull()
  })
  it('counts only what costs money', () => {
    const cost = (b: Partial<Sandbox>) => hourly({ cpus: 2, status: 'running', size: '', ...b } as Sandbox, 0.07)
    expect(cost({})).toBeCloseTo(0.14)
    expect(cost({ status: 'stopped' })).toBe(0)
    expect(cost({ size: 'included' })).toBe(0)
  })
  it('knows when opening Claude would lose the first task', () => {
    const awaits = (task: string, claude: Sandbox['activity']['claude']) => awaitsTask({ ...box('a', claude), task })
    expect(awaits('launch', '')).toBe(true)
    expect(awaits('launch', 'ready')).toBe(true)
    expect(awaits('launch', 'working')).toBe(false)
    expect(awaits('launch', 'done')).toBe(false)
    expect(awaits('', 'ready')).toBe(false)
  })
  it('reports changes once', () => {
    expect(news([box('a', 'working')], [box('a', 'done')])).toHaveLength(1)
    expect(news([box('a', 'done')], [box('a', 'done')])).toHaveLength(0)
  })
  it('notices a short task that ran between two looks', () => {
    expect(news([box('a', 'done', '1')], [box('a', 'done', '2')])).toHaveLength(1)
  })
  it('is quiet about the first look, new work and closed sessions', () => {
    expect(news(null, [box('a', 'done')])).toHaveLength(0)
    expect(news([box('a', '')], [box('a', 'done')])).toHaveLength(0)
    expect(news([box('a', 'done')], [box('a', 'working', '2'), box('b', 'waiting')])).toHaveLength(0)
    expect(news([box('a', 'done')], [box('a', 'ended', '2')])).toHaveLength(0)
  })
})
