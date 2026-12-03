import assert from 'node:assert/strict'
import fs from 'node:fs'
import { createRequire } from 'node:module'
import test from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import ts from 'typescript'

const require = createRequire(import.meta.url)

function loadSource(file, dependencies = {}, fetch) {
  const source = fs.readFileSync(new URL(`../src/${file}`, import.meta.url), 'utf8')
  const compiled = ts.transpileModule(source, { compilerOptions: {
    target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX,
  } }).outputText
  const exports = {}
  new Function('exports', 'require', 'fetch', compiled)(exports, path => dependencies[path] ?? require(path), fetch)
  return exports
}

test('question discovery scopes reads to the selected stage and follows the returned offset on an empty page', async () => {
  const calls = []
  const api = loadSource('api.ts', {}, (url, options) => {
    calls.push({ url, options })
    if (calls.length === 1) return Response.json({ questions: [{ id: '123', title: 'Channel 如何阻塞？', url: 'https://www.zhihu.com/question/123' }] })
    if (calls.length === 2) return Response.json({ answers: [], next_offset: 8 })
    return Response.json({ answers: [{ id: '456', excerpt: '发送方等待接收方。', url: 'https://www.zhihu.com/question/123/answer/456' }], next_offset: null })
  })
  const { signal } = new AbortController()
  const [question] = await api.listZhihuQuestions('goal-1', 'stage-2', signal)
  const page = await api.listZhihuAnswers('goal-1', 'stage-2', question.id, 0, signal)
  assert.deepEqual(page.answers, [])
  assert.equal(page.next_offset, 8)
  const next = await api.listZhihuAnswers('goal-1', 'stage-2', question.id, page.next_offset, signal)
  assert.equal(next.answers[0].id, '456')
  assert.equal(next.next_offset, null)
  assert.deepEqual(calls.map(item => item.url), [
    '/api/v1/goals/goal-1/zhihu-questions?step_id=stage-2',
    '/api/v1/goals/goal-1/zhihu-questions/123/answers?step_id=stage-2',
    '/api/v1/goals/goal-1/zhihu-questions/123/answers?step_id=stage-2&offset=8',
  ])
  assert.ok(calls.every(({ options }) => options.signal === signal && options.credentials === 'same-origin'))
})

test('source list numbers match teaching order and represent a library document without a URL', () => {
  const dependencies = { './api': loadSource('api.ts'), './Icon': loadSource('Icon.tsx') }
  const { Sources } = loadSource('Sources.tsx', dependencies)
  const markup = renderToStaticMarkup(createElement(Sources, { sources: [
    { id: 'doc', title: '课程讲义', excerpt: '内存模型片段', url: '', provider: 'zhihu', knowledge_base: '并发专题' },
    { id: 'guide', title: '官方手册', excerpt: '通道章节', url: 'https://go.dev/ref/spec?utm_source=local#Channel_types', provider: 'zhihu' },
  ] }))
  assert.match(markup, /\[1\]<\/span> 课程讲义/)
  assert.match(markup, /知识库 · 并发专题/)
  assert.match(markup, /内存模型片段/)
  assert.match(markup, /\[2\]<\/span> 官方手册/)
  assert.match(markup, /href="https:\/\/go\.dev\/ref\/spec\?utm_source=local#Channel_types"/)
  assert.equal(markup.match(/<a href=/g)?.length, 1)
})
