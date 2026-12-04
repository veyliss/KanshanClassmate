import { useCallback, useEffect, useRef, useState } from 'react'
import { api, APIError, errorMessage, getSessionRevision, type LearningNote, type NoteEdit, type NoteExcerpt } from './api'

type Unauthorized = (cause: unknown) => Promise<void>

function readDraft(key: string): NoteEdit | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(key) || 'null')
    if (typeof value?.content === 'string' && Number.isSafeInteger(value.revision) && value.revision >= 0) return value
  } catch { /* The stored note can still be read. */ }
  return null
}

export function useLearningNote(path: string, draftKey: string, open: boolean, onUnauthorized: Unauthorized, mutating: boolean) {
  const [draft, setDraft] = useState(() => readDraft(draftKey))
  const draftRef = useRef(draft)
  const [note, setNote] = useState<LearningNote>()
  const saved = useRef<NoteEdit | null>(null)
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [loadError, setLoadError] = useState('')
  const [saveError, setSaveError] = useState('')
  const [draftAvailable, setDraftAvailable] = useState(true)
  const alive = useRef(false)
  const pending = useRef<Promise<boolean> | null>(null)
  const pendingReads = useRef(new Set<Set<string>>())

  useEffect(() => {
    alive.current = true
    return () => { alive.current = false }
  }, [])

  const writeDraft = useCallback((next: NoteEdit | null) => {
    draftRef.current = next
    setDraft(next)
    try {
      if (next) sessionStorage.setItem(draftKey, JSON.stringify(next))
      else sessionStorage.removeItem(draftKey)
      setDraftAvailable(true)
    } catch { setDraftAvailable(false) }
  }, [draftKey])

  const refresh = useCallback(async (signal?: AbortSignal) => {
    const session = getSessionRevision()
    const current = () => alive.current && !signal?.aborted && session === getSessionRevision()
    if (!current()) return
    const reads = pendingReads.current
    const removedDuringRead = new Set<string>()
    reads.add(removedDuringRead)
    setLoading(true)
    setLoadError('')
    try {
      const result = await api<LearningNote>(path, { signal })
      if (!current()) return
      saved.current = result
      setNote(removedDuringRead.size
        ? { ...result, excerpts: result.excerpts.filter(item => !removedDuringRead.has(item.id)) }
        : result)
      if (draftRef.current?.content === result.content) writeDraft(null)
      setSaveError('')
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setLoadError(errorMessage(failure)) }
      }
    } finally {
      reads.delete(removedDuringRead)
      if (current()) setLoading(false)
    }
  }, [path, onUnauthorized, writeDraft])

  useEffect(() => {
    if (!open) return
    const request = new AbortController()
    void (async () => {
      await pending.current
      if (!request.signal.aborted) await refresh(request.signal)
    })()
    return () => request.abort()
  }, [open, refresh])

  const save = useCallback((): Promise<boolean> => {
    if (pending.current) return pending.current
    const edit = draftRef.current
    if (!edit) return Promise.resolve(true)
    if (!saved.current || edit.revision !== saved.current.revision) return Promise.resolve(false)
    const session = getSessionRevision()
    const current = () => alive.current && session === getSessionRevision()
    setSaving(true)
    setSaveError('')
    pending.current = (async () => {
      try {
        const result = await api<NoteEdit>(path, { method: 'PUT', body: JSON.stringify(edit) })
        if (!current()) return false
        saved.current = result
        setNote(previous => previous && { ...previous, ...result })
        const next = draftRef.current
        if (next) writeDraft(next.content === result.content ? null : { content: next.content, revision: result.revision })
        return true
      } catch (cause) {
        if (!current()) return false
        if (cause instanceof APIError && cause.code === 'note_conflict') {
          await refresh()
          return false
        }
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setSaveError(errorMessage(failure)) }
        return false
      } finally {
        pending.current = null
        if (current()) setSaving(false)
      }
    })()
    return pending.current
  }, [path, refresh, onUnauthorized, writeDraft])

  const conflict = !!(draft && note && draft.revision !== note.revision && draft.content !== note.content)
  useEffect(() => {
    if (!draft || !note || conflict || loading || loadError || saving || saveError || mutating) return
    const timer = window.setTimeout(() => { void save() }, 650)
    return () => window.clearTimeout(timer)
  }, [draft, note, conflict, loading, loadError, saving, saveError, save, mutating])

  function change(content: string) {
    const revision = draftRef.current?.revision ?? note?.revision
    if (revision === undefined) return
    writeDraft({ content, revision })
    setSaveError('')
  }

  function adoptLatestRevision() {
    if (draft && note) writeDraft({ content: draft.content, revision: note.revision })
  }

  function addExcerpt(excerpt: NoteExcerpt) {
    setNote(previous => previous && !previous.excerpts.some(item => item.id === excerpt.id)
      ? { ...previous, excerpts: [...previous.excerpts, excerpt] } : previous)
  }

  function removeExcerpt(id: string) {
    // A successful removal may complete after a concurrent read took its snapshot.
    for (const removedDuringRead of pendingReads.current) removedDuringRead.add(id)
    setNote(previous => previous && { ...previous, excerpts: previous.excerpts.filter(item => item.id !== id) })
  }

  return { note, draft, loading, saving, conflict, loadError, saveError, draftAvailable, change, refresh, save, addExcerpt, removeExcerpt,
    adoptLatestRevision, discardDraft: () => writeDraft(null) }
}
