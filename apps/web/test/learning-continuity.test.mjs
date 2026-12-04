import assert from 'node:assert/strict'
import fs from 'node:fs'
import test from 'node:test'
import ts from 'typescript'
import * as study from '../src/recentLessons.ts'

function loadModule(name, imports = {}) {
  const source = fs.readFileSync(new URL(`../src/${name}.ts`, import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
  })
  const exports = {}
  new Function('exports', 'require', outputText)(exports, dependency => imports[dependency])
  return exports
}

const api = loadModule('api')
const stream = loadModule('stream', { './api': api })
const { LearningConversation } = loadModule('LearningConversation', { './api': api, './stream': stream })
const { conversationScrollState, createConversationReading } = loadModule('conversationReading', { './recentLessons': study })

function replyStream() {
  const encoder = new TextEncoder()
  let writer
  const body = new ReadableStream({ start(controller) { writer = controller } })
  return {
    response: new Response(body, { headers: { 'Content-Type': 'text/event-stream' } }),
    event(name, data) { writer.enqueue(encoder.encode(`event: ${name}\ndata: ${JSON.stringify(data)}\n\n`)) },
    fail(cause) { writer.error(cause) },
  }
}

function when(conversation, condition) {
  if (condition(conversation.getSnapshot())) return Promise.resolve(conversation.getSnapshot())
  return new Promise(resolve => {
    const unsubscribe = conversation.subscribe(() => {
      const snapshot = conversation.getSnapshot()
      if (!condition(snapshot)) return
      unsubscribe()
      resolve(snapshot)
    })
  })
}

async function completeReply(conversation, requestID, reply, content) {
  const completed = {
    ...conversation.getSnapshot().messages.find(item => item.role === 'assistant' && item.request_id === requestID),
    id: 'saved-reply', content, status: 'completed',
  }
  reply.event('done', { message: completed })
  return when(conversation, state => state.activeRequest === null)
}

test('leaving the chat pane keeps the reply running and a new subscriber sees the same turn', { timeout: 2000 }, async t => {
  const reply = replyStream()
  let signal, reads = 0
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    if (init.method === 'POST') {
      signal = init.signal
      return reply.response
    }
    reads++
    return Response.json([])
  })

  const conversation = new LearningConversation('example', async error => { throw error })
  t.after(() => conversation.dispose())
  await conversation.load()
  const unsubscribe = conversation.subscribe(() => {})
  const requestID = conversation.send('帮我理解这个阶段', 'stage-a', () => {})
  reply.event('delta', { text: '第一部分。' })
  await when(conversation, state => state.messages.at(-1).content === '第一部分。')
  unsubscribe()

  reply.event('delta', { text: '第二部分。' })
  await conversation.load()
  assert.equal(reads, 1)
  assert.equal(signal.aborted, false)
  assert.equal(conversation.send('另一条提问', 'stage-a', () => {}), undefined)
  const visibleAgain = await when(conversation, state => state.messages.at(-1).content === '第一部分。第二部分。')
  assert.equal(visibleAgain.activeRequest, requestID)

  const finished = await completeReply(conversation, requestID, reply, '第一部分。第二部分。第三部分。')
  assert.equal(finished.messages.length, 2)
  assert.equal(finished.messages.at(-1).status, 'completed')
  assert.equal(finished.messages.at(-1).content, '第一部分。第二部分。第三部分。')
})

test('history started before sending cannot overwrite a newly completed reply', { timeout: 2000 }, async t => {
  const reply = replyStream()
  let returnStaleHistory, historySignal, reads = 0
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    if (init.method === 'POST') return reply.response
    if (++reads === 1) return Response.json([])
    historySignal = init.signal
    return new Promise(resolve => { returnStaleHistory = resolve })
  })
  const conversation = new LearningConversation('example', async error => { throw error })
  t.after(() => conversation.dispose())
  await conversation.load()
  const refresh = conversation.load()
  const requestID = conversation.send('新的问题', 'stage-a', () => {})
  assert.equal(historySignal.aborted, true)
  await completeReply(conversation, requestID, reply, '新回复')
  returnStaleHistory(Response.json([]))
  await refresh
  assert.equal(conversation.getSnapshot().messages.at(-1).content, '新回复')
})

