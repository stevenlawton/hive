#!/usr/bin/env node
const fs = require('fs')
const path = require('path')
const { execSync } = require('child_process')

function playwright () {
  const global = execSync('npm root -g').toString().trim()
  for (const name of [process.env.PLAYWRIGHT_CORE, 'playwright-core', path.join(global, '@playwright/mcp/node_modules/playwright-core'), path.join(global, 'playwright-core')]) {
    try { if (name) return require(name) } catch (e) { if (e.code !== 'MODULE_NOT_FOUND') throw e }
  }
  console.error('officecheck: playwright-core not found; set PLAYWRIGHT_CORE to its folder')
  process.exit(2)
}

async function launch (chromium) {
  try { return await chromium.launch() } catch (e) {
    const cache = path.join(require('os').homedir(), '.cache/ms-playwright')
    const newest = (fs.existsSync(cache) ? fs.readdirSync(cache) : [])
      .filter(d => d.startsWith('chromium_headless_shell-'))
      .sort((a, b) => Number(b.split('-')[1]) - Number(a.split('-')[1]))
      .map(d => path.join(cache, d, 'chrome-headless-shell-linux64/chrome-headless-shell'))
      .find(fs.existsSync)
    if (newest) return chromium.launch({ executablePath: newest })
    console.error('officecheck: no browser to run: ' + e.message.split('\n')[0])
    process.exit(2)
  }
}

const web = path.join(__dirname, '..', 'web')
const shot = process.argv[2] || path.join(require('os').tmpdir(), 'officecheck.png')
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml' }
const ago = seconds => new Date(Date.now() - seconds * 1000).toISOString()
const agent = (title, state) => ({ title, state, since: ago(90), doing: 'Bash: run the tests', ctxPct: 30, ctxTokens: 120000, tokens: 2000000 })
const subagent = (id, running) => ({ id, type: 'general-purpose', description: 'Example subagent ' + id, running, doing: 'Read: a file', lastActive: ago(5), ctxPct: 40, ctxTokens: 80000, tokens: 1000000 })
let summary = true
const api = {
  '/api/live': () => ({
    asleep: [],
    at: ago(0),
    tabs: [{
      id: 'example',
      active: true,
      board: { open: 2, tasks: [{ subject: 'An example task', claimed: true }, { subject: 'Another one', claimed: false }] },
      panes: [
        { session: 'hive-example', label: 'example', agent: agent('EXAMPLE sender', 'busy'), subagents: [subagent('one', true), subagent('two', false)] },
        { session: 'hive-example-wt-other', label: 'wt:other', agent: agent('EXAMPLE receiver', 'idle') },
        { session: 'hive-example-wt-popup', label: 'wt:popup', agent: { ...agent('EXAMPLE asker', 'waiting'), waitingFor: 'input needed', asking: 'q1', said: 'An older message', popup: [{ question: 'Send the example commits to the example remote?', choices: [{ label: 'Send them', description: 'Gets a copy off this machine.' }, { label: 'Leave them', description: 'They stay here only.' }] }] } }
      ]
    }]
  }),
  '/api/messages': () => ({
    messages: [
      { id: 'one', from: 'EXAMPLE sender', key: 'hive-example', to: 'EXAMPLE receiver', toKey: 'hive-example-wt-other', at: ago(5), text: 'An example message long enough to wrap onto a second line of the bubble.' },
      { id: 'two', from: 'EXAMPLE receiver', key: 'hive-example-wt-other', at: ago(30), text: 'An example post to everyone' }
    ]
  }),
  '/api/gates': () => ({ gates: [{ repo: 'example', id: 'abc', subject: 'An example plan', kind: 'plan to review' }] }),
  '/api/backlog': () => [],
  '/api/plan/example/abc': () => ({ path: 'docs/plans/abc.md', lines: 6, hash: 'example', text: '# An example plan with a long enough title to wrap\n\n' + (summary ? '## What you\'ll get\n' : '## Current behaviour\n\nThe **example** thing is at `example/path` and it\nwraps over two lines.\n\n```js\nconst example = 1\n```\n\n## Notes\n') + '- The first thing you will notice\n- The second thing\n\n## How\n- Details\n' }),
  '/api/host': () => ({ name: 'example', cpu: 62, core: [4, 12, 35, 48, 61, 73, 88, 92, 99, 100, 7, 22, 41, 55, 66, 79, 83, 95, 30, 18], load: 14.2, cores: 20, ram: { used: 39e9, total: 82e9 }, gpu: { used: 3e8, total: 5.4e9 }, disk: { used: 34e10, total: 38e10 } }),
  '/api/host/detail': () => ({ docker: [{ Type: 'Images', Size: '14GB', Reclaimable: '3GB' }], stopped: ['example-container'], goCache: 13 * 2 ** 30, processes: [{ name: 'example', bytes: 2 ** 30 }] }),
  '/api/clean': () => ({ running: false, failed: false })
}

