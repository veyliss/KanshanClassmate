const path = require('node:path')
const { app, BrowserWindow, dialog, ipcMain, screen, session, shell } = require('electron')
const { leg, walkAlongEdge, walkPosition } = require('./pet-walk.cjs')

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
let petPanel
let petLayout
let panelRevision = 0
let petMoveTimer
let petWalk
let workspace
let companionState = 'idle'
const companionStates = new Set(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])
const petPanelName = 'kanshan-pet-panel'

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
  window.webContents.setWindowOpenHandler(({url, frameName}) => {
    if (window === pet && !petPanel && url === 'about:blank' && frameName === petPanelName) {
      return {
        action: 'allow',
        overrideBrowserWindowOptions: {
          parent: window, show: false, width: 300, height: 312, skipTaskbar: true, alwaysOnTop: true,
          frame: false, transparent: true, backgroundColor: '#00000000', hasShadow: false,
          resizable: false, minimizable: false, maximizable: false, fullscreenable: false,
        },
      }
    }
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

function clamp(value, min, max) {
  return Math.max(min, Math.min(value, max))
}

function calloutBounds(figure, area, expanded) {
  const gap = 9
  const left = area.x + 6
  const right = area.x + area.width - 6
  const top = area.y + 6
  const bottom = area.y + area.height - 6
  const panelWidth = 300
  const panelHeight = 312
  const targetWidth = expanded ? panelWidth : 174
  const targetHeight = expanded ? panelHeight : 48
  const beforeFigure = Math.min(figure.x - gap, right)
  const afterFigure = Math.max(figure.x + figure.width + gap, left)
  const aboveFigure = Math.min(figure.y - gap, bottom)
  const spaceLeft = beforeFigure - left
  const spaceRight = right - afterFigure
  const spaceBeside = Math.max(0, spaceLeft, spaceRight)
  const spaceAbove = Math.max(0, aboveFigure - top)

  // Pick the placement using the full panel so the bubble and panel appear on the same side.
  if (spaceBeside < panelWidth && spaceAbove / panelHeight > spaceBeside / panelWidth) {
    const width = Math.min(panelWidth, right - left)
    const height = Math.min(targetHeight, spaceAbove)
    const x = clamp(figure.x + Math.round((figure.width - width) / 2), left, right - width)
    return { placement: 'above', alignBottom: true, callout: { x, y: aboveFigure - height, width, height } }
  }

  const placement = spaceLeft >= spaceRight ? 'left' : 'right'
  const width = Math.min(targetWidth, spaceBeside)
  const x = placement === 'left' ? beforeFigure - width : afterFigure
  const startBelow = clamp(figure.y, top, bottom)
  const endAbove = clamp(figure.y + figure.height, top, bottom)
  const alignBottom = bottom - startBelow < Math.min(panelHeight, endAbove - top)
  const start = alignBottom ? top : startBelow
  const end = alignBottom ? endAbove : bottom
  const height = Math.min(targetHeight, end - start)
  const y = expanded && alignBottom ? end - height : clamp(figure.y + (expanded ? 0 : 18), start, end - height)
  return { placement, alignBottom, callout: { x, y, width, height } }
}

function setBoundsIfChanged(window, bounds) {
  const current = window.getBounds()
  if (bounds.x !== current.x || bounds.y !== current.y || bounds.width !== current.width || bounds.height !== current.height) {
    window.setBounds(bounds)
  }
}

function arrangePet(expanded) {
  clearTimeout(petMoveTimer)
  const current = pet.getBounds()
  // Read the figure's screen position from the current window, including any drag since the last layout.
  const figure = { ...petLayout.figure, x: current.x + petLayout.figure.x, y: current.y + petLayout.figure.y }
  const area = screen.getDisplayMatching(figure).workArea
  const { placement, alignBottom, callout } = calloutBounds(figure, area, expanded && !petPanel)
  const x = Math.min(figure.x, callout.x)
  const y = Math.min(figure.y, callout.y)
  const width = Math.max(figure.x + figure.width, callout.x + callout.width) - x
  const height = Math.max(figure.y + figure.height, callout.y + callout.height) - y
  setBoundsIfChanged(pet, { x, y, width, height })

  if (petPanel) {
    setBoundsIfChanged(petPanel, calloutBounds(figure, area, true).callout)
    if (!expanded && petPanel.isVisible()) {
      const returnFocus = petPanel.isFocused()
      petPanel.hide()
      if (returnFocus) pet.focus()
    }
  }

  const bounds = pet.getBounds()
  const inWindow = rect => ({ ...rect, x: rect.x - bounds.x, y: rect.y - bounds.y })
  petLayout = {
    expanded, placement, alignBottom, figure: inWindow(figure), callout: inWindow(callout),
    width: bounds.width, height: bounds.height,
    panelRevision: expanded && petPanel ? ++panelRevision : undefined,
  }
  pet.webContents.send('pet:layout', petLayout)
}

function registerPetPanel(window, { frameName, url }) {
  if (frameName !== petPanelName || url !== 'about:blank') return
  petPanel = window
  const denyNavigation = event => event.preventDefault()
  window.webContents.on('will-frame-navigate', denyNavigation)
  window.webContents.on('will-redirect', denyNavigation)
  window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }))
  window.on('closed', () => {
    if (petPanel !== window) return
    petPanel = undefined
    if (pet && !pet.isDestroyed() && petLayout.expanded) arrangePet(false)
  })
}

