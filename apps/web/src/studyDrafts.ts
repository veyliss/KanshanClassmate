export function readStudyDraft<T>(key: string): T | undefined {
  try {
    const value = localStorage.getItem(key)
    return value ? JSON.parse(value) : undefined
  } catch { return undefined }
}

export function saveStudyDraft(key: string, draft?: object) {
  try {
    if (draft) localStorage.setItem(key, JSON.stringify(draft))
    else localStorage.removeItem(key)
  } catch { /* The in-memory editor still works when storage is unavailable. */ }
}
