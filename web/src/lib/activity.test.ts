import { describe, expect, it } from 'vitest'
import { claudeLabel, needsYou, news } from './activity'
import type { Sandbox } from './api'

const box = (id: string, claude: Sandbox['activity']['claude'], claudeSince = '1') =>
  ({ id, name: id, activity: { claude, claudeSince } }) as Sandbox

describe('activity', () => {
  it('says nothing when nothing is known', () => {
    expect(claudeLabel(box('a', ''))).toBe('')
    expect(claudeLabel(box('a', 'waiting'))).toBe('Claude needs an answer')
    expect(needsYou(box('a', 'done'))).toBe(false)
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