test('intentionally pausing still allows an idempotent retry in the original stage', { timeout: 2000 }, async t => {
  const first = replyStream(), retry = replyStream()
  const requests = []
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    if (init.method !== 'POST') return Response.json([])
    requests.push({ key: init.headers['Idempotency-Key'], input: JSON.parse(init.body) })
    if (requests.length === 1) {
      init.signal.addEventListener('abort', () => first.fail(init.signal.reason), { once: true })
      return first.response
    }
    return retry.response
  })
  const conversation = new LearningConversation('example', async error => { throw error })
  t.after(() => conversation.dispose())
  await conversation.load()
  const requestID = conversation.send('第一个问题', 'stage-a', () => {}, { replyToID: 'old-assistant-reply' })
  first.event('delta', { text: '没有讲完的部分' })
  await when(conversation, state => state.messages.at(-1).content === '没有讲完的部分')
  conversation.pause()
  const paused = await when(conversation, state => state.activeRequest === null)
  assert.equal(paused.messages.at(-1).status, 'failed')

  const original = paused.messages[0]
  assert.equal(original.reply_to_id, 'old-assistant-reply')
  assert.equal(conversation.send(original.content, 'stage-b', () => {}, { retry: original, replyToID: 'unrelated-reply' }), requestID)
  const finished = await completeReply(conversation, requestID, retry, '完整的回答')
  assert.deepEqual(requests[1], requests[0])
  assert.equal(finished.messages.length, 2)
  assert.equal(finished.messages.at(-1).content, '完整的回答')
})

test('resending an unacknowledged quiz keeps one turn and the original excerpt', { timeout: 2000 }, async t => {
  const retry = replyStream()
  const requests = []
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    if (init.method !== 'POST') return Response.json([])
    requests.push({ key: init.headers['Idempotency-Key'], input: JSON.parse(init.body) })
    return requests.length === 1 ? Response.json({ message: '未能接收请求' }, { status: 503 }) : retry.response
  })
  const conversation = new LearningConversation('example', async error => { throw error })
  t.after(() => conversation.dispose())
  await conversation.load()
  const options = { requestID: 'quiz-request', excerptID: 'original-excerpt' }
  assert.equal(conversation.send('请出一道题', 'stage-a', () => {}, options), options.requestID)
  const failed = await when(conversation, state => state.activeRequest === null)
  assert.equal(failed.messages[0].id, 'quiz-request-user')
  assert.equal(failed.messages[0].excerpt_id, options.excerptID)
  assert.equal(conversation.send('请出一道题', 'stage-a', () => {}, options), options.requestID)
  const finished = await completeReply(conversation, options.requestID, retry, '谁应该关闭通道？')
  assert.deepEqual(requests, Array(2).fill({
    key: options.requestID, input: { step_id: 'stage-a', content: '请出一道题', excerpt_id: options.excerptID },
  }))
  assert.equal(finished.messages.length, 2)
})

test('disposing the workspace cancels its request and ignores late reply data', { timeout: 2000 }, async t => {
  const reply = replyStream()
  let signal
  t.mock.method(globalThis, 'fetch', async (path, init) => {
    if (init.method !== 'POST') return Response.json([])
    signal = init.signal
    return reply.response
  })
  const conversation = new LearningConversation('example', async error => { throw error })
  await conversation.load()
  const requestID = conversation.send('尚未结束的问题', 'stage-a', () => assert.fail('disposed reply committed'))
  conversation.dispose()
  assert.equal(signal.aborted, true)
  reply.event('done', { message: { request_id: requestID, companion_state: 'sleepy' } })
  await new Promise(setImmediate)
  assert.equal(conversation.getSnapshot().messages.at(-1).status, 'streaming')
})

