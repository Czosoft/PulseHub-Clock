(() => {
  'use strict'
  const overview = document.querySelector('#overview')
  const main = document.querySelector('main')
  if (!overview || !main || new URLSearchParams(location.search).get('demo') === '1') return
  const panel = document.createElement('section')
  panel.id = 'pulse-clock'
  panel.hidden = true
  overview.after(panel)
  const make = (tag, text, cls) => {
    const el = document.createElement(tag)
    if (cls) el.className = cls
    el.textContent = text
    return el
  }
  const fmt = timestamp => new Date(timestamp * 1000).toLocaleTimeString('zh-CN',{hour12:false})
  function render(rows) {
    const expanded = new Set([...panel.querySelectorAll('details[open]')].map(el => el.dataset.ip))
    panel.replaceChildren()
    const heading = make('h2','授时设备')
    heading.append(make('span',' '+rows.length))
    panel.append(heading)
    for (const r of rows) {
      const info = make('details','')
      info.dataset.ip = r.IP
      info.open = expanded.has(r.IP)
      const row = make('summary','')
      const title = make('strong',r.Name)
      title.append(make('small',[r.Region,r.IP].filter(Boolean).join(' · ')))
      const state = !r.At?'pending':r.State==='正常'?'ok':r.State==='未响应'?'down':'warn'
      const ntp = r.NTP?'Stratum '+r.Stratum+' · LI '+r.Leap:'NTP —'
      row.append(title,make('b',r.State,'phc-state '+state),make('span',ntp),make('span',r.ST?'位置已响应':'位置无数据'),make('time',r.At?fmt(r.At):'等待采样'))
      info.append(row)
      const box = make('div','','phc-details')
      const values = [['位置接口 · UDP 9999',r.ST?'已响应':'无有效回包'],['NTP · UDP 123',r.NTP?'已响应':'无有效回包']]
      if (r.Position) values.push(['经度',r.Position.Longitude.toFixed(7)+'°'],['纬度',r.Position.Latitude.toFixed(7)+'°'],['高度',r.Position.AltitudeM.toFixed(2)+' m'])
      values.push(['卫星锁定 / PPS / PTP','未测量'])
      for (const [label,v] of values) {
        const field = make('div','')
        field.append(make('small',label),make('span',v))
        box.append(field)
      }
      info.append(box)
      panel.append(info)
    }
  }
  let pending = false
  async function update() {
    const key = sessionStorage.getItem('pulse')
    panel.hidden = main.hidden || overview.hidden || !key
    if (panel.hidden || pending || document.hidden) return
    pending = true
    try {
      const resp = await fetch('/_clock/status',{headers:{Authorization:'Bearer '+key},cache:'no-store',signal:AbortSignal.timeout(10000)})
      if (resp.status === 401) {panel.hidden=true;panel.replaceChildren();return}
      if (!resp.ok) throw Error()
      const rows = await resp.json()
      if (sessionStorage.getItem('pulse') === key) render(rows)
    } catch {panel.replaceChildren(make('h2','授时设备'),make('p','暂时无法获取授时状态，请稍后刷新。'))}
    finally {pending=false}
  }
  const watcher = new MutationObserver(update)
  for (const el of [main,overview]) watcher.observe(el,{attributes:true,attributeFilter:['hidden']})
  document.addEventListener('visibilitychange',update)
  document.querySelector('#refresh')?.addEventListener('click', update)
  setInterval(update, 15000)
  update()
})()
