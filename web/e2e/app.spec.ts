import { expect, test, type Page } from '@playwright/test'

const shot = (page: Page, name: string) =>
  process.env['SHOTS'] ? page.screenshot({ path: `${process.env['SHOTS']}/${name}.png`, fullPage: true }) : undefined

test.beforeEach(async ({ page }) => {
  page.on('pageerror', (e) => expect(e.message, 'no script errors').toBe(''))
  await page.goto('/?token=demo')
  await expect(page.getByRole('heading', { name: 'Start a sandbox' })).toBeVisible()
})

test('a missing signing key can be added with one click', async ({ page }) => {
  await expect(page.getByRole('heading', { name: 'Set this up once' })).toBeVisible()
  await shot(page, '01-home-first')
  await page.getByRole('button', { name: 'Add my signing key' }).click()
  await expect(page.getByRole('heading', { name: 'Set this up once' })).toBeHidden()
})

test('launch from a template with an existing repository', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.getByRole('link', { name: /Web app/ }).click()
  await expect(page.getByRole('heading', { name: 'New sandbox from Web app' })).toBeVisible()
  await expect(page.getByRole('checkbox', { name: /PostgreSQL/ })).toBeChecked()
  await page.getByText('Existing', { exact: true }).click()
  await page.getByPlaceholder('owner/name').fill('octo/webshop')
  await page.getByPlaceholder('owner/name').blur()
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('webshop')
  await page.getByRole('combobox', { name: 'Branch' }).selectOption('feature/cart')
  await page.getByLabel('Node.js version').selectOption('24')
  await expect(page.getByText('Costs at most $1.12.')).toBeVisible()
  await page.getByRole('combobox', { name: 'Stop when idle' }).selectOption('2h')
  await expect(page.getByText('After 2 h', { exact: true })).toBeVisible()
  await shot(page, '02-new')
  await page.getByRole('button', { name: 'Launch' }).click()
  await expect(page.getByRole('heading', { name: 'Launching webshop' })).toBeVisible()
  await shot(page, '03-launching')
  await expect(page.getByRole('heading', { name: 'webshop is ready' })).toBeVisible()
  await expect(page.getByText('✓ Claude attribution is off')).toBeVisible()
  const copy = page.getByRole('button', { name: 'Copy attach' })
  await expect(copy).toBeVisible()
  await shot(page, '04-ready')
  await copy.click()
  await expect(page.getByRole('button', { name: 'Copied' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('sbx --cloud attach --detach-keys "ctrl-x,ctrl-d" webshop')
  await page.getByRole('link', { name: 'Open sandbox' }).click()
  await expect(page.getByText('sbx --cloud attach --detach-keys "ctrl-x,ctrl-d" webshop')).toBeVisible()
  await expect(page.locator('.xterm-rows').first()).toContainText('Pretend terminal')
  await page.locator('.xterm').first().click()
  await page.keyboard.type('hello')
  await page.keyboard.press('Enter')
  await expect(page.locator('.xterm-rows').first()).toContainText('you said: hello')
  const clipped = await page.evaluate(() => {
    const bottom = (q: string) => document.querySelector(q)!.getBoundingClientRect().bottom
    return bottom('.xterm-screen') - bottom('.frame')
  })
  expect(clipped, 'the last terminal row is visible').toBeLessThanOrEqual(0)
  await page.getByRole('button', { name: 'Open a shell' }).click()
  await expect(page.getByRole('tab', { name: 'Shell 1' })).toHaveAttribute('aria-selected', 'true')
  await page.getByLabel('Port', { exact: true }).fill('3000')
  await page.getByRole('button', { name: 'Open port' }).click()
  await expect(page.getByRole('link', { name: 'Port 3000' })).toBeVisible()
  await shot(page, '05-sandbox')
})

test('the attach command is offered when it cannot get in the way of the first task', async ({ page }) => {
  const [box] = await (await page.request.get('/api/sandboxes')).json()
  const open = async (kind: string, status: string, task = '') => {
    const steps = [{ id: 'packages', title: 'Install', status, error: '', lines: [], startedAt: box.created_at, endedAt: box.created_at }]
    await page.route('**/api/launches/pretend', (r) =>
      r.fulfill({ json: { id: 'pretend', kind, name: 'pretend', sandboxId: box.id, repo: '', status, steps, startedAt: box.created_at, interrupted: false, needs: [] } }))
    await page.route('**/api/sandboxes', (r) => r.fulfill({ json: [{ ...box, task, activity: { ...box.activity, claude: 'ready' } }] }))
    const listed = page.waitForResponse('**/api/sandboxes')
    await page.goto('/launches/pretend')
    await listed
    await expect(page.getByRole('listitem').first()).toBeVisible()
    await page.waitForTimeout(200)
    const shown = await page.getByRole('button', { name: 'Copy attach' }).isVisible()
    await page.unrouteAll()
    return shown
  }
  expect(await open('sandbox', 'done'), 'finished').toBe(true)
  expect(await open('sandbox', 'warning'), 'with a problem').toBe(true)
  expect(await open('sandbox', 'failed'), 'failed without a task').toBe(true)
  expect(await open('sandbox', 'failed', 'pretend'), 'the task is still to come').toBe(false)
  expect(await open('sandbox', 'running'), 'running').toBe(false)
  expect(await open('prebuild', 'done'), 'a prebuild').toBe(false)
})

test('the page says when Claude needs an answer', async ({ page, context }) => {
  await page.addInitScript(() => {
    const seen: string[] = []
    Object.assign(window, {
      seen,
      Notification: class {
        static permission = 'granted'
        static requestPermission = async () => 'granted'
        constructor(title: string, o: { body: string }) {
          seen.push(`${title}: ${o.body}`)
        }
      },
    })
  })
  await page.reload()
  const notify = page.getByLabel('Notify me when Claude is done or needs me')
  await notify.check()
  await page.reload()
  await expect(notify).toBeChecked()
  const row = page.getByRole('row').filter({ hasText: 'webshop' })
  await expect(row).toContainText('Claude is done')

  const other = await context.newPage()
  await other.goto('/')
  await other.getByRole('link', { name: 'webshop', exact: true }).click()
  await expect(other.locator('.xterm-rows').first()).toContainText('Pretend terminal')
  await other.locator('.xterm').first().click()
  await other.keyboard.type('which color?')
  await other.keyboard.press('Enter')
  await expect(row).toContainText('Claude needs an answer', { timeout: 12_000 })
  await expect(page).toHaveTitle('(1) Sandbox Studio')
  expect(await page.evaluate(() => (window as unknown as { seen: string[] }).seen)).toEqual(['webshop: Claude needs an answer'])
  await expect(other.getByText('Claude needs an answer')).toBeVisible({ timeout: 12_000 })
  await shot(page, '05b-waiting')
  await other.close()
})

test('commands can be copied from the list', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const row = page.getByRole('row').filter({ hasText: 'webshop' })
  await row.getByRole('button', { name: 'Copy attach' }).click()
  await expect(row.getByRole('button', { name: 'Copied' })).toBeVisible()
  const pasted = () => page.evaluate(() => navigator.clipboard.readText())
  expect(await pasted()).toBe('sbx --cloud attach --detach-keys "ctrl-x,ctrl-d" webshop')
  await row.getByRole('button', { name: 'Copy SSH' }).click()
  await expect.poll(pasted).toMatch(/^ssh sbx_\w+@sbx_cloud$/)
  await expect(page).toHaveURL(/\/$/)
  await shot(page, '05a-copy')
})

test('an idle sandbox can be kept running', async ({ page }) => {
  let kept = false
  await page.route('**/api/sandboxes/*/keep', async (r) => {
    kept = true
    await r.continue()
  })
  await page.route('**/api/sandboxes', async (r) => {
    const response = await r.fetch()
    const boxes = await response.json()
    if (!kept) boxes[0].activity.stopsAt = new Date(Date.now() + 9.5 * 60_000).toISOString()
    await r.fulfill({ response, json: boxes })
  })
  await page.reload()
  await expect(page.getByText('$0.14 per hour right now')).toBeVisible()
  await expect(page.getByText('Idle, stops in 10 min')).toBeVisible()
  await shot(page, '05c-idle')
  await page.getByRole('link', { name: 'webshop', exact: true }).click()
  await expect(page.getByText('the sandbox stops in 10 min')).toBeVisible()
  await shot(page, '05d-idle')
  await page.getByRole('button', { name: 'Keep running' }).click()
  await expect(page.getByText('the sandbox stops in')).toBeHidden()
})

test('mistakes are pointed out next to the field', async ({ page }) => {
  await page.getByRole('link', { name: 'New sandbox' }).click()
  await page.getByLabel('Name', { exact: true }).fill('-bad-')
  await page.getByRole('button', { name: 'Launch' }).click()
  await expect(page.getByText(/^Use 2–63 letters/)).toBeVisible()
})

test('every setting is explained', async ({ page }) => {
  await page.getByRole('link', { name: 'New sandbox' }).click()
  await page.getByText('Variables, setup commands and network').click()
  const explained = new Set<string>()
  for (const choice of ['None', 'Existing', 'Create new']) {
    await page.getByRole('radiogroup').getByText(choice, { exact: true }).click()
    // Every field, and every tick box that is not a package, has an i of its own.
    const missing = await page.evaluate(() =>
      [...document.querySelectorAll('form :is(label.field, label.check)')]
        .filter((l) => !l.closest('.package') && !l.parentElement!.querySelector(':scope > button[popovertarget]'))
        .map((l) => l.textContent),
    )
    expect(missing).toEqual([])
    for (const i of await page.getByRole('button', { name: /^About / }).all()) {
      const name = (await i.getAttribute('aria-label'))!.slice('About '.length)
      if (explained.has(name)) continue
      explained.add(name)
      await i.click()
      const about = page.locator(':popover-open')
      await expect(about.getByRole('heading', { name, exact: true })).toBeVisible()
      await expect(about).toBeInViewport({ ratio: 1 })
      await page.keyboard.press('Escape')
      await expect(about).toHaveCount(0)
    }
  }
  expect(explained.size).toBe(25)
})

test('explanations fit in a low window, also for a template', async ({ page }) => {
  await page.getByRole('link', { name: 'Templates' }).click()
  await page.getByRole('link', { name: 'New template' }).click()
  await page.getByText('Variables, setup commands and network').click()
  for (const size of [{ width: 1280, height: 560 }, { width: 667, height: 375 }]) {
    await page.setViewportSize(size)
    const buttons = await page.getByRole('button', { name: /^About / }).all()
    expect(buttons.length).toBeGreaterThan(15)
    for (const i of buttons) {
      // In the middle there is the least room on either side.
      await i.evaluate((b) => b.scrollIntoView({ block: 'center' }))
      await i.click()
      await expect(page.locator(':popover-open')).toBeInViewport({ ratio: 1 })
      if (size.height === 560 && (await i.getAttribute('aria-label')) === 'About Permissions') await shot(page, '02c-low')
      await page.keyboard.press('Escape')
    }
  }
})

test('an explanation leaves the setting alone', async ({ page }) => {
  await page.getByRole('link', { name: 'New sandbox' }).click()
  const sign = page.getByRole('checkbox', { name: /^Sign commits/ })
  await expect(sign).toBeChecked()
  await page.getByRole('button', { name: 'About Sign commits' }).click()
  await expect(page.getByText('GitHub marks such commits as Verified')).toBeVisible()
  await expect(sign).toBeChecked()
  await page.getByRole('button', { name: 'About Size' }).click()
  await expect(page.locator(':popover-open')).toHaveCount(1)
  await expect(page.getByText('How many processors')).toBeVisible()
  await shot(page, '02b-explained')
  await page.getByRole('heading', { name: 'New sandbox' }).click()
  await expect(page.getByText('How many processors')).toBeHidden()
  // A click on the name of a setting still goes to the setting.
  await page.locator('label').getByText('Size', { exact: true }).click()
  await expect(page.getByRole('combobox', { name: 'Size' })).toBeFocused()
  await expect(page.locator(':popover-open')).toHaveCount(0)
})

test('packages bring along what they need', async ({ page }) => {
  await page.getByRole('link', { name: 'New sandbox' }).click()
  await page.getByRole('checkbox', { name: /Maven/ }).check()
  const java = page.getByRole('checkbox', { name: /^Java/ })
  await expect(java).toBeChecked()
  await expect(java).toBeDisabled()
  await page.getByRole('checkbox', { name: /Maven/ }).uncheck()
  await expect(java).not.toBeChecked()
})

test('save a template, prebuild it, launch from it and delete it', async ({ page }) => {
  await page.getByRole('link', { name: 'New sandbox' }).click()
  await page.getByRole('checkbox', { name: /^Go / }).check()
  await page.getByText('Create new', { exact: true }).click()
  await page.getByRole('button', { name: 'Save as template' }).click()
  await page.getByLabel('Template name').fill('Gopher')
  await page.getByRole('button', { name: 'Save template' }).click()
  await expect(page.getByText('Saved as the template Gopher.')).toBeVisible()
  await page.getByRole('link', { name: 'Templates' }).click()
  const row = page.getByRole('listitem').filter({ hasText: 'Gopher' })
  await row.getByRole('button', { name: 'Prebuild' }).click()
  await expect(page.getByRole('heading', { name: 'Gopher is prebuilt' })).toBeVisible()
  await page.getByRole('link', { name: 'Back to templates' }).click()
  await expect(row).toContainText('launches skip the installation')
  await shot(page, '06-templates')
  await row.getByRole('link', { name: 'Use' }).click()
  await page.getByRole('textbox', { name: 'Repository name' }).fill('gopher-app')
  await page.getByRole('textbox', { name: 'Repository name' }).blur()
  await page.getByText('Variables, setup commands and network').click()
  await page.getByRole('textbox', { name: 'Block these hosts' }).fill('ads.example.com\n*.tracker.example')
  await page.getByRole('button', { name: 'Launch' }).click()
  await expect(page.getByRole('heading', { name: 'gopher-app is ready' })).toBeVisible()
  await expect(page.getByText('Install Go 1.27')).toBeVisible()
  await page.getByRole('link', { name: 'Templates' }).click()
  await row.getByRole('button', { name: 'Delete' }).click()
  await page.getByRole('button', { name: 'Delete template' }).click()
  await expect(row).toHaveCount(0)
})

test('deleting checks for unpushed work first', async ({ page }) => {
  const row = page.getByRole('row').filter({ hasText: 'webshop' })
  await row.getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByText('✓ Everything is committed and pushed.')).toBeVisible()
  await page.getByRole('button', { name: 'Cancel' }).click()

  await page.route('**/work', (r) =>
    r.fulfill({ json: { repos: [{ path: '.', branch: 'main', remote: true, uncommitted: 2, unpushed: 1, stashes: 0 }], looseFiles: 0 } }),
  )
  await row.getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByText('2 uncommitted files, 1 unpushed commit')).toBeVisible()
  await shot(page, '07-delete')
  await page.getByRole('button', { name: 'Delete anyway' }).click()
  await expect(row).toHaveCount(0)
})