test('resume opens the stage last read within each goal and respects path revisions', () => {
  const { recentLessonFor } = study
  const go = { conversation_id: 'go-chat', path_version: 3, steps: [
    { id: 'go-1', title: '环境搭建', completed: false },
    { id: 'go-3', title: '并发入门', completed: false },
  ] }
  const rag = { conversation_id: 'rag-chat', path_version: 1, steps: [{ id: 'rag-1', title: '检索' }] }
  const recent = new Map([
    ['go-chat', { stepID: 'go-3', title: '并发入门', version: null }],
    ['rag-chat', { stepID: 'rag-1', title: '检索', version: null }],
  ])
  assert.equal(recentLessonFor(go, recent).stepID, 'go-3')
  assert.equal(recentLessonFor(rag, recent).stepID, 'rag-1')
  assert.equal(recentLessonFor({ ...go, steps: [go.steps[0]] }, recent), null)
  recent.set('go-chat', { stepID: 'retired', title: '已归档阶段', version: 2 })
  assert.equal(recentLessonFor(go, recent).stepID, 'retired')
})

function storage() {
  const values = new Map()
  return {
    getItem: key => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
  }
}

function useStorage(t, name, value) {
  const previous = Object.getOwnPropertyDescriptor(globalThis, name)
  Object.defineProperty(globalThis, name, { configurable: true, writable: true, value })
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, name, previous)
    else delete globalThis[name]
  })
}

test('a new window resumes the last goal and reading positions for the same account', t => {
  useStorage(t, 'localStorage', storage())
  useStorage(t, 'sessionStorage', storage())
  const rag = { id: 'rag', conversation_id: 'rag-chat' }
  const go = { id: 'go', conversation_id: 'go-chat' }
  const goals = [rag, go]
  const lesson = { stepID: 'go-3', title: '并发入门', version: null }
  const reading = {
    allSteps: false,
    stagePosition: { scrollTop: 4650, messageKey: 'third-answer:assistant', offset: -50 },
    allPosition: { scrollTop: 900, messageKey: 'older-answer:assistant', offset: -10 },
  }
  study.saveRecentLesson('account-a', go, lesson)
  const oldWindow = createConversationReading('account-a', goals)
  oldWindow.set('go-chat.go-3', reading)
  oldWindow.flush()

  globalThis.sessionStorage = storage()
  const reopened = createConversationReading('account-a', goals)
  assert.equal(study.readRecentGoal('account-a', goals), 'go')
  assert.deepEqual(study.readRecentLessons('account-a', goals).get('go-chat'), lesson)
  assert.deepEqual(reopened.get('go-chat.go-3'), reading)
  assert.equal(study.readRecentGoal('account-b', goals), null)
  assert.equal(study.readRecentLessons('account-b', goals).size, 0)
  assert.equal(createConversationReading('account-b', goals).get('go-chat.go-3'), undefined)
})

test('rereading history near the bottom does not engage automatic following', () => {
  assert.deepEqual(conversationScrollState({ scrollHeight: 5220, scrollTop: 4650, clientHeight: 520 }), {
    atBottom: false, showLatest: false,
  })
  assert.deepEqual(conversationScrollState({ scrollHeight: 5220, scrollTop: 4700, clientHeight: 520 }), {
    atBottom: true, showLatest: false,
  })
})

test('recent branches are scoped to the account, conversation, and mainline stage', t => {
  useStorage(t, 'localStorage', storage())
  const branch = { id: 'deep-branch', title: '无缓冲同步' }
  study.saveRecentBranch('account-a', 'go-chat', 'stage-one', branch)
  study.saveRecentBranch('account-a', 'go-chat', 'stage-two', { id: 'other-branch', title: '其他阶段' })

  assert.deepEqual(study.readRecentBranch('account-a', 'go-chat', 'stage-one'), branch)
  assert.equal(study.readRecentBranch('account-a', 'go-chat', 'stage-two').id, 'other-branch')
  assert.equal(study.readRecentBranch('account-b', 'go-chat', 'stage-one'), null)
  assert.equal(study.readRecentBranch('account-a', 'other-chat', 'stage-one'), null)
})
