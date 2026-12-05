const assert = require('node:assert/strict')
const fs = require('node:fs')
const os = require('node:os')
const path = require('node:path')
const { test } = require('node:test')
const { normalizeWorkspaceOrigin, readWorkspaceOrigin, saveWorkspaceOrigin } = require('../workspace-config.cjs')

test('keeps the learning space origin and permits HTTP on loopback only', () => {
  assert.equal(normalizeWorkspaceOrigin(' https://example.com/?tab=learn '), 'https://example.com')
  assert.equal(normalizeWorkspaceOrigin('http://127.0.0.1:8088'), 'http://127.0.0.1:8088')
  assert.equal(normalizeWorkspaceOrigin('http://[::1]:8088'), 'http://[::1]:8088')
  for (const input of ['', 'http://example.com', 'file:///tmp/index.html', 'https://user:pass@example.com']) {
    assert.throws(() => normalizeWorkspaceOrigin(input), /请输入 HTTPS/)
  }
})

test('a fresh install can prompt for an address or use the build default', t => {
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), 'kanshan-connection-'))
  t.after(() => fs.rmSync(folder, { recursive: true, force: true }))
  const config = path.join(folder, 'workspace.json')

  assert.equal(readWorkspaceOrigin(config), undefined)
  assert.equal(readWorkspaceOrigin(config, { fallback: 'https://preview.example.com' }), 'https://preview.example.com')
  saveWorkspaceOrigin(config, 'https://learn.example.com/')
  assert.equal(readWorkspaceOrigin(config, { fallback: 'https://preview.example.com' }), 'https://learn.example.com')
  assert.equal(readWorkspaceOrigin(config, { override: 'http://localhost:8088' }), 'http://localhost:8088')

  fs.writeFileSync(config, 'invalid')
  assert.throws(() => readWorkspaceOrigin(config), /配置读取失败/)
  saveWorkspaceOrigin(config, 'http://127.0.0.1:8088')
  assert.equal(readWorkspaceOrigin(config), 'http://127.0.0.1:8088')
})
