const { contextBridge, ipcRenderer } = require('electron')

if (process.isMainFrame) {
  document.addEventListener('click', event => {
    if (!event.isTrusted || event.defaultPrevented || event.button !== 0 || !(event.target instanceof Element)) return
    const link = event.target.closest('a[data-learning-source]')
    const href = link?.getAttribute('href')
    if (!href) return
    event.preventDefault()
    ipcRenderer.send('workspace:open-source', href)
  })
}

contextBridge.exposeInMainWorld('kanshanDesktop', {
  expandPet: expanded => ipcRenderer.send('pet:expand', expanded === true),
  dragPet: request => ipcRenderer.send('pet:drag', request),
  detachedPetCallout: process.platform !== 'win32',
  showPetPanel: revision => ipcRenderer.send('pet:show-panel', revision),
  startPetWalk: (automatic, range) => ipcRenderer.send('pet:start-walk', automatic === true, range),
  returnFromWalk: immediately => ipcRenderer.send('pet:return-from-walk', immediately === true),
  onPetWalkingChanged: callback => {
    const handler = (_event, walking) => callback(walking)
    ipcRenderer.on('pet:walking', handler)
    return () => ipcRenderer.removeListener('pet:walking', handler)
  },
  onPetWalkFrame: callback => {
    const handler = (_event, pose) => callback(pose)
    ipcRenderer.on('pet:walk-frame', handler)
    return () => ipcRenderer.removeListener('pet:walk-frame', handler)
  },
  onPetLayoutChanged: callback => {
    const handler = (_event, layout) => callback(layout)
    ipcRenderer.on('pet:layout', handler)
    return () => ipcRenderer.removeListener('pet:layout', handler)
  },
  openWorkspace: () => ipcRenderer.send('pet:workspace', 'workspace'),
  openQuestion: () => ipcRenderer.send('pet:workspace', 'learn'),
  openLearning: request => ipcRenderer.send('pet:learning', request),
  onLearningRequested: callback => {
    const handler = (_event, request) => callback(request)
    ipcRenderer.on('workspace:learning', handler)
    ipcRenderer.send('workspace:learning-ready')
    return () => ipcRenderer.removeListener('workspace:learning', handler)
  },
  closePet: () => ipcRenderer.send('pet:close'),
  hidePet: () => ipcRenderer.send('pet:hide'),
  setCompanionState: state => ipcRenderer.send('workspace:companion-state', state),
  onCompanionStateChanged: callback => {
    const handler = (_event, state) => callback(state)
    ipcRenderer.on('pet:companion-state', handler)
    ipcRenderer.send('pet:request-companion-state')
    return () => ipcRenderer.removeListener('pet:companion-state', handler)
  },
  onQuestionRequested: callback => {
    const handler = () => callback()
    ipcRenderer.on('workspace:question', handler)
    return () => ipcRenderer.removeListener('workspace:question', handler)
  },
})
