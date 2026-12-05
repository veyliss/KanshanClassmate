const assert = require('node:assert/strict')
const { EventEmitter } = require('node:events')
const fs = require('node:fs')
const { createRequire } = require('node:module')
const os = require('node:os')
const path = require('node:path')
const { test } = require('node:test')
const { compileFunction } = require('node:vm')

const desktop = path.resolve(__dirname, '..')
const entry = path.join(desktop, 'main.cjs')
const desktopRequire = createRequire(entry)
const execute = compileFunction(fs.readFileSync(entry, 'utf8'), ['require', '__dirname', 'process'], { filename: entry })
const origin = 'https://learn.example.com'
const settle = () => new Promise(resolve => setImmediate(resolve))

async function start(t, { platform = 'win32', lock = true, defaultWebURL = origin } = {}) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'kanshan-startup-'))
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }))
  const windows = []
  const messages = []
  const handlers = new Map()
  let focused
  let menu
  let lockRequests = 0
  let quits = 0
  const errors = []

  class Window extends EventEmitter {
    constructor(options) {
      super()
      this.options = options
      this.webContents = Object.assign(new EventEmitter(), {
        mainFrame: {},
        setWindowOpenHandler() {},
        isLoading: () => this.loading,
        send: channel => messages.push(channel),
      })
      windows.push(this)
    }
    loadURL(url) {
      this.webContents.mainFrame.url = url
      this.loading = true
      return new Promise(resolve => {
        this.finishLoading = () => { this.loading = false; resolve() }
      })
    }
    async loadFile(file) { this.file = file }
    isDestroyed() { return this.destroyed === true }
    isVisible() { return this.visible === true && !this.minimized }
    isMinimized() { return this.minimized === true }
    restore() { this.minimized = false }
    focus() { focused = this }
    show() { this.visible = true; this.focus() }
    showInactive() { this.visible = true }
    close() { this.destroyed = true; this.emit('closed') }
  }

  const app = Object.assign(new EventEmitter(), {
    isPackaged: true,
    requestSingleInstanceLock() { lockRequests++; return lock },
    whenReady: () => Promise.resolve(),
    getPath: () => directory,
    quit() { quits++ },
  })
  const ipcMain = Object.assign(new EventEmitter(), { handle: (channel, callback) => handlers.set(channel, callback) })
  const display = { id: 1, workArea: { x: 0, y: 0, width: 1200, height: 800 } }
  const electron = {
    app, ipcMain, BrowserWindow: Window,
    Menu: { buildFromTemplate: value => value },
    Tray: class {
      setContextMenu(value) { menu = value }
      setToolTip() {}
    },
    dialog: { showErrorBox: (...args) => errors.push(args) },
    nativeImage: { createFromPath: () => ({ crop() { return this }, resize() { return this } }) },
    net: { fetch: async () => ({ ok: true, json: async () => ({ status: 'ok' }) }) },
    screen: Object.assign(new EventEmitter(), { getAllDisplays: () => [display], getPrimaryDisplay: () => display }),
    session: { defaultSession: { setPermissionRequestHandler() {}, setPermissionCheckHandler() {} } },
  }

  function requireForTest(name) {
    if (name === 'electron') return electron
    if (name === './package.json') return { defaultWebURL }
    return desktopRequire(name)
  }

  execute(requireForTest, desktop, { platform, env: {}, resourcesPath: desktop })
  await settle()
  assert.deepEqual(errors, [])
  return { app, ipcMain, handlers, windows, messages, menu, directory, lockRequests, quits, focused: () => focused }
}

function sender(window) {
  return { sender: window.webContents, senderFrame: window.webContents.mainFrame }
}

test('Windows opens one pet and one workspace, and a repeated launch restores the workspace', async t => {
  const { app, windows, ipcMain, messages, lockRequests, focused } = await start(t)
  const [pet, workspace] = windows
  assert.equal(lockRequests, 1)
  assert.equal(windows.length, 2)
  assert.equal(pet.options.skipTaskbar, true)
  assert.equal(pet.webContents.mainFrame.url, origin + '/?view=pet')
  assert.equal(workspace.webContents.mainFrame.url, origin + '/')

  app.emit('second-instance')
  await settle()
  assert.equal(windows.length, 2)
  assert.equal(workspace.isVisible(), false)

  workspace.finishLoading()
  await settle()
  pet.finishLoading()
  await settle()
  assert.equal(pet.isVisible(), true)
  assert.equal(focused(), workspace)

  workspace.minimized = true
  app.emit('second-instance')
  await settle()
  assert.equal(workspace.isMinimized(), false)
  assert.equal(focused(), workspace)
  assert.equal(windows.length, 2)

  workspace.close()
  app.emit('second-instance')
  await settle()
  const reopened = windows[2]
  assert.equal(windows.length, 3)
  assert.equal(reopened.options.title, workspace.options.title)
  ipcMain.emit('pet:workspace', sender(pet), 'learn')
  assert(!messages.includes('workspace:question'))
  reopened.finishLoading()
  ipcMain.emit('workspace:learning-ready', sender(reopened))
  await settle()
  assert.equal(messages.filter(channel => channel === 'workspace:question').length, 1)
  assert.equal(focused(), reopened)
})

test('a second Windows process exits before creating any windows', async t => {
  const { windows, lockRequests, quits } = await start(t, { lock: false })
  assert.equal(lockRequests, 1)
  assert.equal(quits, 1)
  assert.equal(windows.length, 0)
})

test('a fresh Windows install keeps one settings window until it connects', async t => {
  const { app, handlers, windows, directory } = await start(t, { defaultWebURL: '' })
  assert.equal(windows.length, 1)
  const [settings] = windows
  assert.equal(path.basename(settings.file), 'index.html')

  app.emit('second-instance')
  await settle()
  assert.equal(windows.length, 1)

  await handlers.get('connection:connect')(sender(settings), origin)
  assert.equal(settings.isDestroyed(), true)
  assert.equal(windows[1].webContents.mainFrame.url, origin + '/?view=pet')
  assert.equal(windows[2].webContents.mainFrame.url, origin + '/')
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(directory, 'workspace.json'), 'utf8')), { origin })
})

test('macOS starts with its pet and can open the workspace from the tray', async t => {
  const { windows, menu, lockRequests } = await start(t, { platform: 'darwin' })
  assert.equal(lockRequests, 0)
  assert.equal(windows.length, 1)
  assert.equal(windows[0].webContents.mainFrame.url, origin + '/?view=pet')
  menu.find(item => item.label === '打开学习空间').click()
  assert.equal(windows[1].webContents.mainFrame.url, origin + '/')
})

test('Windows uses inline callouts during startup', () => {
  const preload = path.join(desktop, 'preload.cjs')
  const executePreload = compileFunction(fs.readFileSync(preload, 'utf8'), ['require', 'process'], { filename: preload })
  function detachedCallout(platform) {
    let bridge
    const electron = {
      contextBridge: { exposeInMainWorld: (_name, value) => { bridge = value } },
      ipcRenderer: {},
    }
    executePreload(() => electron, { platform, isMainFrame: false })
    return bridge.detachedPetCallout
  }
  assert.equal(detachedCallout('win32'), false)
  assert.equal(detachedCallout('darwin'), true)
})