test('an interrupted launch can continue', async ({ page }) => {
  const at = new Date().toISOString()
  const step = (id: string, title: string, status: string, error = '') => ({ id, title, status, error, lines: [], startedAt: at, endedAt: '0001-01-01T00:00:00Z' })
  const launch = {
    id: 'abc', kind: 'sandbox', name: 'halfway', sandboxId: '', repo: '', status: 'failed', startedAt: '2026-12-01T10:00:00Z', interrupted: true, needs: ['API_KEY'],
    steps: [step('logins', 'Check your logins', 'done'), step('create', 'Create the sandbox', 'failed', 'Sandbox Studio was closed before this was finished'), step('claude', 'Apply your Claude settings', 'waiting')],
  }
  let sent: unknown
  await page.route('**/api/launches', (r) => r.fulfill({ json: [launch] }))
  await page.route('**/api/launches/abc', (r) => r.fulfill({ json: launch }))
  await page.route('**/api/launches/abc/retry', (r) => {
    sent = r.request().postDataJSON()
    Object.assign(launch, { status: 'done', needs: [], sandboxId: 'sbx_0001' })
    return r.fulfill({ json: {} })
  })
  await page.route('**/api/sandboxes', async (r) => {
    const response = await r.fetch()
    const boxes = await response.json()
    boxes[0].launch = 'abc'
    await r.fulfill({ response, json: boxes })
  })
  await page.reload()
  await expect(page.getByRole('link', { name: 'Launch not finished' })).toBeVisible()
  await shot(page, '07b-unfinished')
  await page.getByRole('link', { name: /halfway/ }).click()
  await expect(page.getByRole('heading', { name: 'halfway did not launch' })).toBeVisible()
  await shot(page, '07c-interrupted')
  await page.getByLabel('API_KEY').fill('secret')
  await page.getByRole('button', { name: 'Try again from there' }).click()
  await expect(page.getByRole('heading', { name: 'halfway is ready' })).toBeVisible()
  expect(sent).toEqual({ env: { API_KEY: 'secret' } })
})

