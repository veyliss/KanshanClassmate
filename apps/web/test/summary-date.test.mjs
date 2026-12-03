import assert from 'node:assert/strict'
import test from 'node:test'
import { dateInTimezone, isSummaryDate, shiftSummaryDate, summaryDateFromURL, summaryDateURL } from '../src/summaryDate.ts'

test('today follows the explicit timezone at UTC day boundaries', () => {
  const now = new Date('2026-12-02T16:05:00Z')
  assert.equal(dateInTimezone(now, 'Asia/Shanghai'), '2026-12-03')
  assert.equal(dateInTimezone(now, 'UTC'), '2026-12-02')
  assert.equal(dateInTimezone(new Date('2026-12-03T00:05:00Z'), 'America/Los_Angeles'), '2026-12-02')
})

test('calendar navigation preserves leap dates and ignores DST hour lengths', () => {
  assert.equal(shiftSummaryDate('2024-03-01', -1), '2024-02-29')
  assert.equal(shiftSummaryDate('2026-03-01', -1), '2026-02-28')
  assert.equal(shiftSummaryDate('2026-01-01', -1), '2025-12-31')
  assert.equal(shiftSummaryDate('2026-03-09', -1), '2026-03-08')
  assert.equal(shiftSummaryDate('2026-11-02', -1), '2026-11-01')
})

test('history dates accept real ISO calendar dates and fall back for malformed dates', () => {
  assert.equal(summaryDateFromURL('?tab=growth&date=2024-02-29'), '2024-02-29')
  for (const value of ['2026-02-29', '2026-02-30', '2026-13-01', '2026-1-01', '0000-01-01', '2026-12-03extra', '']) {
    assert.equal(isSummaryDate(value), false, value)
    assert.equal(summaryDateFromURL(`?tab=growth&date=${value}`), null, value)
  }
  assert.equal(summaryDateFromURL('?tab=growth'), null)
})

test('date URLs preserve unrelated query fields and return to an unpinned today', () => {
  const previous = summaryDateURL('http://fixture.local/?tab=growth&keep=yes', '2026-12-02', '2026-12-03')
  assert.equal(previous.searchParams.get('date'), '2026-12-02')
  assert.equal(previous.searchParams.get('keep'), 'yes')
  assert.equal(previous.searchParams.get('tab'), 'growth')
  const today = summaryDateURL(previous.href, '2026-12-03', '2026-12-03')
  assert.equal(today.searchParams.has('date'), false)
  assert.equal(today.searchParams.get('keep'), 'yes')
})
