import { expect, mock, test } from 'claude-code/testing'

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

for (const { name, tool, isError, isWriteBroken, count } of [
  { name: 'a delivered message is recorded', tool: 'SendMessage', isError: false, isWriteBroken: false, count: 1 },
  { name: 'a failed send is not recorded', tool: 'SendMessage', isError: true, isWriteBroken: false, count: 0 },
  { name: 'another tool is not recorded', tool: 'Bash', isError: false, isWriteBroken: false, count: 0 },
  { name: 'a failing write does not break the session', tool: 'SendMessage', isError: false, isWriteBroken: true, count: 0 },
]) {
  test(name, async ($, on) => {
    const written: Record<string, string> = {}
    on('env.get', () => ({ value: '/home/x' }))
    on('session.id', () => ({ value: 's1' }))
    on('session.start', (_, e) => ({ cwd: e.cwd }))
    on('clock.now', () => ({ value: 1000 }))
    on('clock.every', () => ({ value: undefined }))
    on('fs.exists', () => ({ value: false }))
    on('fs.write', (_, e) => {
      if (isWriteBroken && e.path.endsWith('.message.json')) throw new Error('disk full')
      written[e.path] = e.text
      return { value: undefined }
    })
    on('session.append', (_, e, next) => next(e))

    await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
    await $.session.append({
      message: {
        type: 'assistant',
        role: 'assistant',
        content: [{ type: 'tool_use', id: 't1', name: tool, input: { to: 'peer', message: 'hello' } }],
      },
    })
    await $.session.append({
      message: {
        type: 'user',
        role: 'user',
        content: [{ type: 'tool_result', tool_use_id: 't1', content: 'ok', is_error: isError }],
      },
    })

    const messages = Object.keys(written).filter(path => path.endsWith('.message.json'))
    expect(messages.length).toBe(count)
    if (count) expect(written[messages[0]!]).toContain('"to":"peer"')
  })
}

for (const { name, fromPhone, answers } of [
  { name: 'an answer from the phone settles the question', fromPhone: true, answers: { 'Push it?': 'Push' } },
  { name: 'an answer meant for another question is ignored', fromPhone: false, answers: { 'Push it?': 'Wait' } },
]) {
  test(name, async ($, on) => {
    const files: Record<string, string> = {}
    const state = '/home/x/.local/state/hive/mod/s1.state.json'
    const clock = mock.clock(on, { now: 1000 })
    let atDesk: (answers: Record<string, string>) => void = () => {}
    on('env.get', () => ({ value: '/home/x' }))
    on('session.id', () => ({ value: 's1' }))
    on('session.start', (_, e) => ({ cwd: e.cwd }))
    on('fs.exists', (_, e) => ({ value: e.path in files }))
    on('fs.read', (_, e) => ({ value: files[e.path]! }))
    on('fs.remove', (_, e) => {
      delete files[e.path]
      return { value: undefined }
    })
    on('fs.write', (_, e) => {
      files[e.path] = e.text
      return { value: undefined }
    })
    const asked = new Promise<void>(opened => {
      on('tool.call', { tool: 'AskUserQuestion' }, (_, e) => {
        opened()
        return new Promise(done => (atDesk = picked => done({ result: { questions: e.questions, answers: picked } })))
      })
    })

    await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
    const call = $.tool.call({
      tool: 'AskUserQuestion',
      tool_use_id: 'q1',
      questions: [
        { question: 'Push it?', header: 'Push', multiSelect: false, options: [{ label: 'Push', description: 'Sends it' }, { label: 'Wait', description: '' }] },
      ],
    })
    await asked
    expect(files[state]).toContain('"asking":{"id":"q1"')
    files['/home/x/.local/state/hive/mod/s1.answer.json'] = JSON.stringify({ id: fromPhone ? 'q1' : 'old', answers: { 'Push it?': 'Push' } })
    await clock.advance(1000)
    if (!fromPhone) atDesk({ 'Push it?': 'Wait' })
    const ran = await call
    expect((ran.result as { answers: unknown }).answers).toEqual(answers)
    expect(files[state]).not.toContain('asking')
  })
}
