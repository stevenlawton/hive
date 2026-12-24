import { expect, test } from 'claude-code/testing'

const resetsAt = '2026-12-27T09:00:00.000Z'

for (const isInteractive of [true, false]) {
  test(`state is published only for a person's session: ${isInteractive}`, async ($, on) => {
    const written: string[] = []
    on('env.get', () => ({ value: '/home/x' }))
    on('session.id', () => ({ value: 's1' }))
    on('session.start', (_, e) => ({ cwd: e.cwd }))
    on('session.usage', () => ({
      value: {
        startedAt: 0,
        context: { window: 1 },
        rateLimits: [{ kind: 'seven_day', percentUsed: 100, resetsAt }],
      },
    }))
    on('clock.now', () => ({ value: 1000 }))
    on('clock.every', () => ({ value: undefined }))
    on('fs.exists', () => ({ value: false }))
    on('fs.write', (_, e) => {
      written.push(e.text)
      return { value: undefined }
    })
    on('classic.StopFailure', () => ({}))

    await $.session.start({ cwd: '/', surface: 'terminal', isInteractive })
    await $.classic.StopFailure({ error: 'rate_limit' })

    expect(written.length).toBe(isInteractive ? 2 : 0)
    if (isInteractive) expect(written[1]).toContain(`"blockedUntil":"${resetsAt}"`)
  })
}

test('a reload keeps a block that is still running', async ($, on) => {
  const written: string[] = []
  const saved = { session: 's1', at: 1, busy: true, blockedUntil: resetsAt, blockedWindow: 'seven_day' }
  on('env.get', () => ({ value: '/home/x' }))
  on('session.id', () => ({ value: 's1' }))
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('clock.now', () => ({ value: 1000 }))
  on('clock.every', () => ({ value: undefined }))
  on('fs.exists', () => ({ value: true }))
  on('fs.read', () => ({ value: JSON.stringify(saved) }))
  on('fs.write', (_, e) => {
    written.push(e.text)
    return { value: undefined }
  })

  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })

  expect(written[0]).toContain(`"blockedUntil":"${resetsAt}"`)
  expect(written[0]).toContain('"busy":false')
})

test('the latest tool and words are written for the phone view', async ($, on) => {
  const written: Record<string, string> = {}
  on('env.get', () => ({ value: '/home/x' }))
  on('session.id', () => ({ value: 's1' }))
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('clock.now', () => ({ value: 1000 }))
  on('clock.every', () => ({ value: undefined }))
  on('fs.exists', () => ({ value: false }))
  on('fs.write', (_, e) => {
    written[e.path] = e.text
    return { value: undefined }
  })
  on('session.append', (_, e, next) => next(e))

  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await $.session.append({
    message: {
      type: 'assistant',
      role: 'assistant',
      content: [
        { type: 'text', text: 'Running it.' },
        { type: 'tool_use', id: 't', name: 'Bash', input: { description: 'Run the tests' } },
      ],
    },
  })

  const activity = written['/home/x/.local/state/hive/mod/s1.activity.json']
  expect(activity).toContain('"detail":"Run the tests"')
  expect(activity).toContain('"said":"Running it."')
})
