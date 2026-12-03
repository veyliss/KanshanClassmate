const path = require('node:path')
const { app, BrowserWindow, dialog, ipcMain, screen, session, shell } = require('electron')

function workspaceOrigin() {
  const url = new URL(process.env.DESKTOP_WEB_URL || 'http://127.0.0.1:5173')
  const localHTTP = url.protocol === 'http:' && ['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname)
  if ((!localHTTP && url.protocol !== 'https:') || url.username || url.password) {
    throw new Error('DESKTOP_WEB_URL 应为本机 HTTP 或 HTTPS 学习空间地址。')
  }
  return url.origin
}

let origin
let pet
let workspace
let companionState = 'idle'
const companionStates = new Set(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])

function allowSource(value) {
  if (!URL.canParse(value)) return false
  const url = new URL(value)
  return url.protocol === 'https:' && !url.username && !url.password && !url.port &&
    (url.hostname === 'zhihu.com' || url.hostname.endsWith('.zhihu.com'))
}

function makeWindow(options) {
  const window = new BrowserWindow({
    ...options,
    show: false,
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      nodeIntegration: false,
      contextIsolation: true,
      sandbox: true,
    },
  })
  const preventNavigation = event => {
    if (!URL.canParse(event.url) || new URL(event.url).origin !== origin) event.preventDefault()
  }
  window.webContents.on('will-frame-navigate', preventNavigation)
  window.webContents.on('will-redirect', preventNavigation)
  window.webContents.setWindowOpenHandler(({url}) => {
    if (allowSource(url)) void shell.openExternal(url).catch(() => {
      if (!window.isDestroyed()) dialog.showErrorBox('原文打开失败', '请检查系统默认浏览器设置。')
    })
    return { action: 'deny' }
  })
  return window
}

async function load(window, url) {
  try {
    await window.loadURL(url)
    if (!window.isDestroyed()) window.show()
  } catch {
    if (window.isDestroyed()) return
    dialog.showErrorBox('学习空间打开失败', '请确认学习空间已启动：' + origin)
    window.close()
  }
}

function petBounds(expanded, current) {
  const area = current ? screen.getDisplayMatching(current).workArea : screen.getPrimaryDisplay().workArea
  const width = Math.min(expanded ? 304 : 156, area.width)
  const height = Math.min(expanded ? 364 : 170, area.height)
  const right = current ? current.x + current.width : area.x + area.width - 24
  const bottom = current ? current.y + current.height : area.y + area.height - 24
  return {
    width, height,
    x: Math.max(area.x, Math.min(right - width, area.x + area.width - width)),
    y: Math.max(area.y, Math.min(bottom - height, area.y + area.height - height)),
  }
}

function openPet() {
  if (pet && !pet.isDestroyed()) { pet.show(); return }
  pet = makeWindow({
    title: '刘看山', ...petBounds(false), alwaysOnTop: true, frame: false,
    transparent: true, backgroundColor: '#00000000', hasShadow: false,
    resizable: false, fullscreenable: false, maximizable: false,
  })
  pet.on('closed', () => { pet = undefined })
  void load(pet, origin + '/?view=pet')
}

function openWorkspace(question) {
  if (workspace && !workspace.isDestroyed()) {
    if (workspace.isMinimized()) workspace.restore()
    workspace.show()
    if (question) workspace.webContents.send('workspace:question')
    return
  }
  workspace = makeWindow({
    title: '看山同学', width: 1040, height: 760, minWidth: 340, minHeight: 420,
    backgroundColor: '#f7f6eb',
  })
  workspace.on('closed', () => {
    workspace = undefined
    setCompanionState('idle')
  })
  void load(workspace, origin + (question ? '/?tab=learn' : '/'))
}

function setCompanionState(state) {
  companionState = state
  if (pet && !pet.isDestroyed()) pet.webContents.send('pet:companion-state', state)
}

function fromWindow(event, window) {
  const frame = event.senderFrame
  return window && !window.isDestroyed() && event.sender === window.webContents && frame &&
    frame === window.webContents.mainFrame && URL.canParse(frame.url) && new URL(frame.url).origin === origin
}

app.whenReady().then(() => {
  origin = workspaceOrigin()
  session.defaultSession.setPermissionRequestHandler((_contents, _permission, respond) => respond(false))
  session.defaultSession.setPermissionCheckHandler(() => false)
  ipcMain.on('pet:expand', (event, expanded) => {
    if (fromWindow(event, pet) && typeof expanded === 'boolean') pet.setBounds(petBounds(expanded, pet.getBounds()))
  })
  ipcMain.on('pet:workspace', (event, mode) => {
    if (fromWindow(event, pet) && (mode === 'learn' || mode === 'workspace')) openWorkspace(mode === 'learn')
  })
  ipcMain.on('pet:close', event => { if (fromWindow(event, pet)) pet.close() })
  ipcMain.on('workspace:companion-state', (event, state) => {
    if (fromWindow(event, workspace) && companionStates.has(state)) setCompanionState(state)
  })
  ipcMain.on('pet:request-companion-state', event => {
    if (fromWindow(event, pet)) event.sender.send('pet:companion-state', companionState)
  })
  openPet()
  app.on('activate', openPet)
}).catch(error => { dialog.showErrorBox('桌面伙伴启动失败', error.message); app.quit() })

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit() })