test('Claude is not opened before the launch has given the first task', async ({ page }) => {
  let claude = 'ready'
  await page.route('**/api/sandboxes', async (r) => {
    const response = await r.fetch()
    const boxes = await response.json()
    Object.assign(boxes[0], { task: 'abc', launch: 'abc' })
    boxes[0].activity.claude = claude
    await r.fulfill({ response, json: boxes })
  })
  const terminals: string[] = []
  page.on('websocket', (ws) => terminals.push(new URL(ws.url()).searchParams.get('kind')!))
  await page.reload()
  const row = page.getByRole('row').filter({ hasText: 'gopher-app' })
  await expect(row.getByRole('button', { name: 'Copy SSH' })).toBeVisible()
  await expect(row.getByRole('button', { name: 'Copy attach' })).toHaveCount(0)
  await page.getByRole('link', { name: 'gopher-app', exact: true }).click()
  await expect(page.getByText('Claude has not been given its first task yet')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Go to the launch' })).toHaveAttribute('href', '/launches/abc')
  await expect(page.getByText('sbx --cloud attach')).toHaveCount(0)
  await page.getByRole('button', { name: 'Open a shell' }).click()
  await expect.poll(() => terminals).toEqual(['shell'])
  await page.getByRole('tab', { name: 'Claude' }).click()
  await shot(page, '07e-task')
  await page.getByRole('button', { name: 'Open Claude without the task' }).click()
  await expect.poll(() => terminals).toEqual(['shell', 'claude'])
  await expect(page.getByText('sbx --cloud attach')).toBeVisible()
  await page.getByRole('link', { name: 'Sandboxes', exact: true }).click()
  await expect(row.getByRole('button', { name: 'Copy attach' })).toBeVisible()

  claude = 'done'
  await page.reload()
  await page.getByRole('link', { name: 'gopher-app', exact: true }).click()
  await expect(page.locator('.xterm-rows')).toContainText('Pretend terminal')
  // After /clear the state is ready again, but nobody wants the terminal to close.
  claude = 'ready'
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(page.getByText('Claude is ready for a task')).toBeVisible()
  await expect(page.locator('.xterm-rows')).toContainText('Pretend terminal')
  await expect(page.getByText('Claude has not been given its first task yet')).toHaveCount(0)
})

test('Shift and Ctrl with Enter start a new line in Claude, but not in a shell', async ({ page }) => {
  const sent: Record<string, string> = {}
  page.on('websocket', (ws) => {
    const kind = new URL(ws.url()).searchParams.get('kind')!
    sent[kind] = ''
    // Text is about the size of the terminal. Keys are binary.
    ws.on('framesent', ({ payload }) => { if (typeof payload !== 'string') sent[kind] += payload.toString() })
  })
  await page.getByRole('link', { name: 'gopher-app', exact: true }).click()
  const press = async () => {
    const terminal = page.locator('.screen:not(.off)')
    await expect(terminal.locator('.xterm-rows')).toContainText('Pretend terminal')
    await terminal.locator('.xterm').click()
    for (const key of ['a', 'Shift+Enter', 'b', 'Control+Enter', 'c', 'Enter', 'd']) await page.keyboard.press(key)
  }
  await press()
  await expect.poll(() => sent.claude).toBe('a\nb\nc\rd')
  // Text that is still being composed, as in Korean, comes before the new line.
  await page.locator('.screen:not(.off) textarea').evaluate(async (area: HTMLTextAreaElement) => {
    area.dispatchEvent(new CompositionEvent('compositionstart'))
    area.value += '한'
    area.dispatchEvent(new CompositionEvent('compositionupdate', { data: '한' }))
    await new Promise((done) => setTimeout(done, 20))
    area.dispatchEvent(new CompositionEvent('compositionend', { data: '한' }))
    area.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', keyCode: 13, shiftKey: true, bubbles: true, cancelable: true }))
  })
  await expect.poll(() => sent.claude).toBe('a\nb\nc\rd한\n')
  await page.getByRole('button', { name: 'Open a shell' }).click()
  await press()
  await expect.poll(() => sent.shell).toBe('a\rb\rc\rd')
})

test('stop and start', async ({ page }) => {
  const row = page.getByRole('row').filter({ hasText: 'gopher-app' })
  await row.getByRole('button', { name: 'Stop' }).click()
  await page.getByRole('button', { name: 'Stop sandbox' }).click()
  await expect(row).toContainText('stopping')
  await expect(row.getByRole('button', { name: 'Delete' })).toBeDisabled()
  await expect(row).toContainText('Paused', { timeout: 12_000 })
  await expect(row.getByRole('button', { name: 'Delete' })).toBeEnabled()
  await row.getByRole('button', { name: 'Start' }).click()
  await expect(row).toContainText('running')
})

test('a blocked host can be allowed', async ({ page }) => {
  await page.getByRole('link', { name: 'gopher-app', exact: true }).click()
  const line = page.getByRole('listitem').filter({ hasText: 'ads.example.com' })
  await expect(line).toContainText('Blocked 3 times')
  await page.getByText('1 host reached').click()
  await expect(page.getByText('api.anthropic.com:443')).toBeVisible()
  await shot(page, '07d-network')
  await line.getByRole('button', { name: 'Allow' }).click()
  await expect(line).toContainText('Allowed, wait a few minutes')
  await expect(line.getByRole('button')).toHaveCount(0)

  // A pattern blocks more than this host, so the page asks first.
  const other = page.getByRole('listitem').filter({ hasText: 'www.tracker.example' })
  await other.getByRole('button', { name: 'Allow' }).click()
  const dialog = page.getByRole('dialog', { name: 'Allow www.tracker.example?' })
  await expect(dialog.getByText('*.tracker.example', { exact: true })).toBeVisible()
  await shot(page, '07f-pattern')
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(other).toContainText('Blocked 3 times')
  await other.getByRole('button', { name: 'Allow' }).click()
  await dialog.getByRole('button', { name: 'Remove the rule and allow' }).click()
  await expect(other).toContainText('Allowed, wait a few minutes')
})

test('settings', async ({ page }) => {
  await page.getByRole('link', { name: 'Settings' }).click()
  await expect(page.getByText('Signed in as octo')).toBeVisible()
  await expect(page.getByPlaceholder('583231+octo@users.noreply.github.com')).toBeVisible()
  await page.getByLabel('Email').fill('nonsense')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('alert')).toContainText('not a valid email')
  await page.getByLabel('Email').fill('me@example.com')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Saved. New sandboxes use this.')).toBeVisible()
  await shot(page, '08-settings')
})

