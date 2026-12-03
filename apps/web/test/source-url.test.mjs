import assert from 'node:assert/strict'
import test from 'node:test'
import fs from 'node:fs'
import ts from 'typescript'

const compiled = ts.transpileModule(fs.readFileSync(new URL('../src/api.ts', import.meta.url), 'utf8'), {
  compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
}).outputText
const api = {}
new Function('exports', compiled)(api)

test('source links preserve HTTPS references and attribution across sites', () => {
  for (const link of [
    'https://www.zhihu.com/question/123?utm_source=fixture&utm_medium=openapi#answer',
    'https://go.dev/doc/?page=reference&lang=zh-CN',
    'https://例子.中国./资料',
  ]) {
    assert.equal(api.sourceURL(link), link)
  }
})

test('source links reject local destinations and nonstandard URL authority', () => {
  for (const link of [
    'http://go.dev/doc/',
    '//go.dev/doc/',
    'https://localhost/doc/',
    'https://docs.localhost/doc/',
    'https://docs.internal/doc/',
    'https://192.0.2.1/doc/',
    'https://[2001:db8::1]/doc/',
    'https://go.dev:443/doc/',
    'https://reader@go.dev/doc/',
    'https://@go.dev/doc/',
    'https://go.dev\\doc',
    'https://go.dev\t/doc/',
    'https://docs..example.com/doc/',
  ]) {
    assert.equal(api.sourceURL(link), undefined, link)
  }
})
