import { api, errorMessage, getSessionRevision, type CompanionState, type Message, type ReplyInput, type Source } from './api'
import { readReply } from './stream'

type Snapshot = {
  messages: Message[]
  loading: boolean
  historyLoaded: boolean
  activeRequest: string | null
  recovering: boolean
  error: string
  errorStepID?: string
  emptySourcesFor: string | null
  companionState: CompanionState | null
}

export type SendOptions = {
  retry?: Message
  requestID?: string
  isBranch?: boolean
  replyToID?: string
  conclusionID?: string
  conclusionStatus?: Message['conclusion_status']
  excerptID?: string
  evidenceForID?: string
}

const companionStates = new Set<CompanionState>(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])

function replyState(message: Message): CompanionState {
  const state = message.companion_state
  return state && companionStates.has(state) ? state : 'idle'
}

function restoreTranscript(saved: Message[], local: Message[]) {
  const persisted = new Set(saved.map(message => message.request_id))
  return [...saved, ...local.filter(message => !persisted.has(message.request_id))]
}

// The workspace owns the conversation. Chat panes can subscribe and unmount without stopping a reply.
export class LearningConversation {
  private snapshot: Snapshot = {
    messages: [], loading: true, historyLoaded: false, activeRequest: null, recovering: false, error: '', emptySourcesFor: null, companionState: null,
  }
  private listeners = new Set<() => void>()
  private history: AbortController | null = null
  private reply: AbortController | null = null
  private recovery: AbortController | null = null
  private disposed = false
  private path: string

  constructor(private conversationID: string, private onUnauthorized: (cause: unknown) => Promise<void>) {
    this.path = `/conversations/${encodeURIComponent(conversationID)}/messages`
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }

  getSnapshot = () => this.snapshot

  private publish(patch: Partial<Snapshot>) {
    this.snapshot = { ...this.snapshot, ...patch }
    for (const listener of this.listeners) listener()
  }

  async load() {
    if (this.disposed || this.history || this.reply) return
    const controller = new AbortController()
    const session = getSessionRevision()
    this.history = controller
    const current = () => !controller.signal.aborted && session === getSessionRevision()
    if (this.snapshot.error && !this.snapshot.messages.length) this.publish({ loading: true, error: '' })
    try {
      const saved = await api<Message[]>(this.path, { signal: controller.signal })
      if (current()) this.publish({ messages: restoreTranscript(saved, this.snapshot.messages), historyLoaded: true, error: '' })
    } catch (cause) {
      if (current()) await this.reportError(cause, current)
    } finally {
      if (this.history === controller) this.history = null
      if (current()) this.publish({ loading: false })
    }
  }

  send(content: string, stepID: string, onRestCommitted: () => void, options: SendOptions = {}) {
    const { retry, replyToID, isBranch, conclusionID, excerptID, evidenceForID } = options
    const text = content.trim()
    if (!text || this.disposed || this.reply || this.snapshot.loading) return
    const requestID = retry?.request_id ?? options.requestID ?? crypto.randomUUID()
    const input: ReplyInput = {
      content: retry?.content ?? text, step_id: retry ? retry.step_id : stepID, reply_to_id: retry ? retry.reply_to_id : replyToID,
      conclusion_id: retry ? retry.conclusion_id : conclusionID,
      excerpt_id: retry ? retry.excerpt_id : excerptID,
      evidence_for_id: retry ? retry.evidence_for_id : evidenceForID,
    }
    const controller = new AbortController()
    this.reply = controller
    this.history?.abort()
    const user: Message = {
      ...input, id: `${requestID}-user`, request_id: requestID, role: 'user', status: 'completed', sources: [], created_at: new Date().toISOString(),
      is_branch: retry?.is_branch ?? isBranch,
      conclusion_status: retry?.conclusion_status ?? options.conclusionStatus,
    }
    const assistant: Message = { ...user, id: `${requestID}-assistant`, role: 'assistant', content: '', status: 'streaming',
      reply_to_id: undefined, conclusion_id: undefined, conclusion_status: undefined, excerpt_id: undefined, evidence_for_id: undefined }
    const messages = this.snapshot.messages.some(item => item.request_id === requestID)
      ? this.snapshot.messages.map(item => item.request_id === requestID && item.role === 'assistant' ? { ...assistant, id: item.id, created_at: item.created_at } : item)
      : [...this.snapshot.messages, user, assistant]
    this.publish({ messages, activeRequest: requestID, companionState: 'thinking', error: '', errorStepID: undefined, emptySourcesFor: null })
    void this.receive(input, requestID, controller, onRestCommitted)
    return requestID
  }

