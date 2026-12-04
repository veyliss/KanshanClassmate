import { useCallback, useEffect, useRef, useState } from 'react'
import { api, errorMessage, getSessionRevision, type Goal, type KnowledgeCard, type KnowledgeCardSummary } from './api'
import { Icon } from './Icon'
import { CopyButton, Markdown } from './Markdown'
import { Sources } from './Sources'
import './knowledge-cards.css'

type Unauthorized = (cause: unknown) => Promise<void>
type Mutation = { kind: 'save'; messageID: string } | { kind: 'delete'; cardID: string }
type Feedback = { text: string; error?: boolean } | null

export function useKnowledgeCards(goalID: string, onUnauthorized: Unauthorized) {
  const [cards, setCards] = useState<KnowledgeCardSummary[]>([])
  const [loading, setLoading] = useState(true)
  const [listError, setListError] = useState('')
  const [mutation, setMutation] = useState<Mutation | null>(null)
  const [feedback, setFeedback] = useState<Feedback>(null)
  const [open, setOpen] = useState(false)
  const [selectedID, setSelectedID] = useState<string | null>(null)
  const alive = useRef(false)
  const listRequest = useRef<AbortController | null>(null)
  const writeRequest = useRef<AbortController | null>(null)

  const refresh = useCallback(async () => {
    if (!alive.current) return
    const session = getSessionRevision()
    listRequest.current?.abort()
    const controller = new AbortController()
    listRequest.current = controller
    const current = () => alive.current && session === getSessionRevision() && !controller.signal.aborted
    setLoading(true); setListError('')
    try {
      const data = await api<KnowledgeCardSummary[]>(`/knowledge-cards?goal_id=${encodeURIComponent(goalID)}`, { signal: controller.signal })
      if (current()) setCards(data)
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setListError(errorMessage(failure)) }
      }
    } finally {
      if (current()) setLoading(false)
      if (listRequest.current === controller) listRequest.current = null
    }
  }, [goalID, onUnauthorized])

  useEffect(() => {
    alive.current = true
    setCards([]); setMutation(null); setFeedback(null); setSelectedID(null); setOpen(false)
    void refresh()
    return () => {
      alive.current = false
      listRequest.current?.abort()
      writeRequest.current?.abort()
      writeRequest.current = null
    }
  }, [refresh])

  async function mutate(operation: Mutation) {
    if (writeRequest.current || !alive.current) return
    const session = getSessionRevision()
    const controller = new AbortController()
    writeRequest.current = controller
    const current = () => alive.current && session === getSessionRevision() && !controller.signal.aborted
    setMutation(operation); setFeedback(null)
    try {
      let saved: KnowledgeCard | undefined
      if (operation.kind === 'save') {
        saved = await api<KnowledgeCard>('/knowledge-cards', {
          method: 'POST', signal: controller.signal, body: JSON.stringify({ message_id: operation.messageID }),
        })
      } else {
        await api(`/knowledge-cards/${encodeURIComponent(operation.cardID)}`, { method: 'DELETE', signal: controller.signal })
      }
      if (!current()) return
      // A list read begun before this confirmed write must not erase it or revive a deleted card.
      listRequest.current?.abort()
      if (saved) {
        const card = saved
        setCards(previous => [card, ...previous.filter(item => item.id !== card.id)])
        setFeedback({ text: '已保存到知识卡片。' })
      } else if (operation.kind === 'delete') {
        setCards(previous => previous.filter(item => item.id !== operation.cardID))
        setSelectedID(previous => previous === operation.cardID ? null : previous)
        setFeedback({ text: '知识卡片已删除，原对话仍保留。' })
      }
      // Reconcile other cards too, including an initial list read superseded by the write.
      void refresh()
      return true
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) {
          if (current()) setFeedback({ text: `${operation.kind === 'save' ? '保存' : '删除'}失败。${errorMessage(failure)}`, error: true })
        }
      }
    } finally {
      if (writeRequest.current === controller) writeRequest.current = null
      if (current()) setMutation(null)
    }
  }

  return {
    cards, loading, listError, mutation, feedback, open, selectedID, refresh,
    save: (messageID: string) => mutate({ kind: 'save', messageID }),
    remove: (cardID: string) => mutate({ kind: 'delete', cardID }),
    showIndex: () => { setSelectedID(null); setOpen(true); void refresh() },
    showCard: (cardID: string) => { setSelectedID(cardID); setOpen(true) },
    select: (cardID: string | null) => setSelectedID(cardID),
    close: () => setOpen(false),
  }
}

