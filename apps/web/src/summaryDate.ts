export function isSummaryDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value) || value.startsWith('0000-')) return false
  const date = new Date(`${value}T12:00:00Z`)
  return !Number.isNaN(date.getTime()) && date.toISOString().slice(0, 10) === value
}

export function summaryDateFromURL(search: string): string | null {
  const value = new URLSearchParams(search).get('date')
  return value && isSummaryDate(value) ? value : null
}

export function browserTimezone(): string {
  try {
    const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (timezone) {
      new Intl.DateTimeFormat('zh-CN', { timeZone: timezone }).format()
      return timezone
    }
  } catch { /* Use the same explicit fallback for the date and API query. */ }
  return 'UTC'
}

export function dateInTimezone(now: Date, timezone: string): string {
  const parts = new Intl.DateTimeFormat('en-US', { timeZone: timezone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(now)
  return ['year', 'month', 'day'].map(type => parts.find(part => part.type === type)?.value).join('-')
}

// Calendar navigation uses UTC fields so DST and the host's timezone cannot skip a date.
export function shiftSummaryDate(value: string, days: number): string {
  const date = new Date(`${value}T12:00:00Z`)
  date.setUTCDate(date.getUTCDate() + days)
  return date.toISOString().slice(0, 10)
}

export function summaryDateURL(href: string, date: string, today: string): URL {
  const url = new URL(href)
  url.searchParams.set('tab', 'growth')
  if (date === today) url.searchParams.delete('date')
  else url.searchParams.set('date', date)
  return url
}
