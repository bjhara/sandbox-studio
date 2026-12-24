import { describe, expect, it } from 'vitest'
import type { CatalogEntry } from './api'
import { changing, dollars, duration, freeName, keyLabel, losses, required, sizeLabel, toName } from './format'

const entry = (id: string, needs: string[] = []): CatalogEntry => ({
  id, name: id, group: '', description: '', versions: null, labels: null, default: '', needs,
})

describe('format', () => {
  it('writes durations', () => {
    expect(duration(30_000)).toBe('less than a minute')
    expect(duration(192 * 60_000)).toBe('3 h 12 min')
    expect(duration(120 * 60_000)).toBe('2 h')
    expect(duration(72 * 3600_000)).toBe('3 days')
  })
  it('writes prices', () => {
    expect(dollars(0.07 * 2 * 4)).toBe('$0.56')
    expect(sizeLabel({ id: 'small', cpus: 2, memoryGb: 4, note: '' }, 0.07)).toBe('small · 2 CPU, 4 GB · $0.14 per hour')
    expect(sizeLabel({ id: 'included', cpus: 0, memoryGb: 0, note: '' }, 0.07)).toBe('included')
  })
  it('writes keys', () => {
    expect(keyLabel('ctrl-x,ctrl-d')).toBe('Ctrl+X, Ctrl+D')
    expect(keyLabel('ctrl-p,q')).toBe('Ctrl+P, Q')
  })
  it('follows needs of needs, without what is already chosen', () => {
    const cat = [entry('a', ['b']), entry('b', ['c']), entry('c'), entry('d')]
    expect([...required([{ id: 'a', version: '' }], cat)]).toEqual(['b', 'c'])
    expect([...required([{ id: 'a', version: '' }, { id: 'c', version: '' }], cat)]).toEqual(['b'])
  })
  it('knows which statuses are on their way somewhere', () => {
    expect(['stopping', 'starting'].every(changing)).toBe(true)
    expect(['running', 'stopped', 'error', 'failed'].some(changing)).toBe(false)
  })
  it('makes valid and free names', () => {
    expect(toName('  Räksmörgås & Co! ')).toBe('r-ksm-rg-s-co')
    expect(toName('---')).toBe('')
    expect(freeName('shop', ['Shop', 'shop-2'])).toBe('shop-3')
    expect(freeName('shop', [])).toBe('shop')
  })
  it('lists only work that would be lost', () => {
    const r = { path: '.', branch: 'main', remote: true, uncommitted: 0, unpushed: 0, stashes: 0 }
    expect(losses({ repos: [r], looseFiles: 0 })).toEqual([])
    expect(losses({ repos: [{ ...r, uncommitted: 1, unpushed: 2 }], looseFiles: 0 })).toEqual(['1 uncommitted file, 2 unpushed commits'])
    expect(losses({ repos: [{ ...r, path: 'api', remote: false }], looseFiles: 0 })).toEqual(['api: no remote to push to'])
    expect(losses({ repos: [], looseFiles: 3 })).toEqual(['3 files or folders outside any git repository'])
  })
})