type CardState = ReturnType<typeof useKnowledgeCards>

function savedDate(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric' }).format(date)
}

function previewExcerpt(value: string) {
  return value.replace(/^ {0,3}#{1,6}[ \t]+/gm, '').replace(/(\*\*|__)([^\n]*?)\1/g, '$2').trim()
}

export function KnowledgeCards({ goal, branch, state, onUnauthorized, onExcerpt }: {
  goal: Goal; branch?: { id: string; title: string }; state: CardState; onUnauthorized: Unauthorized; onExcerpt: (card: KnowledgeCard) => void
}) {
  const [detail, setDetail] = useState<KnowledgeCard | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailError, setDetailError] = useState<{ id: string; text: string } | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [confirming, setConfirming] = useState(false)
  const dialog = useRef<HTMLDialogElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const index = useRef<HTMLElement>(null)
  const cancelDelete = useRef<HTMLButtonElement>(null)
  const deleteButton = useRef<HTMLButtonElement>(null)
  const cards = branch ? state.cards.filter(card => card.step_id === branch.id) : state.cards
  const selected = cards.find(card => card.id === state.selectedID)
  const currentDetail = detail?.id === state.selectedID ? detail : null

  useEffect(() => {
    const element = dialog.current
    if (state.open && !element?.open) element?.showModal()
    if (!state.open && element?.open) element.close()
  }, [state.open])

  useEffect(() => () => { if (dialog.current?.open) dialog.current.close() }, [])

  useEffect(() => {
    setConfirming(false)
    if (!state.open || !state.selectedID) { setDetail(null); return }
    const cardID = state.selectedID
    const controller = new AbortController(), session = getSessionRevision()
    const current = () => !controller.signal.aborted && session === getSessionRevision()
    setDetail(null); setDetailError(null); setDetailLoading(true)
    heading.current?.focus({ preventScroll: true })
    api<KnowledgeCard>(`/knowledge-cards/${encodeURIComponent(cardID)}`, { signal: controller.signal })
      .then(card => { if (current()) setDetail(card) })
      .catch(async cause => {
        if (current()) {
          try { await onUnauthorized(cause) } catch (failure) { if (current()) setDetailError({ id: cardID, text: errorMessage(failure) }) }
        }
      })
      .finally(() => { if (current()) setDetailLoading(false) })
    return () => controller.abort()
  }, [state.open, state.selectedID, goal.id, attempt, onUnauthorized])

  useEffect(() => { if (confirming) cancelDelete.current?.focus() }, [confirming])

  function returnToIndex() {
    const id = state.selectedID
    state.select(null)
    requestAnimationFrame(() => {
      const previous = index.current?.querySelector<HTMLButtonElement>(`[data-card-id="${CSS.escape(id || '')}"]`)
      if (previous) previous.focus({ preventScroll: true })
      else index.current?.focus({ preventScroll: true })
    })
  }

  async function removeCard(cardID: string) {
    if (await state.remove(cardID)) requestAnimationFrame(() => {
      if (!dialog.current?.open) return
      const next = index.current?.querySelector<HTMLButtonElement>('[data-card-id]')
      if (next) next.focus({ preventScroll: true })
      else index.current?.focus({ preventScroll: true })
    })
  }

  function cancelRemoval() {
    setConfirming(false)
    requestAnimationFrame(() => deleteButton.current?.focus({ preventScroll: true }))
  }

  return (
    <dialog ref={dialog} className="knowledge-cards" aria-labelledby="knowledge-cards-title"
      onCancel={event => { event.preventDefault(); state.close() }} onClose={state.close}
      onClick={event => { if (event.target === dialog.current) state.close() }}>
      <header className="knowledge-cards-heading">
        <div><h2 id="knowledge-cards-title">知识卡片</h2><p>{branch?.title ?? goal.title}</p></div>
        <button type="button" className="knowledge-cards-close" autoFocus aria-label="关闭知识卡片" onClick={state.close}><Icon name="x" size={20} /></button>
      </header>
      <div className="knowledge-cards-pages" data-reading={!!state.selectedID}>
        <section ref={index} className="knowledge-cards-index" aria-label={branch ? '当前分支的知识卡片索引' : '当前目标的知识卡片索引'} tabIndex={-1}>
          <div className="knowledge-cards-index-heading"><span>{cards.length} 张卡片</span><button type="button" onClick={() => void state.refresh()} disabled={state.loading}>刷新索引</button></div>
          {state.listError && <div className="knowledge-cards-error" role="alert"><p>{state.listError}</p><button type="button" onClick={() => void state.refresh()}>重新读取</button></div>}
          {state.loading && <p className="knowledge-cards-status" role="status">正在读取卡片…</p>}
          {!state.loading && !state.listError && !cards.length && <div className="knowledge-cards-empty"><h3>还没有知识卡片</h3><p>在看山的回复旁点击「保存为知识卡片」，把讲解和原文出处留在这里。</p></div>}
          <ul>{cards.map(card => <li key={card.id}>
            <button type="button" className="knowledge-cards-item" data-card-id={card.id} aria-current={state.selectedID === card.id ? 'true' : undefined}
              disabled={state.mutation?.kind === 'delete'} onClick={() => state.select(card.id)}>
              <strong>{card.title}</strong><span className="knowledge-cards-excerpt">{previewExcerpt(card.excerpt)}</span>
              <time dateTime={card.created_at}>{savedDate(card.created_at)}保存</time>
            </button>
          </li>)}</ul>
        </section>
        <section className="knowledge-cards-detail" aria-label="知识卡片内容">
          {state.selectedID ? <>
            <div className="knowledge-cards-detail-top"><button type="button" onClick={returnToIndex}><Icon name="chevronRight" size={15} />返回索引</button>
              {currentDetail && <time dateTime={currentDetail.created_at}>{savedDate(currentDetail.created_at)}保存</time>}
            </div>
            <h3 ref={heading} tabIndex={-1}>{currentDetail?.title || selected?.title || '知识卡片'}</h3>
            {detailLoading && <p className="knowledge-cards-status" role="status">正在读取完整讲解…</p>}
            {detailError?.id === state.selectedID && <div className="knowledge-cards-error" role="alert"><p>{detailError.text}</p><button type="button" onClick={() => setAttempt(value => value + 1)}>重试读取</button></div>}
            {currentDetail && <>
              <Markdown content={currentDetail.content} />
              <div className="knowledge-cards-detail-sources"><Sources sources={currentDetail.sources} /></div>
              <div className="knowledge-cards-detail-actions"><CopyButton label="复制卡片" getText={() => currentDetail.content} />
                <button type="button" className="learning-note-link" onClick={() => onExcerpt(currentDetail)}>摘到笔记</button>
                {!confirming && <button type="button" ref={deleteButton} className="knowledge-cards-delete" disabled={!!state.mutation} onClick={() => setConfirming(true)}><Icon name="trash" size={14} />删除卡片</button>}
              </div>
              {confirming && <div className="knowledge-cards-confirm" role="group" aria-label="确认删除知识卡片">
                <p>删除这张知识卡片？原对话和学习进度会保留。</p>
                <div><button type="button" ref={cancelDelete} disabled={!!state.mutation} onClick={cancelRemoval}>取消</button>
                  <button type="button" className="knowledge-cards-delete" disabled={!!state.mutation} onClick={() => void removeCard(currentDetail.id)}>{state.mutation?.kind === 'delete' ? '正在删除…' : '确认删除'}</button></div>
              </div>}
            </>}
          </> : state.cards.length > 0 && <div className="knowledge-cards-reading-empty"><Icon name="book" size={25} /><h3>从索引选一张卡片</h3><p>学习手记保存了完整的讲解和参考资料。</p></div>}
        </section>
      </div>
      {state.feedback && <p className={`knowledge-cards-feedback${state.feedback.error ? ' is-error' : ''}`} role={state.feedback.error ? 'alert' : 'status'}>{state.feedback.text}</p>}
    </dialog>
  )
}
