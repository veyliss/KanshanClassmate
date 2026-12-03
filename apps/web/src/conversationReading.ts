type ReadingPosition = {
  scrollTop: number
  messageKey: string | null
  offset: number
}

export type ConversationReading = {
  allSteps: boolean
  position: ReadingPosition | null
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
