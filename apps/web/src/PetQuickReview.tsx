import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { api, APIError, errorMessage, getSessionRevision, readSessionResource, restoreSession, subscribeSessionReset } from './api'
import type { KnowledgeCard, KnowledgeCardSummary } from './api'
import { Icon } from './Icon'
import { Markdown } from './Markdown'
import { usePetReceiptSeen } from './usePetReceiptSeen'

const reviewLength = 30_000
export type PetReviewRound = { card: KnowledgeCardSummary; deadline: number; session: number; flipped: boolean; deadlineSeen?: boolean }
type Deck = { cards: KnowledgeCardSummary[]; session: number }

export function PetQuickReview({ round, setRound, remaining, openWorkspace }: {
  round: PetReviewRound | null
  setRound: Dispatch<SetStateAction<PetReviewRound | null>>
  remaining: number
  openWorkspace: () => void
}) {
  const [deck, setDeck] = useState<Deck | null>(null)
  const listRequest = useRef<AbortController | null>(null)
  const [listError, setListError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [answer, setAnswer] = useState<KnowledgeCard | null>(null)
  const [answerError, setAnswerError] = useState('')
  const [answerAttempt, setAnswerAttempt] = useState(0)
  const timing = useRef<HTMLSpanElement>(null)
  const flipped = round?.flipped ?? false
  const cards = deck?.cards
  const due = round && !flipped && !round.deadlineSeen && remaining === 0 && cards?.some(card => card.id === round.card.id)

  usePetReceiptSeen(timing, due ? round.deadline : undefined, deadline => {
    setRound(current => current?.deadline === deadline && !current.flipped ? { ...current, deadlineSeen: true } : current)
  })

  useEffect(() => subscribeSessionReset(() => {
    setDeck(null)
    setAnswer(null)
    setListError('')
    setAnswerError('')
    if (!listRequest.current) setAttempt(value => value + 1)
  }), [])

  useEffect(() => {
    const request = new AbortController()
    listRequest.current = request
    setDeck(null)
    setListError('')
    async function loadDeck() {
      try {
        const { data, session } = await readSessionResource<KnowledgeCardSummary[]>('/knowledge-cards', request.signal)
        if (request.signal.aborted) return
        if (session !== getSessionRevision()) {
          setAttempt(value => value + 1)
          return
        }
        setDeck({ cards: data, session })
        setRound(current => current?.session === session && !data.some(card => card.id === current.card.id) ? null : current)
      } catch (cause) {
        if (!request.signal.aborted) setListError(errorMessage(cause))
      } finally {
        if (listRequest.current === request) listRequest.current = null
      }
    }
    void loadDeck()
    return () => {
      request.abort()
      if (listRequest.current === request) listRequest.current = null
    }
  }, [attempt, setRound])

  useEffect(() => {
    if (!round?.flipped || round.session !== deck?.session || round.session !== getSessionRevision()) return
    const request = new AbortController()
    const current = () => !request.signal.aborted && round.session === getSessionRevision()
    setAnswerError('')
    void api<KnowledgeCard>(`/knowledge-cards/${encodeURIComponent(round.card.id)}`, { signal: request.signal }).then(card => {
      if (current()) setAnswer(card)
    }).catch(async cause => {
      if (!current()) return
      if (cause instanceof APIError && cause.status === 404) {
        setDeck(null)
        setRound(current => current === round ? null : current)
        setAnswer(null)
        setAttempt(value => value + 1)
        return
      }
      // A renewed session gets a fresh deck. Never fetch the previous session's selected card again.
      try { await restoreSession(cause) } catch (failure) { if (current()) setAnswerError(errorMessage(failure)) }
    })
    return () => request.abort()
  }, [answerAttempt, deck?.session, round, setRound])

  function draw() {
    if (!deck?.cards.length || deck.session !== getSessionRevision()) return
    const choices = deck.cards.length > 1 ? deck.cards.filter(card => card.id !== round?.card.id) : deck.cards
    const card = choices[Math.floor(Math.random() * choices.length)]
    setAnswer(null)
    setAnswerError('')
    setRound({ card, deadline: Date.now() + reviewLength, session: deck.session, flipped: false })
  }

  return <div className="pet-feature">
    <h2>30 秒复习</h2>
    {listError ? <>
      <p role="alert">{listError}</p>
      <div className="pet-feature-actions"><button type="button" onClick={() => setAttempt(value => value + 1)}>重试读取</button></div>
    </> : !cards ? <p role="status">正在读取知识卡片…</p>
      : !cards.length ? <>
        <p>还没有知识卡片。在学习空间里保存一张，就可以回来复习。</p>
        <div className="pet-feature-actions"><button type="button" onClick={openWorkspace}>打开学习空间</button></div>
      </> : !round ? <>
        <p>从已保存的知识卡里随机抽一张，先回想要点，再翻面核对。</p>
        <div className="pet-feature-actions"><button type="button" className="pet-feature-primary" onClick={draw}><Icon name="layers" size={15} />抽一张</button></div>
      </> : <>
        <div className="pet-review-card">
          <strong>{round.card.title}</strong>
          {!flipped && <span className="pet-review-timing" ref={timing} role={remaining === 0 ? 'status' : 'timer'}>
            {remaining === 0 ? '时间到，可以翻面了' : `还剩 ${Math.ceil(remaining / 1000)} 秒`}
          </span>}
          {flipped && (answer ? <div className="pet-review-answer" role="region" aria-label="知识卡讲解"><Markdown content={answer.content} /></div>
            : answerError ? <p role="alert">{answerError}</p> : <p role="status">正在翻面…</p>)}
        </div>
        <div className="pet-feature-actions">
          {!flipped && <button type="button" className="pet-feature-primary" onClick={() => setRound({ ...round, flipped: true })}>翻面核对</button>}
          {flipped && answerError && <button type="button" onClick={() => setAnswerAttempt(value => value + 1)}>重试读取</button>}
          <button type="button" onClick={draw}>再抽一张</button>
        </div>
      </>}
  </div>
}
