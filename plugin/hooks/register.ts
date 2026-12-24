import type {
  Register,
  EngineInterface,
  SessionContextUsage,
  SessionRateLimit,
} from 'claude-code'

const TICK_MS = 1000
const BEAT_MS = 5000
const SAID_CHARS = 2000
const SAID_TAIL_CHARS = 200
const MESSAGE_CHARS = 4000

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

type Popup = { question: string; choices: { label: string; description?: string }[] }
type Activity = { doing?: { name: string; detail: string }; said?: string; popup?: Popup[] }

async function publish($: EngineInterface, link: Link) {
  if (link.dir === '') return
  link.beatAt = await $.clock.now()
  const { dir, beatAt, isBusy, ...rest } = link
  await $.fs.write(
    `${dir}/${link.session}.state.json`,
    JSON.stringify({ ...rest, at: beatAt, busy: isBusy }),
  )
}

async function restore($: EngineInterface, link: Link) {
  const path = `${link.dir}/${link.session}.state.json`
  if (!(await $.fs.exists(path))) return
  const { busy, at, session, ...saved } = JSON.parse(await $.fs.read(path))
  const isStillBlocked = Date.parse(saved.blockedUntil ?? '') > (await $.clock.now())
  if (!isStillBlocked) {
    delete saved.blockedUntil
    delete saved.blockedWindow
    delete saved.blockedAt
  }
  Object.assign(link, saved)
}

async function follow($: EngineInterface, link: Link) {
  const session = await $.session.id()
  if (session === link.session) return
  link.session = session
  link.isBusy = false
  link.context = link.costUsd = link.measuredAt = undefined
  await publish($, link)
}

async function tick($: EngineInterface, link: Link) {
  await follow($, link)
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

function popupOf(input: any): Popup[] | undefined {
  if (!Array.isArray(input?.questions)) return undefined
  return input.questions.map((q: any) => ({
    question: String(q?.question ?? ''),
    choices: (Array.isArray(q?.options) ? q.options : []).map((o: any) => ({
      label: String(o?.label ?? ''),
      description: String(o?.description ?? ''),
    })),
  }))
}

function note(activity: Activity, content: readonly Record<string, any>[]) {
  let isChanged = false
  for (const block of content) {
    if (block.type === 'tool_use') {
      const file = String(block.input?.file_path ?? '').split('/').pop() ?? ''
      activity.doing = { name: String(block.name), detail: String(block.input?.description || file) }
      activity.popup = block.name === 'AskUserQuestion' ? popupOf(block.input) : undefined
      isChanged = true
    } else if (block.type === 'text' && block.text?.trim()) {
      const said = String(block.text)
      activity.said =
        said.length > SAID_CHARS
          ? `${said.slice(0, SAID_CHARS - SAID_TAIL_CHARS)} … ${said.slice(-SAID_TAIL_CHARS)}`
          : said
      isChanged = true
    }
  }
  return isChanged
}

type Sent = { to: string; summary: string; text: string; isSubagent: boolean }

async function relay(
  $: EngineInterface,
  dir: string,
  session: string,
  sending: Map<string, Sent>,
  content: readonly Record<string, any>[],
  isSubagent: boolean,
) {
  for (const block of content) {
    if (block.type === 'tool_use' && block.name === 'SendMessage') {
      const { to, summary, message } = block.input ?? {}
      sending.set(String(block.id), {
        to: String(to ?? ''),
        summary: String(summary ?? ''),
        text: (typeof message === 'string' ? message : JSON.stringify(message ?? '')).slice(0, MESSAGE_CHARS),
        isSubagent,
      })
    } else if (block.type === 'tool_result') {
      const id = String(block.tool_use_id)
      const sent = sending.get(id)
      if (sent === undefined) continue
      sending.delete(id)
      if (block.is_error) continue
      const at = await $.clock.now()
      await $.fs.write(`${dir}/${id}.message.json`, JSON.stringify({ id, session, at, ...sent })).catch(() => {})
    }
  }
}

export const register: Register = on => {
  const sending = new Map<string, Sent>()
  const activity: Activity = {}
  const link: Link = { dir: '', session: '', isBusy: false, rateLimits: [], delivered: '', beatAt: 0 }

  on('session.start', async ($, e, next) => {
    const out = await next(e)
    if (!e.isInteractive) return out
    link.dir = `${await $.env.get('HOME')}/.local/state/hive/mod`
    link.session = await $.session.id()
    await restore($, link)
    await publish($, link)
    $.clock.every(TICK_MS, () => tick($, link))
    return out
  })

  on('turn.start', async ($, e, next) => {
    if (e.agentId !== undefined) return next(e)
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
    const spent = (await $.session.usage()).rateLimits
      .filter(l => l.resetsAt && l.percentUsed >= 100)
      .sort((a, b) => Date.parse(b.resetsAt!) - Date.parse(a.resetsAt!))[0]
    if (spent === undefined) return out
    link.blockedUntil = spent.resetsAt
    link.blockedWindow = spent.kind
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

  on('session.append', async ($, e, next) => {
    const out = await next(e)
    if (link.dir === '') return out
    const content = e.message.content as unknown
    if (!Array.isArray(content)) return out
    await relay($, link.dir, link.session, sending, content, e.agentId !== undefined)
    if (e.agentId !== undefined || e.message.type !== 'assistant') return out
    if (note(activity, content as Record<string, any>[])) {
      await $.fs
        .write(`${link.dir}/${link.session}.activity.json`, JSON.stringify(activity))
        .catch(() => {})
    }
    return out
  })
}
