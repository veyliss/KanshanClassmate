import assert from 'node:assert/strict'
import test from 'node:test'
import { draftWithReviewQuestion, restoredReviewID, reviewMatchesStage, reviewQuestion } from '../src/reviewTask.ts'

test('review restoration requires its original goal, stage and learning view', () => {
  const state = { other: 'preserved', kanshan: { goalID: 'g1', stepID: 's1', reviewID: 'r1' } }
  assert.equal(restoredReviewID(state, 'learn'), 'r1')
  for (const view of ['home', 'roadmap', 'growth', 'settings']) assert.equal(restoredReviewID(state, view), null)
  for (const invalid of [null, {}, { kanshan: null }, { kanshan: { reviewID: 'r1' } },
    { kanshan: { goalID: 'g1', stepID: '', reviewID: 'r1' } }, { kanshan: { goalID: 'g1', stepID: 's1', reviewID: 1 } }]) {
    assert.equal(restoredReviewID(invalid, 'learn'), null)
  }
})

test('review content must match both current goal and exact stage', () => {
  const task = { goal_id: 'g1', step_id: 's1' }
  assert.equal(reviewMatchesStage(task, 'g1', 's1'), true)
  assert.equal(reviewMatchesStage(task, 'g1', 's2'), false)
  assert.equal(reviewMatchesStage(task, 'g2', 's1'), false)
})

test('question prefilling preserves existing text, avoids duplicates and never truncates a full draft', () => {
  const original = '我的原提问\n  保留这些空格  '
  assert.equal(draftWithReviewQuestion(original), `${original}\n${reviewQuestion}`)
  assert.equal(draftWithReviewQuestion(''), reviewQuestion)
  assert.equal(draftWithReviewQuestion(`${original}\n${reviewQuestion}`), `${original}\n${reviewQuestion}`)
  assert.equal(draftWithReviewQuestion('字'.repeat(8000)), undefined)
  assert.equal(draftWithReviewQuestion('字'.repeat(8000 - reviewQuestion.length - 1))?.length, 8000)
})

test('the preset cannot introduce a first-person difficulty sentence', () => {
  const sentences = reviewQuestion.split(/[。！!？?；;\n]/u).map(value => value.trim()).filter(Boolean)
  assert.ok(sentences.length > 0)
  assert.ok(sentences.every(value => !/^(我|还是)/u.test(value)))
  assert.ok(!/想休息|先休息|我不会|没弄懂/u.test(reviewQuestion))
})
