import assert from 'node:assert/strict'
import test from 'node:test'
import fs from 'node:fs'
import ts from 'typescript'

function loadAPI(navigator = globalThis.navigator) {
  const source = fs.readFileSync(new URL('../src/api.ts', import.meta.url), 'utf8')
  const compiled = ts.transpileModule(source, { compilerOptions: {
    target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS,
  } }).outputText
  const module = { exports: {} }
  new Function('exports', 'navigator', compiled)(module.exports, navigator)
  return module.exports
}

function deferred() {
  let resolve
  const promise = new Promise(yes => { resolve = yes })
  return { promise, resolve }
}

const session = () => Response.json({ user_id: 'fixture-user' })

test('windows wait for the shared cookie before establishing a fresh session', async t => {
  const previous = globalThis.fetch, first = deferred(), firstPost = deferred()
  t.after(() => { globalThis.fetch = previous })
  let queue = Promise.resolve(), posts = 0, identity = ''
  const navigator = { locks: { request(name, callback) {
    assert.equal(name, 'kanshan-session')
    const request = queue.then(callback)
    queue = request.catch(() => {})
    return request
  } } }
  globalThis.fetch = async () => {
    if (++posts === 1) {
      firstPost.resolve()
      await first.promise
      identity = 'first-visitor'
    }
    return Response.json({ user_id: identity || 'duplicate-visitor' })
  }
  const a = loadAPI(navigator).ensureSession(), b = loadAPI(navigator).ensureSession()
  await firstPost.promise
  const postsBeforeCookie = posts
  first.resolve()
  const sessions = await Promise.all([a, b])
  assert.equal(postsBeforeCookie, 1)
  assert.deepEqual(sessions.map(session => session.user_id), ['first-visitor', 'first-visitor'])
})

test('concurrent and late 401 responses share one replacement session', async t => {
  const previous = globalThis.fetch, next = deferred()
  t.after(() => { globalThis.fetch = previous })
  let posts = 0, resets = 0
  globalThis.fetch = () => ++posts === 1 ? session() : next.promise
  const api = loadAPI()
  await Promise.all([api.ensureSession(), api.ensureSession()])
  const cause = new api.APIError(401, 'unauthorized', 'expired')
  api.subscribeSessionReset(() => { resets++ })
  const first = api.restoreSession(cause), second = api.restoreSession(cause)
  assert.equal(first, second)
  assert.equal(api.getSessionRevision(), 1)
  assert.equal(resets, 1)
  assert.equal(posts, 2)
  next.resolve(session())
  await first
  await api.restoreSession(cause)
  assert.equal(posts, 2)
  const offline = new Error('offline')
  await assert.rejects(api.restoreSession(offline), error => error === offline)
})

test('old successful responses are rejected even when their JSON body arrives after recovery', async t => {
  const previous = globalThis.fetch, body = deferred(), reading = deferred()
  t.after(() => { globalThis.fetch = previous })
  globalThis.fetch = path => path.endsWith('/session') ? session() : {
    ok: true, status: 200, json: () => { reading.resolve(); return body.promise },
  }
  const api = loadAPI()
  await api.ensureSession()
  const oldRequest = api.api('/home')
  await reading.promise
  await api.restoreSession(new api.APIError(401, 'unauthorized', 'expired'))
  body.resolve({ goals: [{ id: 'old' }], total_xp: 999 })
  await assert.rejects(oldRequest, api.SessionChangedError)
})

test('session-bound reads pair resource data with the replacement identity after recovery', async t => {
  const previous = globalThis.fetch, body = deferred(), reading = deferred()
  t.after(() => { globalThis.fetch = previous })
  let posts = 0, reads = 0
  globalThis.fetch = path => {
    if (path.endsWith('/session')) return Response.json({ user_id: ++posts === 1 ? 'old' : 'new' })
    if (++reads === 1) return {
      ok: true, status: 200, json: () => { reading.resolve(); return body.promise },
    }
    return Response.json({ total_xp: 10 })
  }
  const api = loadAPI()
  const request = api.readSessionResource('/home', new AbortController().signal)
  await reading.promise
  await api.restoreSession(new api.APIError(401, 'unauthorized', 'expired'))
  body.resolve({ total_xp: 60 })
  assert.deepEqual(await request, { data: { total_xp: 10 }, session: 1, userID: 'new' })
  assert.equal(reads, 2)
})