;(async () => {
  const browser = await launch(playwright().chromium)
  const page = await browser.newPage({ viewport: { width: 412, height: 915 }, deviceScaleFactor: 2, colorScheme: 'dark' })
  const problems = []
  page.on('pageerror', e => problems.push('script error: ' + e.message))
  await page.route('**/*', route => {
    const { pathname } = new URL(route.request().url())
    if (api[pathname]) return route.fulfill({ json: api[pathname]() })
    const file = path.join(web, pathname === '/' ? 'index.html' : pathname)
    if (!fs.existsSync(file)) return route.fulfill({ status: 404, body: '' })
    route.fulfill({ contentType: types[path.extname(file)], body: fs.readFileSync(file) })
  })
  const checkStatus = async when => {
    const status = await page.locator('#status').evaluate(n => ({ lost: n.classList.contains('lost'), text: n.textContent }))
    if (status.lost || !status.text.startsWith('Updated')) problems.push(when + ': ' + (status.text || 'the page never updated'))
  }
  try {
    await page.goto('http://office.test/tabs.html')
    await page.waitForTimeout(8000)
    await checkStatus('office')
    if (await page.locator('#host .meter').count() !== 4) problems.push('host strip does not show four readings')
    if (!await page.locator('.say').count()) problems.push('no speech bubble for a new message')
    await page.screenshot({ path: shot, fullPage: true })
    await page.locator('#feed').click()
    await page.waitForTimeout(4000)
    await checkStatus('messages')
    if (!await page.locator('.comms').count()) problems.push('no comms map under Messages')
    await page.locator('#close').click()
    await page.locator('#host').click()
    await page.locator('#hostSheet button', { hasText: 'Docker prune' }).click()
    await page.waitForTimeout(7000)
    if (!await page.locator('#hostSheet button.danger').isVisible()) problems.push('the prune confirm step did not stay open')
    await page.screenshot({ path: shot.replace('.png', '-host.png') })
    const back = async (what, locator) => {
      await page.evaluate(() => history.back())
      await page.waitForTimeout(400)
      if (await page.locator(locator).isVisible()) problems.push('back did not close ' + what)
      if (!page.url().includes('/tabs.html')) problems.push('back left the page from ' + what)
    }
    const spent = async what => {
      await page.waitForTimeout(400)
      if (await page.evaluate(() => history.state)) problems.push(what + ' left a history entry behind')
    }
    await back('the host panel', '#hostSheet')
    await page.locator('#feed').click()
    await back('Messages', '#sheet')
    await page.locator('#feed').click()
    await page.locator('#close').click()
    await spent('Close')
    await page.locator('#feed').click()
    await page.locator('#usage').evaluate(n => n.click())
    await back('the second panel in one swipe', '#sheet')
    await page.locator('#host').click()
    await page.locator('#hostSheet .close').click()
    await spent('closing the host panel')
    await page.goto('about:blank')
    await page.goto('http://office.test/tabs.html#hive-example')
    await page.waitForTimeout(4000)
    if (!await page.locator('#sheet').isVisible()) problems.push('a notification link did not open its session')
    await back('a session opened from a notification', '#sheet')
    await page.evaluate(() => { location.hash = 'hive-example' })
    await page.waitForTimeout(400)
    if (!await page.locator('#sheet').isVisible()) problems.push('a second notification link did not open its session')
    await back('a session opened from a second notification', '#sheet')
    await page.evaluate(() => localStorage.setItem('hiveKey', 'example'))
    await page.evaluate(() => { location.hash = 'hive-example-wt-popup' })
    await page.waitForTimeout(600)
    if (await page.locator('#sheet .popup .choice').count() !== 2) problems.push('an open popup does not show its choices')
    if (!await page.locator('#send').isDisabled()) problems.push('an answer can be sent before anything is picked')
    await page.locator('#sheet .popup .choice').first().click()
    if (await page.locator('#send').isDisabled()) problems.push('picking a choice does not let it be sent')
    await page.screenshot({ path: shot.replace('.png', '-popup.png') })
    await page.goto('http://office.test/tabs.html')
    await page.waitForTimeout(4000)
    await page.getByText('An example plan').first().click()
    await page.waitForTimeout(1500)
    if (await page.locator('#cardBody .point').count() !== 2) problems.push('a plan card does not open with what you will get')
    await page.locator('#cardApprove').click()
    if (!(await page.locator('#cardApprove').textContent()).startsWith('Tap again')) problems.push('approve does not ask for a second tap')
    await page.screenshot({ path: shot.replace('.png', '-plan.png') })
    summary = false
    await page.goto('about:blank')
    await page.goto('http://office.test/#plan=example/abc')
    await page.waitForTimeout(1500)
    if (!await page.locator('#cardBody .plan h4').count()) problems.push('a plan with no summary is not shown in full')
    await page.screenshot({ path: shot.replace('.png', '-fullplan.png') })
  } catch (e) {
    problems.push(e.message.split('\n')[0])
  }
  await browser.close()
  problems.forEach(p => console.error('officecheck: ' + p))
  console.log(problems.length ? 'officecheck failed' : 'officecheck ok, screenshot ' + shot)
  process.exit(problems.length ? 1 : 0)
})()
