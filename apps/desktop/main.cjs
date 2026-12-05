const path = require('node:path')
const fs = require('node:fs')
const { app, BrowserWindow, dialog, ipcMain, Menu, nativeImage, net, screen, session, shell, Tray } = require('electron')
const { fitPetIntoWorkArea, planWalk, planReturn, walkPosition } = require('./pet-walk.cjs')
const { normalizeWorkspaceOrigin, readWorkspaceOrigin, saveWorkspaceOrigin } = require('./workspace-config.cjs')

const isWindows = process.platform === 'win32'
if (isWindows && !app.requestSingleInstanceLock()) {
  app.quit()
  return
}

let origin
let connectionWindow
let checkingConnection = false
let quitting = false
let pet
let petHidden = false
let petPanel
let petLayout
let panelRevision = 0
let panelOffset
let panelInteractive = false
let petMoveTimer
let petDrag
let petWalk
let tray
let savedPetPosition
let workspace
let workspaceLearningReady = false
let workspaceQuestionPending = false
const learningRequests = []
let companionState = 'idle'
const companionStates = new Set(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])
const petPanelName = 'kanshan-pet-panel'
const petCalloutName = 'kanshan-pet-callout'
const petSize = 110
const petPanelSize = { width: 336, height: 368 }
const walkFrameTime = 1000 / 60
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
          parent: window, show: false, ...petPanelSize, skipTaskbar: true, alwaysOnTop: true,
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
    if (quitting || window.isDestroyed() || (window === pet && petHidden)) return
    if (window === pet && isWindows) window.showInactive()
    else window.show()
  } catch {
    if (window.isDestroyed()) return
    window.close()
    showConnectionSettings('学习空间打开失败，请检查网络或修改地址后重试。')
  }
}

function workspaceConfigFile() {
  return path.join(app.getPath('userData'), 'workspace.json')
}

function showConnectionSettings(error = '') {
  if (quitting) return
  if (connectionWindow && !connectionWindow.isDestroyed()) {
    if (error) connectionWindow.webContents.send('connection:error', error)
    if (!connectionWindow.webContents.isLoading()) connectionWindow.show()
    return
  }
  const window = new BrowserWindow({
    title: '学习空间地址', width: 480, height: 300, useContentSize: true, show: false, resizable: false,
    backgroundColor: '#f7f6eb', autoHideMenuBar: true,
    webPreferences: { ...webPreferences, preload: path.join(__dirname, 'connection', 'preload.cjs') },
  })
  connectionWindow = window
  window.webContents.on('will-frame-navigate', event => event.preventDefault())
  window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }))
  window.once('ready-to-show', () => window.show())
  window.on('closed', () => { connectionWindow = undefined })
  void window.loadFile(path.join(__dirname, 'connection', 'index.html'), {
    query: { address: origin || '', error },
  }).catch(() => {
    if (window.isDestroyed()) return
    window.close()
    dialog.showErrorBox('学习空间设置打开失败', '请重新安装看山同学后重试。')
  })
}