function destroyPetPanel() {
  const window = petPanel
  petPanel = undefined
  if (window && !window.isDestroyed()) window.destroy()
}

function finishPetWalk(notify = true) {
  if (!petWalk) return
  const { start, timer, window } = petWalk
  clearInterval(timer)
  if (!window.isDestroyed()) window.setPosition(start.x, start.y)
  petWalk = undefined
  if (notify && !window.isDestroyed()) {
    arrangePet(false)
    window.webContents.send('pet:walking', 'stopped')
  }
}

function startPetWalk() {
  if (petWalk) return
  arrangePet(false)
  const start = pet.getBounds()
  const figure = { ...petLayout.figure, x: start.x + petLayout.figure.x, y: start.y + petLayout.figure.y }
  const display = screen.getDisplayMatching(figure)
  const walk = {
    window: pet, start, displayID: display.id, legs: walkAlongEdge(start, display.workArea), startedAt: performance.now(),
    returning: false, phase: 'walking',
  }
  petWalk = walk
  pet.webContents.send('pet:walking', walk.phase)
  walk.timer = setInterval(() => {
    const position = walkPosition(walk.legs, performance.now() - walk.startedAt)
    if (position.done) {
      finishPetWalk()
      return
    }
    walk.window.setPosition(position.x, position.y)
    const phase = position.looking ? 'looking' : 'walking'
    if (walk.phase !== phase) {
      walk.phase = phase
      walk.window.webContents.send('pet:walking', phase)
    }
  }, 32)
}

function returnFromWalk() {
  if (!petWalk || petWalk.returning) return
  petWalk.returning = true
  petWalk.legs = [leg(pet.getBounds(), petWalk.start)]
  petWalk.startedAt = performance.now()
}

function finishWalkAfterDisplayChange(display) {
  if (petWalk?.displayID !== display.id) return
  const { start, window } = petWalk
  if (!window.isDestroyed()) {
    const area = screen.getDisplayMatching(window.getBounds()).workArea
    start.x = clamp(start.x, area.x, Math.max(area.x, area.x + area.width - start.width))
    start.y = clamp(start.y, area.y, Math.max(area.y, area.y + area.height - start.height))
  }
  finishPetWalk()
}

function openPet() {
  if (pet && !pet.isDestroyed()) { pet.show(); return }
  const area = screen.getPrimaryDisplay().workArea
  const width = Math.min(110, area.width)
  const height = Math.min(128, area.height)
  petLayout = { expanded: false, figure: { x: 0, y: 0, width, height } }
  pet = makeWindow({
    title: '桌宠', width, height,
    x: Math.max(area.x, area.x + area.width - width - 24),
    y: Math.max(area.y, area.y + area.height - height - 24),
    alwaysOnTop: true, frame: false,
    transparent: true, backgroundColor: '#00000000', hasShadow: false,
    resizable: false, fullscreenable: false, maximizable: false,
  })
  pet.webContents.on('did-create-window', registerPetPanel)
  pet.webContents.on('did-start-navigation', ({ isMainFrame, isSameDocument }) => {
    if (isMainFrame && !isSameDocument) {
      finishPetWalk(false)
      destroyPetPanel()
    }
  })
  pet.on('move', () => {
    if (petWalk) return
    clearTimeout(petMoveTimer)
    // Let the native drag finish before repositioning the bubble or panel.
    petMoveTimer = setTimeout(() => arrangePet(petLayout.expanded), 180)
  })
  pet.on('closed', () => {
    clearTimeout(petMoveTimer)
    finishPetWalk(false)
    pet = undefined
    destroyPetPanel()
  })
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
    if (!fromWindow(event, pet) || typeof expanded !== 'boolean') return
    if (petWalk) {
      if (expanded) returnFromWalk()
      return
    }
    arrangePet(expanded)
  })
  ipcMain.on('pet:start-walk', event => { if (fromWindow(event, pet)) startPetWalk() })
  ipcMain.on('pet:return-from-walk', (event, immediately) => {
    if (!fromWindow(event, pet)) return
    if (immediately === true) finishPetWalk()
    else returnFromWalk()
  })
  ipcMain.on('pet:show-panel', (event, revision) => {
    if (fromWindow(event, pet) && petPanel && petLayout.expanded && petLayout.panelRevision === revision && !petPanel.isVisible()) {
      petPanel.show()
    }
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
  screen.on('display-removed', (_event, display) => finishWalkAfterDisplayChange(display))
  screen.on('display-metrics-changed', (_event, display, changes) => {
    if (changes.includes('bounds') || changes.includes('workArea')) finishWalkAfterDisplayChange(display)
  })
  openPet()
  app.on('activate', openPet)
}).catch(error => { dialog.showErrorBox('桌面伙伴启动失败', error.message); app.quit() })

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit() })