  pause() { this.reply?.abort() }

  dispose() {
    this.disposed = true
    this.history?.abort()
    this.reply?.abort()
    this.recovery?.abort()
    this.listeners.clear()
  }

  private async reportError(cause: unknown, current: () => boolean) {
    try { await this.onUnauthorized(cause) } catch (failure) {
      if (current()) this.publish({ error: errorMessage(failure) })
    }
  }

  private async receive(input: ReplyInput, requestID: string, controller: AbortController, onRestCommitted: () => void) {
    const session = getSessionRevision()
    const current = () => !this.disposed && this.reply === controller && session === getSessionRevision()
    const updateAssistant = (update: (message: Message) => Message, patch?: Partial<Snapshot>) => {
      const messages = this.snapshot.messages.map(item => item.request_id === requestID && item.role === 'assistant' ? update(item) : item)
      this.publish({ ...patch, messages })
    }
    try {
      await readReply(this.conversationID, input, requestID, controller.signal, (event, value) => {
        if (!current() || controller.signal.aborted) return
        if (event === 'meta') {
          const { user_message_id, assistant_message_id } = value as { user_message_id: string; assistant_message_id: string }
          this.publish({ messages: this.snapshot.messages.map(item => item.request_id === requestID
            ? { ...item, id: item.role === 'user' ? user_message_id : assistant_message_id } : item) })
        }
        if (event === 'delta') updateAssistant(item => ({ ...item, content: item.content + (value as { text: string }).text }))
        if (event === 'state') {
          const state = (value as { companion_state: CompanionState }).companion_state
          if (companionStates.has(state)) updateAssistant(item => ({ ...item, companion_state: state }), { companionState: state })
        }
        if (event === 'sources') {
          const { sources, source_status } = value as { sources: Source[]; source_status?: Message['source_status'] }
          updateAssistant(item => ({ ...item, sources, source_status }), { emptySourcesFor: sources.length || source_status ? null : requestID })
        }
        if (event === 'done') {
          const final = (value as { message: Message }).message
          updateAssistant(() => final, { companionState: replyState(final) })
          if (final.companion_state === 'sleepy') onRestCommitted()
        }
      })
    } catch (cause) {
      if (!current()) return
      updateAssistant(item => ({ ...item, status: 'failed' }), { companionState: 'encouraging', errorStepID: input.step_id })
      if (controller.signal.aborted) this.publish({ error: '这一轮已暂停，可以继续提问或重试。' })
      else await this.reportError(cause, current)
      if (current()) await this.reconcile(requestID, current, onRestCommitted)
    } finally {
      if (current()) {
        this.reply = null
        this.publish({ activeRequest: null, recovering: false })
      }
    }
  }

  private async reconcile(requestID: string, current: () => boolean, onRestCommitted: () => void) {
    const controller = new AbortController()
    this.recovery = controller
    this.publish({ recovering: true })
    const timeout = setTimeout(() => controller.abort(), 4000)
    try {
      const saved = await api<Message[]>(this.path, { signal: controller.signal })
      if (!current() || controller.signal.aborted) return
      const completed = saved.find(item => item.request_id === requestID && item.role === 'assistant' && item.status === 'completed')
      this.publish({
        messages: restoreTranscript(saved, this.snapshot.messages),
        historyLoaded: true,
        ...(completed && { error: '', companionState: replyState(completed) }),
      })
      if (completed?.companion_state === 'sleepy') onRestCommitted()
    } catch { /* Preserve local messages if history cannot be read yet. */ }
    finally {
      clearTimeout(timeout)
      if (this.recovery === controller) this.recovery = null
    }
  }
}
