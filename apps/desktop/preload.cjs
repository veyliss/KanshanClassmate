const { contextBridge, ipcRenderer } = require('electron')

contextBridge.exposeInMainWorld('kanshanDesktop', {
  expandPet: expanded => ipcRenderer.send('pet:expand', expanded === true),
  openWorkspace: () => ipcRenderer.send('pet:workspace', 'workspace'),
  openQuestion: () => ipcRenderer.send('pet:workspace', 'learn'),
  closePet: () => ipcRenderer.send('pet:close'),
  onQuestionRequested: callback => {
    const handler = () => callback()
    ipcRenderer.on('workspace:question', handler)
    return () => ipcRenderer.removeListener('workspace:question', handler)
  },
})
