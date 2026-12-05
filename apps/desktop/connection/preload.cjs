const { contextBridge, ipcRenderer } = require('electron')

contextBridge.exposeInMainWorld('workspaceConnection', {
  connect: address => ipcRenderer.invoke('connection:connect', address),
  onError: callback => {
    ipcRenderer.on('connection:error', (_event, message) => callback(message))
  },
})