test('session-bound reads retry unauthorized requests only once', async t => {
  const previous = globalThis.fetch
  t.after(() => { globalThis.fetch = previous })
  let posts = 0, reads = 0
  globalThis.fetch = path => {
    if (path.endsWith('/session')) { posts++; return session() }
    reads++
    return Response.json({ code: 'unauthorized', message: 'expired' }, { status: 401 })
  }
  const api = loadAPI()
  await assert.rejects(api.readSessionResource('/knowledge-cards', new AbortController().signal), error => error.status === 401)
  assert.equal(posts, 2)
  assert.equal(reads, 2)
})

test('failed recovery stays shared for old 401s and allows an explicit reconnect', async t => {
  const previous = globalThis.fetch
  t.after(() => { globalThis.fetch = previous })
  let posts = 0
  globalThis.fetch = () => ++posts === 2
    ? Response.json({ code: 'unavailable', message: '离线' }, { status: 503 }) : session()
  const api = loadAPI()
  await api.ensureSession()
  const cause = new api.APIError(401, 'unauthorized', 'expired')
  const first = api.restoreSession(cause), second = api.restoreSession(cause)
  assert.equal(first, second)
  await assert.rejects(first, error => error.status === 503)
  await assert.rejects(api.restoreSession(cause), error => error.status === 503)
  assert.equal(posts, 2)
  await api.ensureSession()
  await api.restoreSession(cause)
  assert.equal(posts, 3)
  assert.equal(api.getSessionRevision(), 1)
})

test('401 errors retain their request revision and resource writes are not replayed', async t => {
  const previous = globalThis.fetch, response = deferred()
  t.after(() => { globalThis.fetch = previous })
  const requests = []
  globalThis.fetch = (path, init) => {
    requests.push([path, init?.method || 'GET'])
    return path.endsWith('/session') ? session() : response.promise
  }
  const api = loadAPI()
  await api.ensureSession()
  const oldWrite = api.api('/goals/old/completion', { method: 'PUT' })
  const expired = new api.APIError(401, 'unauthorized', 'expired')
  await api.restoreSession(expired)
  response.resolve(Response.json({ code: 'unauthorized', message: 'expired' }, { status: 401 }))
  let cause
  try { await oldWrite } catch (error) { cause = error }
  assert.equal(cause.sessionRevision, 0)
  await api.restoreSession(cause)
  assert.deepEqual(requests, [
    ['/api/v1/session', 'POST'], ['/api/v1/goals/old/completion', 'PUT'], ['/api/v1/session', 'POST'],
  ])
})

test('old responses are rejected before delivery and reset listeners can unsubscribe', async t => {
  const previous = globalThis.fetch, response = deferred()
  t.after(() => { globalThis.fetch = previous })
  globalThis.fetch = path => path.endsWith('/session') ? session() : response.promise
  const api = loadAPI()
  await api.ensureSession()
  let resets = 0
  const unsubscribe = api.subscribeSessionReset(() => { resets++ })
  const pending = api.checkedFetch('/home')
  await api.restoreSession(new api.APIError(401, 'unauthorized', 'expired'))
  assert.equal(resets, 1)
  unsubscribe()
  response.resolve(Response.json({ total_xp: 999 }))
  await assert.rejects(pending, api.SessionChangedError)
  await api.restoreSession(new api.APIError(401, 'unauthorized', 'expired again'))
  assert.equal(api.getSessionRevision(), 2)
  assert.equal(resets, 1)
})
