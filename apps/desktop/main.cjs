const { app, BrowserWindow, dialog, session } = require('electron')

const webOrigin = 'http://127.0.0.1:5173'

async function openWorkspace() {
  const window = new BrowserWindow({
    title: '看山同学',
    width: 900,
    height: 660,
    minWidth: 340,
    minHeight: 420,
    backgroundColor: '#f7f6eb',
    webPreferences: {
      nodeIntegration: false,
      contextIsolation: true,
      sandbox: true,
    },
  })

  window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }))
  const keepWorkspaceOrigin = (event) => {
    if (!URL.canParse(event.url) || new URL(event.url).origin !== webOrigin) event.preventDefault()
  }
  window.webContents.on('will-frame-navigate', keepWorkspaceOrigin)
  window.webContents.on('will-redirect', keepWorkspaceOrigin)

  try {
    await window.loadURL(webOrigin)
  } catch (error) {
    if (window.isDestroyed()) return
    dialog.showErrorBox('学习空间打开失败', `请先运行 npm run dev:web，再打开桌面端。\n\n${error.message}`)
    window.close()
  }
}

app.whenReady().then(() => {
  session.defaultSession.setPermissionRequestHandler((_contents, _permission, respond) => respond(false))
  session.defaultSession.setPermissionCheckHandler(() => false)
  void openWorkspace()
  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) void openWorkspace()
  })
})

app.on('window-all-closed', () => {
  if (process.platform !== 'darwin') app.quit()
})
