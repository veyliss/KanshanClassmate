import assert from 'node:assert/strict'
import fs from 'node:fs'
import test from 'node:test'
import ts from 'typescript'

function loadExplore(fetch) {
  const modules = {}
  for (const name of ['api', 'stream', 'exploreApi']) {
    const source = fs.readFileSync(new URL(`../src/${name}.ts`, import.meta.url), 'utf8')
    const compiled = ts.transpileModule(source, { compilerOptions: {
      target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS,
    } }).outputText
    const exports = {}
    new Function('exports', 'require', 'fetch', compiled)(exports, path => modules[path], fetch)
    modules[`./${name}`] = exports
  }
  return { api: modules['./api'], explore: modules['./exploreApi'] }
}

const headers = { 'Content-Type': 'text/event-stream' }
const frame = (event, data) => `event: ${event}\r\ndata: ${JSON.stringify(data)}\r\n\r\n`

test('the Explore feed reads the published ranks and original links from its own endpoint', async () => {
  const topic = { id: 'q-1', rank: 3, title: '为什么会有潮汐？', excerpt: '了解月球引力。', url: 'https://www.zhihu.com/question/123?utm_source=local#answer' }
  const { signal } = new AbortController()
  const { explore } = loadExplore((url, options) => {
    assert.equal(url, '/api/v1/explore/hot-topics')
    assert.equal(options.credentials, 'same-origin')
    assert.equal(options.signal, signal)
    return Response.json({ topics: [topic] })
  })
  assert.deepEqual(await explore.listHotTopics(signal), [topic])
})

test('Zhida streams deltas split across packets, verifies its provider, and stops at done', async () => {
  const content = frame('delta', { text: '月球' }) + frame('delta', { text: '引力。' }) +
    frame('done', { provider: 'zhihu_zhida' }) + frame('delta', { text: '迟到片段' })
  const bytes = new TextEncoder().encode(content)
  const body = new ReadableStream({
    start(controller) {
      for (let offset = 0; offset < bytes.length; offset += 7) controller.enqueue(bytes.slice(offset, offset + 7))
      controller.close()
    },
  })
  const { signal } = new AbortController()
  const { explore } = loadExplore((url, options) => {
    assert.equal(url, '/api/v1/explore/zhida')
    assert.equal(options.method, 'POST')
    assert.equal(options.signal, signal)
    assert.equal(options.headers.Accept, 'text/event-stream')
    assert.deepEqual(JSON.parse(options.body), { question: '为什么会有潮汐？' })
    return new Response(body, { headers })
  })
  const pieces = []
  await explore.readZhida('为什么会有潮汐？', signal, text => pieces.push(text))
  assert.deepEqual(pieces, ['月球', '引力。'])
})

test('Zhida distinguishes partial rejection, disconnected streams, and an unverified provider', async () => {
  const delta = frame('delta', { text: '已返回部分。' })
  for (const [tail, expected] of [
    [frame('error', { code: 'unavailable', message: '知乎直答暂不可用。' }), /暂不可用/],
    ['', /连接已中断/],
    [frame('done', { provider: 'other' }), /未确认回答来源/],
  ]) {
    const { explore } = loadExplore(() => new Response(delta + tail, { headers }))
    const pieces = []
    await assert.rejects(explore.readZhida('为什么会有潮汐？', new AbortController().signal, text => pieces.push(text)), expected)
    assert.deepEqual(pieces, ['已返回部分。'])
  }
})

test('a cancelled Zhida request discards later chunks and releases the stream', async () => {
  const controller = new AbortController()
  let released = false
  const content = frame('delta', { text: '保留的正文' }) + frame('delta', { text: '取消后的正文' })
  const body = new ReadableStream({
    start(stream) { stream.enqueue(new TextEncoder().encode(content)) },
    cancel() { released = true },
  })
  const { explore } = loadExplore(() => new Response(body, { headers }))
  const pieces = []
  await assert.rejects(explore.readZhida('潮汐是什么？', controller.signal, text => {
    pieces.push(text)
    controller.abort()
  }), { name: 'AbortError' })
  assert.deepEqual(pieces, ['保留的正文'])
  assert.equal(released, true)
})
