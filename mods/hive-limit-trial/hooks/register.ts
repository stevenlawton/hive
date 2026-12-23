import type { Register, EngineInterface } from 'claude-code'

async function record($: EngineInterface, kind: string, data: Record<string, unknown>) {
  const home = await $.env.get('HOME')
  const at = new Date().toISOString()
  const name = `${at.replace(/[:.]/g, '-')}-${kind}-${Math.random().toString(36).slice(2, 7)}.json`
  const cwd = await $.session.cwd()
  const session = await $.session.id()
  await $.fs.write(
    `${home}/.local/state/hive/limit-trial/${name}`,
    JSON.stringify({ at, kind, session, cwd, ...data }) + '\n',
  )
}

export const register: Register = on => {
  let armed = false

  on('session.start', async ($, e, next) => {
    const out = await next(e)
    await record($, 'session-start', { usage: await $.session.usage() })
    return out
  })

  on('classic.StopFailure', async ($, e, next) => {
    const out = await next(e)
    const { rateLimits } = await $.session.usage()
    await record($, 'stop-failure', { error: e.error, details: e.error_details, rateLimits })

    if (e.error === 'rate_limit' && !armed) {
      const fullest = rateLimits
        .filter(l => l.resetsAt)
        .sort((a, b) => b.percentUsed - a.percentUsed)[0]
      if (fullest === undefined) {
        await record($, 'timer-not-armed', { rateLimits })
      } else {
        armed = true
        const wait = Math.max(Date.parse(fullest.resetsAt!) - Date.now(), 0) + 60_000
        await record($, 'timer-armed', { wait, window: fullest.kind })
        $.clock.after(wait, async () => {
          armed = false
          await record($, 'timer-fired', { usage: await $.session.usage() })
        })
      }
    }
    return out
  })

  on('turn.start', async ($, e, next) => {
    const out = await next(e)
    await record($, 'turn-start', {})
    return out
  })

  on('turn.complete',async ($, e, next) => {
    const out = await next(e)
    if (e.agentId === undefined) await record($, 'turn-complete', { reason: e.reason })
    return out
  })

  on('session.measure', async ($, e, next) => {
    const out = await next(e)
    if (e.changed.includes('rateLimits')) await record($, 'limits', { rateLimits: e.rateLimits })
    return out
  })
}
