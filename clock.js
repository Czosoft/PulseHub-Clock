(() => {
  'use strict'
  const standalone=location.pathname==='/plugins/clock/'
  if(!standalone&&(!document.currentScript?.isConnected||document.querySelector('#pulse-clock')))return
  if(standalone&&!sessionStorage.getItem('pulse')){location.replace('/');return}
  const overview=document.querySelector('#overview'), main=document.querySelector('main')
  if (!overview || !main || new URLSearchParams(location.search).get('demo')==='1') return
  const el=(tag,text='',cls='')=>{
    const node=document.createElement(tag)
    node.textContent=text
    if(cls) node.className=cls
    return node
  }
  const panel=el('section','','phc')
  panel.id='pulse-clock'
  panel.hidden=true
  overview.after(panel)
  const heading=el('h2','授时设备'), count=el('span'), error=el('p','','phc-error')
  heading.append(count)
  error.hidden=true
  const head=el('div','','phc-grid phc-head')
  for(const name of ['设备 / 服务','状态','NTP','PTP','位置接口','近 24 小时','最近查询']) head.append(el('span',name))
  panel.append(heading,error,head)
  const devices=new Map()
  const fmt=ms=>new Date(ms).toLocaleTimeString('zh-CN',{hour12:false})
  const label={ok:'正常',warn:'告警',down:'未响应','':'无数据'}
  function guides(r,kind,body){
    const add=(title,how,cmd)=>{
      body.append(el('b',title),el('p',how),el('pre',cmd))
    }
    if(kind===1){
      add('Linux · chrony','在 chrony 配置中加入下行，重载服务后用 chronyc sources -v 检查选源。','server '+r.IP+' iburst')
      add('Windows · 独立主机','在管理员命令提示符中执行，将此设备设为手动时间源。域成员请遵循域时间策略。','w32tm /config /manualpeerlist:"'+r.IP+',0x8" /syncfromflags:manual /update\nw32tm /resync /rediscover')
      add('Windows · 检查时间偏差','在命令提示符中执行，采样 5 次，不更改系统时间源。','w32tm /stripchart /computer:'+r.IP+' /samples:5 /dataonly')
    }else{
      add('Linux · linuxptp','适用于 UDPv4 组播和 E2E。将 eth0 换成接收组播的网卡，保存下列配置为 ptp-client.conf。','[global]\nclientOnly 1\nnetwork_transport UDPv4\ndelay_mechanism E2E\ndomainNumber '+r.Domain+'\n\n[eth0]')
      add('启动客户端','硬件时间戳模式会校准网卡时钟。先确认该接口没有其他授时进程。','sudo ptp4l -f ptp-client.conf -m')
      body.append(el('p','同域有多个主时钟时，核对客户端选中的 Grandmaster ID。'))
    }
  }
  function live(r,body){
    const p=r.PTP, a=p.Announce, s=p.Sync
    const fields=el('div','','phc-fields')
    const field=(key,value)=>{
      const cell=el('div')
      cell.append(el('small',key),el('span',value))
      fields.append(cell)
    }
    field('PTPv2 · 域 '+r.Domain,p.State)
    field('同步方式',s.At?(s.TwoStep?'双步':'单步'):'—')
    field('双步配对 · 近 60 秒',s.TwoStep&&p.Expected?p.Paired+' / '+p.Expected+' · '+(p.Paired/p.Expected*100).toFixed(1)+'%':'—')
    field('Clock Class',a.At?a.Class:'—')
    field('Priority 1 / 2',a.At?a.Priority1+' / '+a.Priority2:'—')
    field('Grandmaster ID',a.At?a.Grandmaster:'—')
    const packets=el('div','','phc-packets')
    for(const [name,port,v] of [['Sync',319,s],['Follow_Up',320,p.Follow],['Announce',320,a]]){
      const row=el('div')
      row.append(el('b',name),el('span','UDP '+port),el('span',v.At?'序号 '+v.Sequence:'—'),el('span',v.At?v.Size+' B':'—'),el('time',v.At?fmt(v.At):'未收到'))
      packets.append(row)
    }
    const detail=el('div','','phc-meta')
    detail.append(el('span','NTP · UDP 123　'+(r.NTP?'Stratum '+r.Stratum+' · LI '+r.Leap:'无有效回包')),el('span','ST · UDP 9999　'+(r.ST?'位置已响应':'无有效回包')))
    if(r.Position)detail.append(el('span','经度 '+r.Position.Longitude.toFixed(7)+'°　纬度 '+r.Position.Latitude.toFixed(7)+'°　海拔 '+r.Position.AltitudeM.toFixed(2)+' m'))
    if(s.At)detail.append(el('span','组播 224.0.1.129　源端口标识 '+s.Source))
    const note=el('small','显示各类报文的最近接收时间。NTP 和位置按原采集周期更新。')
    if(p.State==='监听中断')note.textContent='请检查 clock-ptp 容器和 Hub 网卡。历史报文仅供参考。'
    if(p.State==='未检测到'||p.State==='未收到报文')note.textContent='请检查设备地址、PTP 域号和交换机组播转发。'
    body.replaceChildren(fields,packets,detail,note)
  }
  let generation=0
  function edit(device,body,apply){
    const form=el('form','','phc-edit'), fields=el('div','','phc-inputs')
    const message=el('span','','phc-message')
    message.setAttribute('role','status')
    const save=el('button','保存修改','primary'),restore=el('button','恢复配置文件值')
    restore.type='button'
    const inputs={}
    for(const [name,caption,example] of [['Name','设备名称','TIME-01'],['Service','所属服务','网络授时'],['Region','区域','华东']]){
      const label=el('label',caption)
      const field=el('input')
      field.name=name
      field.placeholder=example
      field.value=device[name]||''
      field.required=name==='Name'
      field.maxLength=120
      inputs[name]=field
      label.append(field)
      fields.append(label)
    }
    const actions=el('div','','phc-actions')
    actions.append(restore,message,save)
    form.append(fields,actions)
    body.append(form)
    form.oninput=()=>{message.textContent=''}
    async function submit(resetProfile){
      const values={}
      for(const [k,input] of Object.entries(inputs)){
        values[k]=input.value.trim()
        if(!resetProfile&&((k==='Name'&&!values[k])||new TextEncoder().encode(values[k]).length>120)){
          message.textContent=values[k]?'每项最多 120 字节，约 40 个汉字':'请填写设备名称'
          input.focus()
          return
        }
      }
      const token=sessionStorage.getItem('pulse')
      if(!token){reset();return}
      const controls=[...form.elements]
      controls.forEach(c=>c.disabled=true)
      message.textContent='正在保存…'
      try{
        const resp=await fetch('/plugins/clock/api/devices/'+device.IP+'/'+device.Domain,{
          method:resetProfile?'DELETE':'PUT',
          headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},
          body:resetProfile?undefined:JSON.stringify(values),signal:AbortSignal.timeout(10000)
        })
        if(resp.status===401||sessionStorage.getItem('pulse')!==token){reset();return}
        if(!resp.ok){
          message.textContent=resp.status===400?'请检查输入内容':resp.status===404?'设备已变更，请刷新页面':'保存失败，请检查插件状态目录权限'
          return
        }
        const profile=await resp.json()
        generation++
        apply(profile)
        for(const [k,input] of Object.entries(inputs))input.value=profile[k]
        message.textContent=resetProfile?'已恢复配置文件值':'已保存'
      }catch{message.textContent='未确认保存结果，请刷新后核对'}
      finally{controls.forEach(c=>c.disabled=false)}
    }
    form.onsubmit=e=>{e.preventDefault();submit(false)}
    restore.onclick=()=>{if(confirm('恢复 clock.json 中的设备名称、所属服务和区域？'))submit(true)}
  }
  function create(r){
    const info=el('details'), row=el('summary','','phc-grid')
    const title=el('strong')
    function paintTitle(){
      title.replaceChildren(document.createTextNode(r.Name),el('small',[r.Service,r.Region,r.IP].filter(Boolean).join(' · ')))
    }
    const state=el('span'),ntp=el('span','','phc-ntp'),ptp=el('span','','phc-ptp'),pos=el('span','','phc-pos'),bar=el('span','','history'),time=el('time')
    for(let i=0;i<24;i++)bar.append(el('i'))
    row.append(title,state,ntp,ptp,pos,bar,time)
    const nav=el('div','','phc-nav'),body=el('div','','phc-body')
    const tabs=['实时报文','NTP 配置','PTP 配置','设备资料'].map((name,i)=>{
      const btn=el('button',name)
      btn.type='button'
      btn.onclick=()=>{if(i!==active)select(i)}
      nav.append(btn)
      return btn
    })
    let active=0
    function select(i){
      active=i
      tabs.forEach((b,j)=>b.setAttribute('aria-pressed',String(i===j)))
      body.replaceChildren()
      if(i===0)live(r,body)
      else if(i===3)edit(r,body,p=>{Object.assign(r,p);paintTitle()})
      else guides(r,i,body)
    }
    info.append(row,nav,body)
    info.ontoggle=()=>{if(info.open){select(active);update()}}
    panel.append(info)
    return {info,stream:()=>info.open&&active===0,paint(next){
      r=next
      paintTitle()
      state.className='badge '+(!r.At||r.State==='检测中'?'pending':r.State==='正常'?'ok':r.State==='未响应'?'down':'warn')
      state.textContent=r.State
      ntp.textContent=r.NTP?'Stratum '+r.Stratum+' · LI '+r.Leap:'NTP —'
      ptp.textContent=r.PTP.State==='正常'?'域 '+r.Domain+' · '+(r.PTP.Sync.TwoStep?'双步':'单步'):r.PTP.State
      pos.textContent=r.ST?'已响应':'无数据'
      time.textContent=r.At?fmt(r.At*1000):'等待采样'
      const texts=r.Hours.map((v,i)=>{
        const cell=bar.children[i]
        cell.className=v
        cell.title=fmt(r.Now-(24-i)*3600000).slice(0,5)+' 至 '+fmt(r.Now-(23-i)*3600000).slice(0,5)+' · '+label[v]
        return cell.title
      })
      bar.setAttribute('aria-label','近 24 小时，'+texts.join('，'))
      if(info.open&&active===0)live(r,body)
    }}
  }
  let pending=false,last=0
  const reset=()=>{for(const d of devices.values())d.info.remove();devices.clear();count.textContent='';panel.hidden=true}
  async function update(){
    const key=sessionStorage.getItem('pulse')
    if(!key){reset();return}
    panel.hidden=main.hidden||overview.hidden
    if(panel.hidden||pending||document.hidden)return
    const version=generation
    pending=true
    last=Date.now()
    try{
      const resp=await fetch('/plugins/clock/api/status',{headers:{Authorization:'Bearer '+key},cache:'no-store',signal:AbortSignal.timeout(10000)})
      if(resp.status===401){reset();if(standalone)location.replace('/');return}
      if(!resp.ok)throw Error()
      const rows=await resp.json()
      if(version!==generation)return
      if(sessionStorage.getItem('pulse')!==key){reset();return}
      error.hidden=true
      count.textContent=' '+rows.length
      for(const [id,d] of devices)if(!rows.some(r=>r.IP+'@'+r.Domain===id)){d.info.remove();devices.delete(id)}
      for(const r of rows){
        const id=r.IP+'@'+r.Domain
        if(!devices.has(id))devices.set(id,create(r))
        devices.get(id).paint(r)
      }
    }catch{error.textContent='暂时无法获取授时状态，已暂停更新。请检查连接或刷新。';error.hidden=false}
    finally{pending=false}
  }
  const watcher=new MutationObserver(update)
  for(const node of [main,overview])watcher.observe(node,{attributes:true,attributeFilter:['hidden']})
  document.addEventListener('visibilitychange',update)
  document.querySelector('#refresh')?.addEventListener('click',update)
  const timer=setInterval(()=>{if([...devices.values()].some(d=>d.stream())||Date.now()-last>=14500)update()},1000)
  if(!standalone)window.addEventListener('pulse-unmount-clock',()=>{
    clearInterval(timer)
    watcher.disconnect()
    document.removeEventListener('visibilitychange',update)
    document.querySelector('#refresh')?.removeEventListener('click',update)
    generation++
    panel.remove()
  },{once:true})
  update()
})()
