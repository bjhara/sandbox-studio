import type { CatalogEntry, Package, Size, Work } from './api'

/** "3 h 12 min", "45 min" or "less than a minute". */
export function duration(ms: number): string {
  const minutes = Math.floor(ms / 60000)
  if (minutes < 1) return 'less than a minute'
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (h >= 48) return `${Math.floor(h / 24)} days`
  return [h && `${h} h`, m && `${m} min`].filter(Boolean).join(' ')
}

export function ago(iso: string, now = Date.now()): string {
  const ms = now - Date.parse(iso)
  return ms < 60000 ? 'just now' : `${duration(ms)} ago`
}

export function seconds(from: string, to: string | number): string {
  const end = typeof to === 'number' ? to : Date.parse(to)
  const s = Math.max(0, Math.round((end - Date.parse(from)) / 1000))
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min ${s % 60} s`
}

export function sizeLabel(s: Size, pricePerCpuHour: number): string {
  return s.cpus ? `${s.id} · ${s.cpus} CPU, ${s.memoryGb} GB · ${dollars(s.cpus * pricePerCpuHour)} per hour` : s.id
}

/** An amount such as "$0.14". */
export function dollars(amount: number): string {
  return `$${amount.toFixed(2)}`
}

/** "ctrl-x,ctrl-d" becomes "Ctrl+X, Ctrl+D". */
export function keyLabel(keys: string): string {
  return keys
    .split(',')
    .map((k) => (k.startsWith('ctrl-') ? 'Ctrl+' + k.slice(5).toUpperCase() : k.toUpperCase()))
    .join(', ')
}

/** Adds what the chosen packages need. Mirrors catalog.Resolve on the server. */
export function required(chosen: Package[], catalog: CatalogEntry[]): Set<string> {
  const have = new Set(chosen.map((p) => p.id))
  const extra = new Set<string>()
  const visit = (id: string) => {
    for (const need of catalog.find((e) => e.id === id)?.needs ?? []) {
      if (have.has(need) || extra.has(need)) continue
      extra.add(need)
      visit(need)
    }
  }
  for (const id of have) visit(id)
  return extra
}

export function packageNames(chosen: Package[], catalog: CatalogEntry[]): string[] {
  return chosen.map((p) => {
    const e = catalog.find((x) => x.id === p.id)
    return e ? (p.version ? `${e.name} ${p.version}` : e.name) : p.id
  })
}

/** What would be lost with the sandbox, in plain words. Empty means nothing. */
export function losses(w: Work): string[] {
  const n = (count: number, one: string, many: string) => `${count} ${count === 1 ? one : many}`
  const out: string[] = []
  for (const r of w.repos) {
    const parts: string[] = []
    if (r.uncommitted) parts.push(n(r.uncommitted, 'uncommitted file', 'uncommitted files'))
    if (r.unpushed) parts.push(n(r.unpushed, 'unpushed commit', 'unpushed commits'))
    if (r.stashes) parts.push(n(r.stashes, 'stash', 'stashes'))
    if (!r.remote && !r.unpushed) parts.push('no remote to push to')
    if (parts.length) out.push((r.path === '.' ? '' : r.path + ': ') + parts.join(', '))
  }
  if (w.looseFiles) out.push(n(w.looseFiles, 'file or folder', 'files or folders') + ' outside any git repository')
  return out
}

/** On its way to another status. sbx refuses most commands until it gets there. */
export function changing(status: string): boolean {
  return ['stopping', 'starting', 'restarting', 'creating', 'pending', 'deleting'].includes(status)
}

/** A valid sandbox name made from free text, or an empty string. */
export function toName(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .slice(0, 50)
    .replace(/^-+|-+$/g, '')
}

/** The first of name, name-2, name-3 … that is free. */
export function freeName(base: string, taken: string[]): string {
  const used = new Set(taken.map((t) => t.toLowerCase()))
  if (!used.has(base.toLowerCase())) return base
  for (let i = 2; ; i++) if (!used.has(`${base}-${i}`.toLowerCase())) return `${base}-${i}`
}
