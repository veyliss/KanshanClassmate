const form = document.querySelector('form')
const address = document.querySelector('#address')
const status = document.querySelector('#status')
const button = form.querySelector('button')
const initial = new URLSearchParams(location.search)

address.value = initial.get('address') || ''
status.textContent = initial.get('error') || ''
window.workspaceConnection.onError(message => { status.textContent = message })

form.addEventListener('submit', async event => {
  event.preventDefault()
  button.disabled = true
  status.textContent = '正在连接…'
  try {
    status.textContent = await window.workspaceConnection.connect(address.value) || ''
  } catch {
    status.textContent = '连接失败，请重试。'
  } finally {
    button.disabled = false
  }
})
