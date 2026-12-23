import type {
  Register,
  EngineInterface,
  SessionContextUsage,
  SessionRateLimit,
} from 'claude-code'

const TICK_MS = 1000
const BEAT_MS = 5000

type Link = {
  dir: string
  session: string
  isBusy: boolean
  blockedUntil?: string
  blockedWindow?: string
  blockedAt?: number
  ratesAt?: number
  measuredAt?: number
  context?: SessionContextUsage
  costUsd?: number
  rateLimits: SessionRateLimit[]
  delivered: string
  beatAt: number
}

async function publish($: EngineInterface, link: Link) {
  if (link.dir === '') return
  link.beatAt = await $.clock.now()
  const { dir, beatAt, isBusy, ...rest } = link
  await $.fs.write(
    `${dir}/${link.session}.state.json`,
    JSON.stringify({ ...rest, at: beatAt, busy: isBusy }),
  )
}

async function tick($: EngineInterface, link: Link) {
  const outbox = `${link.dir}/${link.session}.outbox.json`
  if (await $.fs.exists(outbox)) {
    const message = JSON.parse(await $.fs.read(outbox)) as { id: string; text: string; join?: boolean }
    await $.fs.remove(outbox)
    link.delivered = message.id
    await publish($, link)
    void $.prompt.submit({ text: message.text, ...(message.join && { wait: false }) })
  } else if ((await $.clock.now()) - link.beatAt >= BEAT_MS) {
    await publish($, link)
  }
}

export const register: Register = on => {
  const link: Link = { dir: '', session: '', isBusy: false, rateLimits: [], delivered: '', beatAt: 0 }

  on('session.start', async ($, e, next) => {
    const out = await next(e)
    if (!e.isInteractive) return out
    link.dir = `${await $.env.get('HOME')}/.local/state/hive/mod`
    link.session = await $.session.id()
    await publish($, link)
    $.clock.every(TICK_MS, () => tick($, link))
    return out
  })

  on('turn.start', async ($, e, next) => {
    link.isBusy = true
    await publish($, link)
    return next(e)
  })

  on('turn.complete', async ($, e, next) => {
    const out = await next(e)
    if (e.agentId !== undefined) return out
    link.isBusy = false
    if (e.reason === 'answer') link.blockedUntil = link.blockedWindow = undefined
    await publish($, link)
    return out
  })

  on('classic.StopFailure', async ($, e, next) => {
    const out = await next(e)
    if (e.error !== 'rate_limit' || e.agent_id !== undefined) return out
    const fullest = (await $.session.usage()).rateLimits
      .filter(l => l.resetsAt)
      .sort((a, b) => b.percentUsed - a.percentUsed)[0]
    link.blockedUntil = fullest?.resetsAt
    link.blockedWindow = fullest?.kind
    link.blockedAt = await $.clock.now()
    await publish($, link)
    return out
  })

  on('session.measure', async ($, e, next) => {
    const out = await next(e)
    link.rateLimits = e.rateLimits
    link.context = e.context
    link.costUsd = e.cost?.usd
    link.measuredAt = await $.clock.now()
    if (e.changed.includes('rateLimits')) link.ratesAt = link.measuredAt
    const window = e.rateLimits.find(l => l.kind === link.blockedWindow)
    if (window && window.percentUsed < 100) link.blockedUntil = link.blockedWindow = undefined
    await publish($, link)
    return out
  })
}
