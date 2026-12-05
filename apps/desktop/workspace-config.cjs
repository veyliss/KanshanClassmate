const fs = require('node:fs')
const path = require('node:path')

const loopbackHosts = new Set(['127.0.0.1', 'localhost', '[::1]'])

function normalizeWorkspaceOrigin(value) {
  const message = '请输入 HTTPS 学习空间地址。本机服务也可以使用 HTTP。'
  if (typeof value !== 'string' || value.length > 2048 || !URL.canParse(value.trim())) throw new Error(message)
  const url = new URL(value.trim())
  const localHTTP = url.protocol === 'http:' && loopbackHosts.has(url.hostname)
  if ((!localHTTP && url.protocol !== 'https:') || url.username || url.password) throw new Error(message)
  return url.origin
}

function readWorkspaceOrigin(file, { override, fallback } = {}) {
  if (override?.trim()) return normalizeWorkspaceOrigin(override)
  try {
    const config = JSON.parse(fs.readFileSync(file, 'utf8'))
    return normalizeWorkspaceOrigin(config?.origin)
  } catch (error) {
    if (error.code !== 'ENOENT') throw new Error('学习空间配置读取失败，请重新填写地址。')
  }
  return fallback?.trim() ? normalizeWorkspaceOrigin(fallback) : undefined
}

function saveWorkspaceOrigin(file, value) {
  const origin = normalizeWorkspaceOrigin(value)
  fs.mkdirSync(path.dirname(file), { recursive: true })
  const temporaryFile = file + '.' + process.pid + '.tmp'
  try {
    fs.writeFileSync(temporaryFile, JSON.stringify({ origin }), { mode: 0o600 })
    fs.renameSync(temporaryFile, file)
  } finally {
    fs.rmSync(temporaryFile, { force: true })
  }
}

module.exports = { normalizeWorkspaceOrigin, readWorkspaceOrigin, saveWorkspaceOrigin }
