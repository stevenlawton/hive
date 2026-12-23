import { expect, test } from 'claude-code/testing'

test('a rate limit failure is recorded and a timer armed', async ($, on) => {
  const written: string[] = []
  const rateLimits = [
    { kind: 'five_hour', percentUsed: 96,resetsAt: new Date(Date.now() + 1000).toISOString() },
  ]
  on('env.get', () => ({ value: '/home/x' }))
  on('session.cwd', () => ({ value: '/repo' }))
  on('session.id', () => ({ value: 's1' }))
  on('session.usage', () => ({ value: { startedAt: 0, context: { window: 1 }, rateLimits } }))
  on('clock.after', () => ({ value: undefined }))
  on('fs.write', (_, e) => {
    written.push(e.path)
    return { value: undefined }
  })
  on('classic.StopFailure', () => ({}))

  await $.classic.StopFailure({ error: 'rate_limit' })

  expect(written.length).toBe(2)
  expect(written[0]).toContain('stop-failure')
  expect(written[1]).toContain('timer-armed')
})