test('the help page leads on to the other pages', async ({ page }) => {
  const menu = page.getByRole('navigation', { name: 'Main' })
  await expect(menu.getByRole('link')).toHaveText([/Sandboxes/, /Templates/, /Settings/, /Help/])
  await menu.getByRole('link', { name: 'Help' }).click()
  await expect(page.getByRole('heading', { name: 'Help', exact: true })).toBeVisible()
  await expect(menu.getByRole('link', { name: 'Help' })).toHaveAttribute('aria-current', 'page')
  await expect(page.getByText('in it. The size small has 2 processors, so it costs $0.14 per hour. A stopped')).toBeVisible()
  await shot(page, '10-help')
  const links = await page.getByRole('article').getByRole('link').evaluateAll((all) => all.map((a) => a.getAttribute('href')!))
  for (const to of new Set(links)) {
    if (to.startsWith('/api/')) {
      expect((await page.request.get(to)).ok(), to).toBe(true)
      continue
    }
    await page.goto(to)
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Page not found' })).toHaveCount(0)
  }
})

test('limit sandboxes to chosen repositories', async ({ page }) => {
  await page.getByRole('link', { name: 'Settings' }).click()
  const row = page.getByRole('listitem').filter({ hasText: 'GitHub in sandboxes' })
  await expect(row).toContainText('everything your GitHub login can')
  await row.getByRole('button', { name: 'Change' }).click()
  await expect(page.getByRole('link', { name: 'Make a token on GitHub' })).toHaveAttribute('href', /contents=write&pull_requests=write/)
  await shot(page, '09-access')
  await page.getByLabel('Paste the token here').fill('gho_nope')
  await page.getByRole('button', { name: 'Use this token' }).click()
  await expect(page.getByRole('alert')).toContainText('not a fine-grained token')
  await page.getByLabel('Paste the token here').fill('github_pat_11ABC')
  await page.getByRole('button', { name: 'Use this token' }).click()
  await expect(row).toContainText('only reach the repositories you chose')

  await page.getByRole('link', { name: 'New sandbox' }).click()
  await page.getByText('Create new', { exact: true }).click()
  await expect(page.getByText('The launch will stop after creating it')).toBeVisible()

  await page.getByRole('link', { name: 'Settings' }).click()
  await row.getByRole('button', { name: 'Change' }).click()
  await page.getByRole('button', { name: 'Use my GitHub login' }).click()
  await expect(row).toContainText('everything your GitHub login can')
})

test('fits a phone', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 })
  for (const path of ['/', '/new?template=web-app', '/templates', '/settings', '/help']) {
    await page.goto(path)
    await page.waitForTimeout(300)
    const extra = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
    expect(extra, `${path} must not scroll sideways`).toBeLessThanOrEqual(0)
    await shot(page, 'phone' + path.replace(/\W+/g, '-'))
  }
  // The menu is the widest part that cannot shrink.
  await page.setViewportSize({ width: 320, height: 640 })
  await page.goto('/help')
  await expect(page.getByRole('heading', { name: 'Help', exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), 'a narrow phone').toBeLessThanOrEqual(0)
  await shot(page, 'phone-narrow')
  await page.setViewportSize({ width: 390, height: 800 })
  const tops = await page.getByRole('navigation', { name: 'Main' }).getByRole('link').evaluateAll((all) => all.map((a) => a.getBoundingClientRect().top))
  expect(new Set(tops).size, 'the menu is one row').toBe(1)
  await page.goto('/new')
  await page.getByRole('button', { name: 'About Permissions' }).click()
  await expect(page.locator(':popover-open')).toBeInViewport({ ratio: 1 })
  await shot(page, 'phone-explained')
})
