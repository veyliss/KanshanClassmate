const { normalizeWorkspaceOrigin } = require('./workspace-config.cjs')

const trayIcon = '../../assets/liu-kanshan/animations/idle-still.png'
const defaultWebURL = process.env.DESKTOP_DEFAULT_WEB_URL?.trim()

module.exports = {
  appId: 'app.kanshan.classmate',
  productName: '看山同学',
  directories: { output: 'dist' },
  files: ['main.cjs', 'preload.cjs', 'pet-walk.cjs', 'workspace-config.cjs', 'connection/**/*'],
  extraResources: [{ from: trayIcon, to: 'tray/idle-still.png' }],
  extraMetadata: defaultWebURL ? { defaultWebURL: normalizeWorkspaceOrigin(defaultWebURL) } : undefined,
  mac: {
    target: 'dmg',
    icon: 'build/icon.png',
    artifactName: 'KanshanClassmate-${version}-macos-${arch}.${ext}',
    identity: '-',
    hardenedRuntime: false,
    notarize: false,
  },
  win: {
    target: 'nsis',
    icon: 'build/icon.png',
    executableName: 'KanshanClassmate',
    artifactName: 'KanshanClassmate-${version}-windows-${arch}.${ext}',
  },
}
