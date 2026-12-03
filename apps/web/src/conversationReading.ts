import { studyStorageKey } from './recentLessons'
import type { Goal } from './api'

type ReadingPosition = {
  scrollTop: number
  messageKey: string | null
  offset: number
}

export type ConversationReading = {
  allSteps: boolean
  stagePosition: ReadingPosition | null
  allPosition: ReadingPosition | null
}

export const conversationReadingKey = 'kanshan.conversation-reading'

function isPosition(value: ReadingPosition | null | undefined) {
  return value === null || !!value && Number.isFinite(value.scrollTop) && Number.isFinite(value.offset) &&
    (value.messageKey === null || typeof value.messageKey === 'string')
}

function isReading(value: ConversationReading | null | undefined): value is ConversationReading {
  return typeof value?.allSteps === 'boolean' && isPosition(value.stagePosition) && isPosition(value.allPosition)
}

function readLegacyReading(): Map<string, ConversationReading> {
  try {
    const entries = JSON.parse(sessionStorage.getItem(conversationReadingKey) || '[]')
    if (Array.isArray(entries)) {
      return new Map(entries.filter(entry => Array.isArray(entry) && typeof entry[0] === 'string' && isReading(entry[1])))
    }
  } catch { /* The current tab can still remember positions in memory. */ }
  return new Map()
}

export function createConversationReading(userID: string, goals: readonly Goal[]) {
  const positions = new Map<string, ConversationReading | undefined>()
  const pending = new Map<string, ConversationReading>()
  let timer: ReturnType<typeof setTimeout> | undefined
  const key = (scope: string) => studyStorageKey(userID, `reading.${scope}`)

  function read(scope: string) {
    try {
      const value = JSON.parse(localStorage.getItem(key(scope)) || 'null')
      if (isReading(value)) return value
    } catch { /* Reading history is optional when storage is unavailable. */ }
  }

  function save(scope: string, value: ConversationReading) {
    try { localStorage.setItem(key(scope), JSON.stringify(value)) }
    catch { /* Keep the position in memory if the write fails. */ }
  }

  for (const [scope, legacy] of readLegacyReading()) {
    if (!goals.some(goal => scope.startsWith(goal.conversation_id + '.'))) continue
    const stored = read(scope)
    positions.set(scope, stored ?? legacy)
    if (!stored) save(scope, legacy)
  }

  function flush() {
    clearTimeout(timer)
    timer = undefined
    for (const [scope, value] of pending) save(scope, value)
    pending.clear()
  }

  return {
    userID,
    get(scope: string) {
      if (!positions.has(scope)) positions.set(scope, read(scope))
      return positions.get(scope)
    },
    set(scope: string, value: ConversationReading) {
      positions.set(scope, value)
      pending.set(scope, value)
      timer ??= setTimeout(flush, 200)
    },
    flush,
  }
}

export type ConversationReadingStore = ReturnType<typeof createConversationReading>

export function conversationScrollState(container: Pick<HTMLElement, 'scrollHeight' | 'scrollTop' | 'clientHeight'>) {
  const distance = container.scrollHeight - container.scrollTop - container.clientHeight
  return { atBottom: distance <= 1, showLatest: distance >= 80 }
}

export function captureReadingPosition(container: HTMLElement, transcript: HTMLElement): ReadingPosition {
  const top = container.getBoundingClientRect().top
  const messages = transcript.children

  // Find the first message that extends past the top of the reading pane.
  let low = 0
  let high = messages.length
  while (low < high) {
    const middle = Math.floor((low + high) / 2)
    if (messages[middle].getBoundingClientRect().bottom <= top) low = middle + 1
    else high = middle
  }

  const first = messages.item(low)
  return {
    scrollTop: container.scrollTop,
    messageKey: first?.getAttribute('data-message-key') ?? null,
    offset: first ? first.getBoundingClientRect().top - top : 0,
  }
}

export function restoreReadingPosition(container: HTMLElement, position: ReadingPosition) {
  const anchor = position.messageKey && container.querySelector(`[data-message-key="${CSS.escape(position.messageKey)}"]`)
  if (!anchor) {
    container.scrollTop = position.scrollTop
    return
  }
  const bounds = anchor.getBoundingClientRect()
  // A previously expanded source or a wider viewport can shorten the message.
  const offset = Math.max(position.offset, 1 - bounds.height)
  container.scrollTop += bounds.top - container.getBoundingClientRect().top - offset
}
