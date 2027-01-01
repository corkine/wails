(() => {
  if (window.__wailsViews) return
  window.__wailsViews = true
  const key = sessionStorage.getItem('wails.view') || 'main'
  const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2,'0')).join('')
  const pending = new Map()
  let socket, lease, stopped = false
  const fetchHTTP = window.fetch.bind(window)
  window.fetch = async (input, options) => {
    const url = new URL(input instanceof Request ? input.url : input, location.href)
    if (url.origin !== location.origin || url.pathname !== '/wails/runtime') return fetchHTTP(input,options)
    for (let i=0; i<200 && !lease && !stopped; i++) await new Promise(resolve => setTimeout(resolve,50))
    if (!lease || stopped) throw Error('Window connection unavailable')
    const headers = new Headers(options?.headers || input.headers)
    headers.set('x-wails-client-id',id)
    headers.set('x-wails-lease',lease)
    return fetchHTTP(input,{...options,headers})
  }
  function end(text) {
    stopped = true
    lease = null
    if (document.body) document.body.inert = true
    const dialog = document.createElement('dialog')
    dialog.textContent = text
    document.documentElement.append(dialog)
    dialog.showModal()
  }
  function openView(message) {
    const {key,url} = message
    if (pending.has(key)) return
    const target = new URL(url || '/',location.origin)
    if (target.origin !== location.origin) return
    const open = () => {
      const tab = window.open('about:blank','_blank')
      if (!tab) return false
      tab.sessionStorage.setItem('wails.view',key)
      tab.opener = null
      tab.location.replace(target.href)
      return true
    }
    const bar = document.createElement('div')
    pending.set(key,bar)
    if (open()) return
    const retry = document.createElement('button')
    const cancel = document.createElement('button')
    retry.textContent = 'Open window ' + target.pathname
    retry.onclick = () => { if (open()) bar.remove() }
    cancel.textContent = 'Cancel'
    cancel.onclick = () => socket.send(JSON.stringify({kind:'cancel',key}))
    bar.append(retry,cancel)
    let tray = document.getElementById('wails-pending')
    if (!tray) {
      tray = document.createElement('aside')
      tray.id = 'wails-pending'
      tray.style.cssText = 'position:fixed;top:0;right:0;z-index:2147483647;background:white'
      ;(document.body || document.documentElement).append(tray)
    }
    tray.append(bar)
  }
  function connect() {
    const url = new URL('/wails/events',location.href)
    url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
    url.search = new URLSearchParams({clientId:id,view:key})
    socket = new WebSocket(url)
    socket.onmessage = ({data}) => {
      const m = JSON.parse(data)
      switch(m.kind) {
        case 'ready': lease=m.token; break
        case 'open': openView(m); break
        case 'expired': pending.get(m.key)?.remove(); pending.delete(m.key); break
        case 'focus': window.focus(); break
        case 'close': window.close(); end('Window closed'); break
        default: window._wails?.dispatchWailsEvent?.(m)
      }
    }
    socket.onclose = e => {
      lease=null
      if (e.code===4009) end('Window unavailable or already open. Return to the original tab or reload.')
      if (!stopped) setTimeout(connect,1000)
    }
  }
  window.addEventListener('pagehide',()=>{stopped=true;socket.close()})
  window.addEventListener('pageshow',e=>{if(e.persisted)location.reload()})
  connect()
})()
