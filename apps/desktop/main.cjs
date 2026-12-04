const path = require('node:path')
const { app, BrowserWindow, dialog, ipcMain, screen, session, shell } = require('electron')
const { fitPetIntoWorkArea, leg, walkAlongEdge, walkPosition } = require('./pet-walk.cjs')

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
let panelOffset
let panelInteractive = false
let petMoveTimer
let petWalk
let workspace
let companionState = 'idle'
const companionStates = new Set(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])
const petPanelName = 'kanshan-pet-panel'
const petCalloutName = 'kanshan-pet-callout'
const webPreferences = {
  preload: path.join(__dirname, 'preload.cjs'),
  nodeIntegration: false,
  contextIsolation: true,
  sandbox: true,
}

function sourceURL(value) {
  if (typeof value !== 'string' || /[\u0000-\u0020\u007f\\]/.test(value)) return
  const authority = /^https:\/\/([^/?#]+)/i.exec(value)?.[1]
  if (!authority || /[:@]/.test(authority) || !URL.canParse(value)) return
  const url = new URL(value)
  const host = url.hostname.replace(/\.$/, '')
  const labels = host.split('.')
  const suffix = labels[labels.length - 1]
  if (host.length > 253 || labels.length < 2 || !/[a-z]/.test(suffix) ||
    /^(?:local|localhost|internal|test|invalid)$/.test(suffix) ||
    labels.some(label => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) return
  return url
}

function openExternalSource(window, url) {
  void shell.openExternal(url.href).catch(() => {
    if (!window.isDestroyed()) dialog.showErrorBox('原文打开失败', '请检查系统默认浏览器设置。')
  })
}

function makeWindow(options) {
  const window = new BrowserWindow({
    ...options,
    show: false,
    webPreferences,
  })
  const preventNavigation = event => {
    if (!URL.canParse(event.url) || new URL(event.url).origin !== origin) event.preventDefault()
  }
  window.webContents.on('will-frame-navigate', preventNavigation)
  window.webContents.on('will-redirect', preventNavigation)
  window.webContents.setWindowOpenHandler(({url, frameName}) => {
    if (window === pet && !petPanel && url === 'about:blank' && (frameName === petPanelName || frameName === petCalloutName)) {
      return {
        action: 'allow',
        overrideBrowserWindowOptions: {
          parent: window, show: false, width: 300, height: 312, skipTaskbar: true, alwaysOnTop: true,
          frame: false, transparent: true, backgroundColor: '#00000000', hasShadow: false,
          resizable: false, minimizable: false, maximizable: false, fullscreenable: false,
          webPreferences,
        },
      }
    }
    const source = sourceURL(url)
    const hostname = source?.hostname.replace(/\.$/, '')
    if (hostname === 'zhihu.com' || hostname?.endsWith('.zhihu.com')) openExternalSource(window, source)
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
    const width = Math.min(targetWidth, right - left)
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

function cover(first, second, padding = 0) {
  const x = Math.min(first.x, second.x) - padding
  const y = Math.min(first.y, second.y) - padding
  return {
    x, y,
    width: Math.max(first.x + first.width, second.x + second.width) - x + padding,
    height: Math.max(first.y + first.height, second.y + second.height) - y + padding,
  }
}

function relativeTo(rect, origin) {
  return { ...rect, x: rect.x - origin.x, y: rect.y - origin.y }
}

function figureOnScreen() {
  const { x, y } = pet.getBounds()
  const figure = petLayout.figure
  return { ...figure, x: x + figure.x, y: y + figure.y }
}

function followPetPanel() {
  if (!petPanel || !panelOffset) return
  const { x, y } = pet.getBounds()
  const bounds = petPanel.getBounds()
  if (bounds.x !== x + panelOffset.x || bounds.y !== y + panelOffset.y) {
    petPanel.setPosition(x + panelOffset.x, y + panelOffset.y)
  }
}

function arrangePet(expanded, fitToScreen = false) {
  let figure = figureOnScreen()
  const area = screen.getDisplayMatching(figure).workArea
  const detachedCallout = petLayout.detachedCallout
  if (detachedCallout) figure.height = Math.min(136, area.height)
  if (fitToScreen) figure = fitPetIntoWorkArea(figure, area)

  const compact = calloutBounds(figure, area, false)
  const panel = calloutBounds(figure, area, true)
  const { placement, alignBottom, callout } = expanded && (detachedCallout || !petPanel) ? panel : compact
  setBoundsIfChanged(pet, detachedCallout ? figure : cover(figure, callout))
  const bounds = pet.getBounds()
  let calloutOrigin = bounds

  if (petPanel) {
    // Both callout states fit in the same window; changing modes leaves both window frames in place.
    const panelBounds = detachedCallout ? cover(compact.callout, panel.callout, 5) : panel.callout
    setBoundsIfChanged(petPanel, panelBounds)
    const actualPanelBounds = petPanel.getBounds()
    panelOffset = relativeTo(actualPanelBounds, bounds)
    if (detachedCallout) calloutOrigin = actualPanelBounds
    if (!expanded && panelInteractive) {
      const returnFocus = petPanel.isFocused()
      panelInteractive = false
      if (detachedCallout) petPanel.setIgnoreMouseEvents(true)
      else petPanel.hide()
      if (returnFocus) pet.focus()
    }
  }

  petLayout = {
    expanded, placement, alignBottom, detachedCallout,
    figure: detachedCallout ? { ...figure, x: 0, y: 0 } : relativeTo(figure, bounds),
    callout: relativeTo(callout, calloutOrigin),
    width: bounds.width, height: bounds.height,
    panelRevision: petPanel && (expanded || detachedCallout) ? ++panelRevision : undefined,
  }
  pet.webContents.send('pet:layout', petLayout)
}

function collapsePetOnBlur() {
  const window = pet
  if (!window || !petLayout.expanded) return
  // Allow native focus to settle when the pointer moves between the pet and its panel.
  setImmediate(() => {
    if (pet !== window || !petLayout.expanded || pet.isFocused() || petPanel?.isFocused()) return
    arrangePet(false)
  })
}

function registerPetPanel(window, { frameName, url }) {
  if ((frameName !== petPanelName && frameName !== petCalloutName) || url !== 'about:blank') return
  petPanel = window
  petLayout.detachedCallout = frameName === petCalloutName
  if (petLayout.detachedCallout) window.setIgnoreMouseEvents(true)
  const denyNavigation = event => event.preventDefault()
  window.webContents.on('will-frame-navigate', denyNavigation)
  window.webContents.on('will-redirect', denyNavigation)
  window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }))
  window.on('blur', collapsePetOnBlur)
  window.on('closed', () => {
    if (petPanel !== window) return
    petPanel = undefined
    panelOffset = undefined
    panelInteractive = false
    if (pet && !pet.isDestroyed()) arrangePet(false)
  })
}

function destroyPetPanel() {
  const window = petPanel
  petPanel = undefined
  panelOffset = undefined
  panelInteractive = false
  if (window && !window.isDestroyed()) window.destroy()
}

function finishPetWalk(notify = true) {
  if (!petWalk) return
  const { start, timer, window } = petWalk
  clearInterval(timer)
  if (!window.isDestroyed()) movePetFigure(start)
  petWalk = undefined
  if (notify && !window.isDestroyed()) {
    arrangePet(false)
    window.webContents.send('pet:walking', 'stopped')
  }
}

function movePetFigure(point) {
  const current = figureOnScreen()
  if (current.x === point.x && current.y === point.y) return
  pet.setPosition(point.x - petLayout.figure.x, point.y - petLayout.figure.y)
  followPetPanel()
}

function setWalkPhase(walk, phase) {
  if (walk.phase === phase) return
  walk.phase = phase
  walk.window.webContents.send('pet:walking', phase)
}

function startPetWalk() {
  if (petWalk) return
  clearTimeout(petMoveTimer)
  arrangePet(false, true)
  const figure = figureOnScreen()
  const display = screen.getDisplayMatching(figure)
  const start = fitPetIntoWorkArea(figure, display.workArea)
  const walk = {
    window: pet, start, displayID: display.id, legs: walkAlongEdge(start, display.workArea), startedAt: performance.now(),
  }
  petWalk = walk
  setWalkPhase(walk, 'walking')
  walk.timer = setInterval(() => {
    const position = walkPosition(walk.legs, performance.now() - walk.startedAt)
    if (position.done) {
      finishPetWalk()
      return
    }
    movePetFigure(position)
    setWalkPhase(walk, position.phase)
  }, 32)
}

function returnFromWalk() {
  if (!petWalk || petWalk.phase === 'returning') return
  petWalk.legs = [leg(figureOnScreen(), petWalk.start, 'returning')]
  petWalk.startedAt = performance.now()
  setWalkPhase(petWalk, 'returning')
}

function finishWalkAfterDisplayChange(display) {
  if (petWalk?.displayID !== display.id) return
  const { start, window } = petWalk
  if (!window.isDestroyed()) {
    const area = screen.getDisplayMatching(figureOnScreen()).workArea
    petWalk.start = fitPetIntoWorkArea(start, area)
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
  pet.webContents.on('before-input-event', (event, input) => {
    if (petWalk && input.type === 'keyDown' && input.key === 'Escape') {
      event.preventDefault()
      returnFromWalk()
    }
  })
  pet.on('move', () => {
    followPetPanel()
    if (petWalk) return
    clearTimeout(petMoveTimer)
    // Let the native drag finish before repositioning the bubble or panel.
    petMoveTimer = setTimeout(() => {
      if (!petWalk) arrangePet(petLayout.expanded, true)
    }, 180)
  })
  pet.on('blur', collapsePetOnBlur)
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

function fromWindow(event, window, allowBlank = false) {
  const frame = event.senderFrame
  if (!window || window.isDestroyed() || !frame || event.sender !== window.webContents || frame !== window.webContents.mainFrame) return false
  if (allowBlank) return (!frame.url || frame.url === 'about:blank') && frame.origin === origin
  return URL.canParse(frame.url) && new URL(frame.url).origin === origin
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
    if (!fromWindow(event, pet) || !petPanel || typeof revision !== 'number' || petLayout.panelRevision !== revision) return
    if (petLayout.expanded && !panelInteractive) {
      panelInteractive = true
      if (petLayout.detachedCallout) petPanel.setIgnoreMouseEvents(false)
      if (petPanel.isVisible()) petPanel.focus()
      else petPanel.show()
    } else if (petLayout.detachedCallout && !petPanel.isVisible()) petPanel.showInactive()
  })
  ipcMain.on('pet:workspace', (event, mode) => {
    if (fromWindow(event, pet) && (mode === 'learn' || mode === 'workspace')) openWorkspace(mode === 'learn')
  })
  ipcMain.on('pet:close', event => { if (fromWindow(event, pet)) pet.close() })
  ipcMain.on('workspace:companion-state', (event, state) => {
    if (fromWindow(event, workspace) && companionStates.has(state)) setCompanionState(state)
  })
  ipcMain.on('workspace:open-source', (event, value) => {
    const window = fromWindow(event, workspace) ? workspace : fromWindow(event, pet) ? pet
      : panelInteractive && fromWindow(event, petPanel, true) ? petPanel : undefined
    if (!window) return
    const source = sourceURL(value)
    if (source) openExternalSource(window, source)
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
