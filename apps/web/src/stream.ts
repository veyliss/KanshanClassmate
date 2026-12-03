import { checkedFetch, type ReplyInput } from './api'

export async function readReply(conversationID: string, input: ReplyInput, requestID: string, signal: AbortSignal, onEvent: (event: string, data: unknown) => void) {
  const response = await checkedFetch(`/conversations/${encodeURIComponent(conversationID)}/messages`, {
    method: 'POST', signal, headers: { 'Idempotency-Key': requestID, Accept: 'text/event-stream' }, body: JSON.stringify(input),
  })
  await readEventStream(response, onEvent, '连接已中断，已保存的内容会在重新读取后显示。请重试本轮。')
}

export async function readEventStream(response: Response, onEvent: (event: string, data: unknown) => void, interrupted: string) {
  if (!response.headers.get('Content-Type')?.includes('text/event-stream') || !response.body) throw new Error('回复格式无法识别，请重试。')
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let terminal = false
  function parseFrames() {
    let boundary = buffer.indexOf('\n\n')
    while (boundary >= 0) {
      const frame = buffer.slice(0, boundary)
      buffer = buffer.slice(boundary + 2)
      let event = 'message'
      const data: string[] = []
      for (const line of frame.split('\n')) {
        if (line.startsWith('event:')) event = line.slice(6).trim()
        if (line.startsWith('data:')) data.push(line.slice(5).trimStart())
      }
      if (data.length) {
        const value = JSON.parse(data.join('\n'))
        if (event === 'error') throw new Error(typeof value?.message === 'string' && value.message ? value.message : '回复中断，请重试。')
        if (event === 'done') terminal = true
        onEvent(event, value)
        if (terminal) return
      }
      boundary = buffer.indexOf('\n\n')
    }
  }
  try {
    while (true) {
      const { value, done } = await reader.read()
      buffer += decoder.decode(value, { stream: !done })
      // Preserve a trailing CR until the following network chunk arrives.
      buffer = buffer.replace(/\r\n/g, '\n')
      parseFrames()
      if (terminal) break
      if (done) throw new Error(interrupted)
    }
  } finally {
    await reader.cancel().catch(() => undefined)
    reader.releaseLock()
  }
}