async function connectWorkspace(event, value) {
  const window = connectionWindow
  if (!window || window.isDestroyed() || event.sender !== window.webContents ||
      !event.senderFrame || event.senderFrame !== window.webContents.mainFrame) return '请从学习空间设置重新连接。'
  if (checkingConnection) return '正在检查地址，请稍后重试。'

  let nextOrigin
  try { nextOrigin = normalizeWorkspaceOrigin(value) } catch (error) { return error.message }
  checkingConnection = true
  try {
    try {
      const response = await net.fetch(nextOrigin + '/api/v1/health', {
        credentials: 'omit', redirect: 'error', signal: AbortSignal.timeout(5000),
      })
      if (!response.ok || (await response.json())?.status !== 'ok') return '学习服务暂不可用，请确认地址后重试。'
    } catch {
      return '无法连接学习服务，请检查地址和网络后重试。'
    }
    if (quitting || window.isDestroyed()) return
    try { saveWorkspaceOrigin(workspaceConfigFile(), nextOrigin) } catch {
      return '无法保存学习空间地址，请检查本机存储后重试。'
    }
    if (nextOrigin !== origin) {
      if (pet && !pet.isDestroyed()) pet.destroy()
      if (workspace && !workspace.isDestroyed()) workspace.destroy()
      origin = nextOrigin
    }
    window.close()
    openDesktop()
  } finally {
    checkingConnection = false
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
  const { width: panelWidth, height: panelHeight } = petPanelSize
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
  const height = Math.min(targetHeight, bottom - top)
  // Slide a side panel along the screen edge so it keeps its height near either corner.
  const preferredY = expanded ? (alignBottom ? endAbove - height : startBelow) : figure.y + 18
  const y = clamp(preferredY, top, bottom - height)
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
  if (quitting || !pet || pet.isDestroyed() || !pet.webContents || pet.webContents.isDestroyed()) return
  let figure = figureOnScreen()
  const area = screen.getDisplayMatching(figure).workArea
  const detachedCallout = petLayout.detachedCallout
  if (detachedCallout) {
    const size = Math.min(petSize, area.width, area.height)
    figure = { ...figure, width: size, height: size }
  }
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
      if (returnFocus && !petHidden) pet.focus()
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
    if (quitting || pet !== window || !petLayout.expanded || pet.isFocused() || petPanel?.isFocused()) return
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

function finishPetWalk(notify = true, returnToStart = true) {
  if (!petWalk) return
  const { start, timer, window } = petWalk
  clearInterval(timer)
  if (returnToStart && !window.isDestroyed()) movePetFigure(start)
  petWalk = undefined
  if (notify && !window.isDestroyed()) {
    if (returnToStart) arrangePet(false)
    window.webContents.send('pet:walking', 'stopped')
  }
}

function movePetFigure(point) {
  const current = figureOnScreen()
  if (current.x === point.x && current.y === point.y) return
  pet.setPosition(point.x - petLayout.figure.x, point.y - petLayout.figure.y)
  followPetPanel()
}

function beginPetDrag(x, y) {
  if ((petWalk && petWalk.range !== 'roam') || !Number.isFinite(x) || !Number.isFinite(y)) return
  clearTimeout(petMoveTimer)
  petMoveTimer = undefined
  const { width, height } = petLayout.figure
  petDrag = {
    offsetX: Math.round(clamp(x, 0, 1) * width),
    offsetY: Math.round(clamp(y, 0, 1) * height),
    moved: false,
    needsLayout: false,
  }
}

function movePetDrag(x, y, dropping = false) {
  const drag = petDrag
  if (!drag || !Number.isFinite(x) || !Number.isFinite(y)) return
  // The drag takes over at the current point, without snapping back to the start of the walk.
  if (petWalk) finishPetWalk(true, false)
  const pointer = { x: Math.round(x), y: Math.round(y) }
  const position = { x: pointer.x - drag.offsetX, y: pointer.y - drag.offsetY }
  drag.moved = true
  if (dropping) {
    const { workArea } = screen.getDisplayNearestPoint(pointer)
    movePetFigure(fitPetIntoWorkArea({ ...petLayout.figure, ...position }, workArea))
  } else {
    movePetFigure(position)
  }
}

function endPetDrag() {
  const drag = petDrag
  petDrag = undefined
  if (!drag || (!drag.moved && !drag.needsLayout)) return
  arrangePet(petLayout.expanded, true)
  savePetPosition()
}

function stepPetWalk(walk, now = performance.now()) {
  // Limit catch-up to two frames so a stalled main thread does not skip across the screen.
  walk.elapsed += Math.min(now - walk.lastFrameAt, 2 * walkFrameTime)
  walk.lastFrameAt = now
  const position = walkPosition(walk.legs, walk.elapsed, walk.travelled)
  if (position.done) {
    finishPetWalk()
    return
  }
  movePetFigure(position)
  walk.frame = position
  walk.window.webContents.send('pet:walk-frame', {
    travelled: position.travelled / walk.start.width,
    facing: position.facing,
    effort: position.effort,
    look: position.look,
  })
  if (walk.phase !== position.phase) {
    walk.phase = position.phase
    walk.window.webContents.send('pet:walking', walk.phase)
  }
}

function startPetWalk(automatic, range) {
  if (quitting || petHidden || petWalk || petDrag || (automatic && (petLayout.expanded || petMoveTimer))) return
  clearTimeout(petMoveTimer)
  petMoveTimer = undefined
  arrangePet(false, true)
  const figure = figureOnScreen()
  const display = screen.getDisplayMatching(figure)
  const start = fitPetIntoWorkArea(figure, display.workArea)
  const legs = planWalk(start, display.workArea, range)
  const now = performance.now()
  const walk = {
    window: pet, start, displayID: display.id, range, legs, lastFrameAt: now, elapsed: 0, travelled: 0,
  }
  petWalk = walk
  stepPetWalk(walk, now)
  walk.timer = setInterval(() => stepPetWalk(walk), walkFrameTime)
}

function returnFromWalk() {
  const walk = petWalk
  if (!walk || walk.phase === 'returning') return
  walk.legs = planReturn(figureOnScreen(), walk.start, walk.frame)
  const now = performance.now()
  walk.lastFrameAt = now
  walk.elapsed = 0
  walk.travelled = walk.frame.travelled
  stepPetWalk(walk, now)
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

function petPositionFile() {
  return path.join(app.getPath('userData'), 'pet-position.json')
}

function readPetPosition() {
  try {
    const position = JSON.parse(fs.readFileSync(petPositionFile(), 'utf8'))
    if (Number.isInteger(position?.x) && Number.isInteger(position.y) && Number.isInteger(position.displayID)) return position
  } catch { /* A new installation can use the default position. */ }
}

function savePetPosition() {
  const figure = figureOnScreen()
  const position = { x: figure.x, y: figure.y, displayID: screen.getDisplayMatching(figure).id }
  if (position.x === savedPetPosition?.x && position.y === savedPetPosition.y && position.displayID === savedPetPosition.displayID) return
  try {
    const file = petPositionFile()
    fs.writeFileSync(file + '.tmp', JSON.stringify(position))
    fs.renameSync(file + '.tmp', file)
    savedPetPosition = position
  } catch { /* An unavailable file does not prevent moving or hiding the pet. */ }
}

function fitAfterDisplayChange(display) {
  if (quitting || !pet || pet.isDestroyed()) return
  finishWalkAfterDisplayChange(display)
  if (petWalk) return
  if (petDrag) {
    petDrag.needsLayout = true
    return
  }
  arrangePet(petLayout.expanded, true)
  savePetPosition()
}

function updateTrayMenu() {
  if (!tray || quitting) return
  const shown = !!pet && !petHidden
  tray.setContextMenu(Menu.buildFromTemplate([
    { label: '打开学习空间', click: () => openWorkspace() },
    { label: '显示桌宠', enabled: !shown, click: openPet },
    { label: '隐藏桌宠', enabled: shown, click: hidePet },
    { label: '学习空间地址…', click: () => showConnectionSettings() },
    { type: 'separator' },
    { label: '退出', role: 'quit' },
  ]))
}

function createTray() {
  const imagePath = app.isPackaged ? path.join(process.resourcesPath, 'tray', 'idle-still.png')
    : path.join(__dirname, '../../assets/liu-kanshan/animations/idle-still.png')
  const icon = nativeImage.createFromPath(imagePath)
    .crop({ x: 68, y: 47, width: 195, height: 272 }).resize({ height: 18, quality: 'best' })
  tray = new Tray(icon)
  tray.setToolTip('看山同学桌宠')
  updateTrayMenu()
}

function hidePet() {
  if (!pet || pet.isDestroyed() || petHidden) return
  petHidden = true
  petDrag = undefined
  finishPetWalk()
  arrangePet(false, true)
  savePetPosition()
  petPanel?.hide()
  pet.hide()
  updateTrayMenu()
}

function openPet() {
  if (quitting) return
  if (!origin) return showConnectionSettings()
  if (pet && !pet.isDestroyed()) {
    if (petHidden) {
      petHidden = false
      arrangePet(false, true)
      if (!pet.webContents.isLoading()) pet.showInactive()
      updateTrayMenu()
    } else if (!pet.webContents.isLoading()) pet.show()
    return
  }
  petHidden = false
  const display = screen.getAllDisplays().find(candidate => candidate.id === savedPetPosition?.displayID) ?? screen.getPrimaryDisplay()
  const area = display.workArea
  const size = Math.min(petSize, area.width, area.height)
  const position = savedPetPosition ? fitPetIntoWorkArea({ ...savedPetPosition, width: size, height: size }, area) : {
    x: Math.max(area.x, area.x + area.width - size - 24),
    y: Math.max(area.y, area.y + area.height - size - 24),
  }
  petLayout = { expanded: false, figure: { x: 0, y: 0, width: size, height: size } }
  pet = makeWindow({
    title: '桌宠', width: size, height: size,
    x: position.x, y: position.y,
    skipTaskbar: isWindows,
    alwaysOnTop: true, acceptFirstMouse: true, frame: false,
    transparent: true, backgroundColor: '#00000000', hasShadow: false,
    resizable: false, fullscreenable: false, maximizable: false,
  })
  pet.webContents.on('did-create-window', registerPetPanel)
  pet.webContents.on('did-start-navigation', ({ isMainFrame, isSameDocument }) => {
    if (isMainFrame && !isSameDocument) {
      endPetDrag()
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
    if (petWalk || petDrag) return
    clearTimeout(petMoveTimer)
    // Coalesce position changes reported by the window manager.
    petMoveTimer = setTimeout(() => {
      petMoveTimer = undefined
      if (!petWalk && !petDrag) {
        arrangePet(petLayout.expanded, true)
        savePetPosition()
      }
    }, 180)
  })
  pet.on('blur', () => {
    endPetDrag()
    collapsePetOnBlur()
  })
  pet.on('closed', () => {
    clearTimeout(petMoveTimer)
    petMoveTimer = undefined
    petDrag = undefined
    finishPetWalk(false)
    pet = undefined
    destroyPetPanel()
    updateTrayMenu()
  })
  updateTrayMenu()
  void load(pet, origin + '/?view=pet')
}

function openDesktop() {
  openPet()
  if (isWindows && origin) openWorkspace()
}

function openWorkspace(question = false) {
  if (quitting) return
  if (!origin) return showConnectionSettings()
  if (workspace && !workspace.isDestroyed()) {
    if (workspace.isMinimized()) workspace.restore()
    if (workspace.isVisible()) workspace.focus()
    else if (!workspace.webContents.isLoading()) workspace.show()
    if (question) {
      workspaceQuestionPending = true
      deliverLearningRequests()
    }
    return
  }
  workspace = makeWindow({
    title: '看山同学', width: 1040, height: 760, minWidth: 340, minHeight: 420,
    backgroundColor: '#f7f6eb',
  })
  workspace.webContents.on('did-start-navigation', ({ isMainFrame, isSameDocument }) => {
    if (isMainFrame && !isSameDocument) workspaceLearningReady = false
  })
  workspace.on('closed', () => {
    workspace = undefined
    workspaceLearningReady = false
    workspaceQuestionPending = false
    learningRequests.length = 0
    setCompanionState('idle')
  })
  void load(workspace, origin + (question ? '/?tab=learn' : '/'))
}

function deliverLearningRequests() {
  if (!workspaceLearningReady || !workspace || workspace.isDestroyed()) return
  if (workspaceQuestionPending) {
    workspaceQuestionPending = false
    workspace.webContents.send('workspace:question')
  }
  for (const request of learningRequests.splice(0)) workspace.webContents.send('workspace:learning', request)
}

function validLearningRequest(request) {
  const identifier = value => typeof value === 'string' && value.length > 0 && value.length <= 200
  if (!request || !identifier(request.userID)) return false
  if (request.kind === 'draft') return typeof request.text === 'string' && request.text.trim().length > 0 && request.text.length <= 8000
  return request.kind === 'review' && identifier(request.goalID) && identifier(request.stepID) && identifier(request.reviewID)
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

const ready = app.whenReady().then(() => {
  let connectionError
  try {
    origin = readWorkspaceOrigin(workspaceConfigFile(), {
      override: process.env.DESKTOP_WEB_URL,
      fallback: app.isPackaged ? require('./package.json').defaultWebURL : 'http://127.0.0.1:5173',
    })
  } catch (error) {
    connectionError = error.message
  }
  savedPetPosition = readPetPosition()
  session.defaultSession.setPermissionRequestHandler((_contents, _permission, respond) => respond(false))
  session.defaultSession.setPermissionCheckHandler(() => false)
  ipcMain.handle('connection:connect', connectWorkspace)
  ipcMain.on('pet:expand', (event, expanded) => {
    if (!fromWindow(event, pet) || typeof expanded !== 'boolean' || (petHidden && expanded)) return
    if (petWalk) {
      if (expanded) returnFromWalk()
      return
    }
    arrangePet(expanded)
  })
  ipcMain.on('pet:drag', (event, request) => {
    if (!fromWindow(event, pet) || petHidden || quitting) return
    if (request?.phase === 'start') beginPetDrag(request.x, request.y)
    else if (request?.phase === 'move') movePetDrag(request.x, request.y)
    else if (request?.phase === 'end') {
      movePetDrag(request.x, request.y, true)
      endPetDrag()
    } else if (request?.phase === 'cancel') endPetDrag()
  })
  ipcMain.on('pet:start-walk', (event, automatic, range) => {
    if (fromWindow(event, pet)) startPetWalk(automatic === true, range === 'roam' ? 'roam' : 'near')
  })
  ipcMain.on('pet:return-from-walk', (event, immediately) => {
    if (!fromWindow(event, pet)) return
    if (immediately === true) finishPetWalk()
    else returnFromWalk()
  })
  ipcMain.on('pet:show-panel', (event, revision) => {
    if (!fromWindow(event, pet) || petHidden || !petPanel || typeof revision !== 'number' || petLayout.panelRevision !== revision) return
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
  ipcMain.on('pet:learning', (event, request) => {
    if (!fromWindow(event, pet) || !validLearningRequest(request)) return
    learningRequests.push(request)
    openWorkspace(false)
    deliverLearningRequests()
  })
  ipcMain.on('workspace:learning-ready', event => {
    if (!fromWindow(event, workspace)) return
    workspaceLearningReady = true
    deliverLearningRequests()
  })
  ipcMain.on('pet:close', event => { if (fromWindow(event, pet)) pet.close() })
  ipcMain.on('pet:hide', event => { if (fromWindow(event, pet)) hidePet() })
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
  screen.on('display-removed', (_event, display) => fitAfterDisplayChange(display))
  screen.on('display-metrics-changed', (_event, display, changes) => {
    if (changes.includes('bounds') || changes.includes('workArea')) fitAfterDisplayChange(display)
  })
  createTray()
  if (connectionError) showConnectionSettings(connectionError)
  else openDesktop()
  app.on('activate', (_event, hasVisibleWindows) => {
    if (!petHidden || !hasVisibleWindows) openPet()
  })
}).catch(error => { dialog.showErrorBox('桌面伙伴启动失败', error.message); app.quit() })

if (isWindows) {
  app.on('second-instance', () => { void ready.then(() => openWorkspace()) })
}

app.on('before-quit', () => {
  quitting = true
  clearTimeout(petMoveTimer)
  if (pet && !pet.isDestroyed() && !petWalk) savePetPosition()
  finishPetWalk(false)
  destroyPetPanel()
})

app.on('window-all-closed', () => { if (!tray && process.platform !== 'darwin') app.quit() })
