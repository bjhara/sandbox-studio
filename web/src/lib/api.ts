export type Package = { id: string; version: string }
export type EnvVar = { key: string; value: string }
export type Spec = {
  name: string
  size: string
  ttl: string
  onTimeout: string
  idleStop: string
  detachKeys: string
  packages: Package[]
  repo: { mode: string; fullName: string; branch: string; description: string; public: boolean; agentsMd: string }
  claude: {
    model: string
    effort: string
    permissionMode: string
    attribution: boolean
    instructions: string
    firstPrompt: string
  }
  sign: boolean
  env: EnvVar[]
  setup: string
  network: { allow: string[] | null; deny: string[] | null }
}
export type CatalogEntry = {
  id: string
  name: string
  group: string
  description: string
  versions: string[] | null
  labels: Record<string, string> | null
  default: string
  needs: string[] | null
}
export type Size = { id: string; cpus: number; memoryGb: number; note: string }
export type Meta = {
  version: string
  sizes: Size[]
  packages: CatalogEntry[]
  defaults: Spec
  folder: string
  workspace: string
  pricePerCpuHour: number
}
export type Template = {
  id: string
  name: string
  description: string
  spec: Spec
  prebuilt: { snapshot: string; builtAt: string } | null
  prebuiltState: '' | 'ready' | 'outdated'
}
export type Check = { id: string; title: string; state: 'ok' | 'missing' | 'unknown'; detail: string; fix: string; limited: boolean }
export type Step = {
  id: string
  title: string
  status: 'waiting' | 'running' | 'done' | 'warning' | 'failed'
  error: string
  lines: string[]
  startedAt: string
  endedAt: string
}
export type Launch = {
  id: string
  kind: 'sandbox' | 'prebuild'
  name: string
  sandboxId: string
  repo: string
  status: 'running' | 'done' | 'warning' | 'failed'
  steps: Step[]
  startedAt: string
  interrupted: boolean
  needs: string[]
}
export type Sandbox = {
  id: string
  name: string
  agent: string
  status: string
  cpus: number
  memory_mib: number
  created_at: string
  expires: string | null
  detachKeys: string
  repo: string
  template: string
  onTimeout: string
  idleStop: string
  size: string
  attach: string
  ssh: string
  activity: { claude: '' | 'ready' | 'working' | 'waiting' | 'done' | 'failed' | 'ended'; claudeSince: string; stopsAt: string | null; wasIdle: boolean }
  launch: string
  task: string
}
export type Repo = { full_name: string; description: string | null; private: boolean; default_branch: string; pushed_at: string }
export type Port = { sandbox_port: number; url: string }
export type Attempt = { host: string; count: number; last_seen: string; rule: string; reason: string }
export type Network = { blocked: (Attempt & { waiting: boolean })[]; allowed: Attempt[] }
export type Work = {
  repos: { path: string; branch: string; remote: boolean; uncommitted: number; unpushed: number; stashes: number }[]
  looseFiles: number
}
export type Settings = {
  settings: { gitName: string; gitEmail: string }
  identity?: { name: string; email: string }
  publicKey: string
  folder: string
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly fields: Record<string, string> = {},
    readonly login = false,
  ) {
    super(message)
  }
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      body: body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body),
    })
  } catch {
    throw new ApiError('Sandbox Studio is not running. Start it again and reload this page.', 0)
  }
  const text = await res.text()
  let data: Record<string, unknown>
  try {
    data = JSON.parse(text)
  } catch {
    throw new ApiError(text.trim() || res.statusText, res.status)
  }
  if (!res.ok) {
    throw new ApiError(
      String(data['error'] ?? res.statusText),
      res.status,
      (data['fields'] as Record<string, string>) ?? {},
      Boolean(data['login']),
    )
  }
  return data as T
}

export const get = <T>(path: string) => api<T>('GET', path)
export const post = <T>(path: string, body?: unknown) => api<T>('POST', path, body)

export const message = (e: unknown) => (e instanceof Error ? e.message : String(e))
