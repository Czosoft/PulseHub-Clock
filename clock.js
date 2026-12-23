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
  function snippet(text,title){
    const box=el('div','','phc-snippet'),code=el('pre',text),copy=el('button','复制')
    copy.type='button'
    copy.setAttribute('aria-label','复制'+title)
    const status=el('span','','phc-copy-status')
    status.setAttribute('role','status')
    copy.onclick=async()=>{
      try{
        await navigator.clipboard.writeText(code.textContent)
        status.textContent='已复制'
      }catch{
        const range=document.createRange(),selection=window.getSelection()
        range.selectNodeContents(code)
        selection.removeAllRanges()
        selection.addRange(range)
        status.textContent='请手动复制选中的内容'
      }
      setTimeout(()=>{status.textContent=''},3000)
    }
    box.append(code,copy,status)
    return box
  }
  function manual(r,ntp,body,l2){
    const intro=el('p',ntp?
      '在需要校时的 AnduinOS、Ubuntu 或 Debian 客户端执行。目标时间源为 '+r.IP+'，使用 UDP 123。':
      '在接收 PTPv2 组播的 Linux 客户端执行。设备 '+r.IP+'，域号 '+r.Domain+'。使用 '+(l2?'L2 以太网':'UDP/IPv4')+' 组播和 E2E。')
    const steps=el('ol','','phc-steps')
    const step=(title,how,cmd)=>{
      const item=el('li')
      item.append(el('b',title),el('p',how))
      if(cmd)item.append(snippet(cmd,title))
      steps.append(item)
      return item
    }
    body.append(intro,steps)
    if(ntp){
      step('检查系统和时间服务','遇到 Unit chrony.service not found 时，先检查安装状态和服务名。有些系统使用 chronyd.service。若已有其他服务在校准系统时钟，先确认要使用哪一个。',
        "cat /etc/os-release\ndpkg -l chrony\ncommand -v chronyd\nsystemctl list-unit-files --type=service | grep -Ei 'chrony|ntp|timesync|phc2sys'")
      step('安装并启动 Chrony','已安装可跳过 apt 命令，安装前请核对软件包变更。若实际服务名为 chronyd，请将下方 systemctl 命令中的 chrony 换成 chronyd。',
        'sudo apt update && sudo apt install chrony &&\nsudo systemctl enable --now chrony &&\nsystemctl is-active chrony')
      step('找到已加载的时间源','检查是否已经配置 '+r.IP+'，避免重复添加。下面两种配置方式任选一种。',
        "grep -RE '^[[:space:]]*(sourcedir|server|pool|peer|include|confdir)[[:space:]]' /etc/chrony/chrony.conf /etc/chrony/sources.d /etc/chrony/conf.d 2>/dev/null")
      const sources=step('添加内网时间源','如果主配置已启用 sourcedir /etc/chrony/sources.d，可新建独立文件。下面的命令仅在该文件不存在时写入。',
        "sudo mkdir -p /etc/chrony/sources.d &&\nsudo sh -C -c 'echo \"server "+r.IP+" iburst\" > /etc/chrony/sources.d/pulsehub-"+r.IP+".sources' &&\nsudo chronyc reload sources")
      sources.append(el('p','如果没有启用该目录，用 sudo nano /etc/chrony/chrony.conf 添加下面一行，保存后执行 sudo systemctl restart chrony。修改主配置时，单独执行 reload sources 不会生效。'),
        snippet('server '+r.IP+' iburst','主配置中的时间源'))
      step('确认当前选中的服务器','等待几轮采样。只有 '+r.IP+' 前出现 ^* 才表示它已被选中。^+ 表示参与合并，^- 表示未参与，^? 表示暂不可用。Leap status 为 Normal 或有多个在线源，都不能单独确认选中了这台设备。',
        'chronyc -n sources -v\nchronyc tracking\nchronyc activity')
      step('排查选源和偏差','若列表里没有目标 IP，检查上面的配置路径和重载结果。若 Reach 一直为 0，检查 UDP 123 和服务器访问限制。377 表示最近八次轮询都有响应。结合偏差、误差范围和 Std Dev 持续观察，不能仅凭 Stratum 判断精度。',
        'sudo chronyc ntpdata '+r.IP+'\nchronyc sourcestats -v\nsudo journalctl -u chrony -n 30 --no-pager')
      body.append(el('p','添加内网源会保留原有公网源。若只允许内网授时，先确认目标源可用，再备份并检查主配置、引入文件及 DHCP 下发的其他时间源。'))
      return
    }
    ptpGuide(r,l2,body,steps,step)
  }
  function ptpUnit(unit,command,parent='',guard=''){
    const dependency=parent?'BindsTo='+parent+'\nPartOf='+parent+'\n':''
    const path='/etc/systemd/system/'+unit
    return [
      "sudo sh -C -c 'cat > "+path+"' <<'EOF'",
      '[Unit]','Description=LinuxPTP '+unit,dependency+'After='+(parent||'network.target'),
      'StartLimitIntervalSec=0','','[Service]','Type=exec',
      guard+'ExecStart='+command+' -m -q',
      'Restart=always','RestartSec=5s','StandardOutput=journal','StandardError=journal',
      '','[Install]','WantedBy='+(parent||'multi-user.target'),'EOF'
    ].join('\n')
  }
  function ptpGuide(r,l2,body,steps,step){
    const nav=el('div','','phc-stage'),fields=el('div','','phc-params')
    const input=el('input'),mode=el('select'),scale=el('select')
    const hint=el('small'),note=el('p','','phc-stage-note')
    const field=(label,control)=>{
      const wrapper=el('label',label,'phc-nic')
      wrapper.append(control)
      fields.append(wrapper)
      return wrapper
    }
    input.value=l2?(r.PTPInterface||'eno2'):'eth0'
    input.maxLength=15
    input.autocomplete='off'
    input.spellcheck=false
    mode.append(new Option('硬件时间戳','-H'),new Option('软件时间戳','-S'))
    scale.append(new Option('标准 PTP','ptp'),new Option('已确认 UTC','utc'))
    field('客户端网卡',input)
    field('时间戳模式',mode)
    const scaleField=field('授时时间尺度',scale)
    hint.setAttribute('role','status')
    nav.setAttribute('role','group')
    nav.setAttribute('aria-label','PTP 安装步骤')
    let page=0
    for(const [i,title] of ['配通验证','常驻运行','验收与排障'].entries()){
      const button=el('button',title)
      button.type='button'
      button.onclick=()=>{page=i;refresh()}
      nav.append(button)
    }
    body.insertBefore(nav,steps)
    body.insertBefore(fields,steps)
    body.insertBefore(hint,steps)
    body.insertBefore(note,steps)
    function refresh(){
      const name=input.value.trim(),hw=mode.value==='-H',utc=scale.value==='utc'
      const valid=/^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$/.test(name)
      scaleField.hidden=!hw
      input.setAttribute('aria-invalid',String(!valid))
      hint.textContent=valid?'':'请输入有效的客户端网卡名，例如 enp3s0。'
      for(const [i,b] of [...nav.children].entries())b.setAttribute('aria-pressed',String(i===page))
      steps.replaceChildren()
      note.textContent=[
        '先检查报文和选源，再前台试运行。已确认锁定的客户端可直接查看「常驻运行」。',
        '在客户端 SSH 终端逐段执行。systemd 负责开机启动和异常退出后重试，断开 SSH 后校时继续。',
        '服务运行中只说明进程还在。请核对选中的主时钟、持续更新的偏差和实际 UTC 时间。'
      ][page]
      if(!valid)return
      const domain=r.Domain
      const base='ptp4l -i '+name+' -s '+(l2?'-2':'-4')+' -E '+mode.value+' --domainNumber '+domain
      const sync='phc2sys -s '+name+' -c CLOCK_REALTIME '+(utc?'-O 0':'-n '+domain+' -w')+' -F 0'
      const a='ptp4l-'+name+'.service',b='phc2sys-'+name+'.service'
      const units=hw?a+' '+b:a
      const pmc='sudo pmc -u -b 0 -d '+domain
      const query=pmc+" 'GET PORT_DATA_SET' 'GET PARENT_DATA_SET' 'GET CURRENT_DATA_SET' 'GET TIME_PROPERTIES_DATA_SET'"
      const logs=unit=>'sudo journalctl -b -u '+unit+' -n 12 -o cat --no-pager'
      const other='timedatectl status\nsystemctl list-units --type=service --state=running | grep -Ei \'chrony|timesyncd|ntp|timemaster|ptp4l|phc2sys\''
      const scaleHelp=utc?
        '仅在厂家确认网卡时间与 UTC 一致后使用 -O 0。仅凭 not using PTP timescale 或偏差很小无法确认。':
        '标准 PTP 使用 -w 等待同步并读取 UTC 偏移。先确认 pmc 有回复，ptpTimescale 和 currentUtcOffsetValid 均为 1，偏移值正确。'
      const stopOthers='先记录原时间服务。仅使用 systemd-timesyncd 时，可执行 sudo systemctl disable --now systemd-timesyncd。使用 Chrony 时停用实际的 chrony 或 chronyd 服务。确认没有其他进程调整系统时间。'
      const identity='核对 grandmasterIdentity 与设备「实时报文」里的 Grandmaster ID。域号相同的其他主时钟也可能被选中，设备 IP 不限定选源。'
      if(page===0){
        step('安装工具并检查接口',l2?'选择同一二层网络上的物理接口。接口加入网桥且没有 IP 时也能使用 L2，无需拆桥。':'选择接收组播的 IPv4 接口，确认 UDP 319 和 320 未被其他进程占用。',
          'sudo apt update && sudo apt install linuxptp ethtool iproute2 tcpdump\nip -br addr\n'+(l2?'bridge link':'ip route get '+r.IP+"\nsudo ss -ulnp | grep -E ':(319|320)[[:space:]]'")+'\npgrep -a ptp4l\npgrep -a phc2sys\n'+other)
        step('确认能收到报文',hw?'检查硬件收发时间戳和 PHC 编号。看到 Sync 和 Announce 说明报文可达。':'软件模式也需要收发时间戳。只有 software-receive 的网桥无法使用。',
          'ethtool -T '+name+'\nsudo timeout 15 tcpdump -ni '+name+" -e -vv '"+(l2?'ether proto 0x88f7':'udp port 319 or udp port 320')+"'")
        step('只测量，30 秒后退出','确认没有其他 ptp4l 实例。free_running 只测偏差，不校时。检查选源和 path delay。',
          'sudo timeout 30 '+base+' --free_running 1 -m')
        step(hw?'前台校准网卡时钟':'前台校准系统时钟',hw?'在终端一运行并保持窗口打开。网卡锁定后，系统还需要 phc2sys 跟随网卡。':stopOthers+'软件模式直接校准系统，不需要 phc2sys。',
          'sudo '+base+' -m')
        step('核对主时钟','终端二检查 SLAVE 或 CLIENT 状态，观察 master offset 持续出现 s2 或 s3。'+identity,query)
        if(hw){
          step('检查网卡与系统时差',scaleHelp+' 将系统时间与可信 UTC 对照，时间尺度不明时先保留原有校时方式。','sudo phc_ctl '+name+' cmp\ndate -u')
          step('前台校准系统时钟',stopOthers+' 在终端二运行，检查 CLOCK_REALTIME 偏差持续更新。退出前台程序后，按「常驻运行」接管。','sudo '+sync+' -m')
        }
        return
      }
      if(page===1){
        step('交接前台进程','适用于使用 systemd 的 Linux 客户端。先在原终端按 Ctrl+C 结束手动校时，先停 phc2sys 再停 ptp4l。已有服务时用 systemctl cat 检查原配置。下面的创建命令遇到同名文件会停止，勿直接继续启用旧配置。',
          "pgrep -ax 'ptp4l|phc2sys'\nsystemctl list-unit-files | grep -Ei 'ptp4l|phc2sys|timemaster'\n"+other)
        step('创建 '+a,hw?'ptp4l 校准网卡。现有 NTP 可以先继续校准系统。':stopOthers+' 软件模式由 ptp4l 直接校准系统。',ptpUnit(a,base))
        const enable=unit=>'sudo systemctl daemon-reload &&\nsudo systemd-analyze verify /etc/systemd/system/'+unit+' &&\nsudo systemctl enable --now '+unit
        step('启用网卡接口上的 PTP 服务','观察 master offset 持续出现 s2 或 s3，核对主时钟身份。按 Ctrl+C 退出日志查看，后台服务继续运行。',
          enable(a)+'\nsudo journalctl -fu '+a+' -o cat')
        if(hw){
          step('确认时间尺度',scaleHelp+' 核对实际 UTC。若有整秒级偏差，先检查时间尺度再接管。',query+'\nsudo phc_ctl '+name+' cmp\ndate -u')
          const guard=utc?`TimeoutStartSec=90s\nExecStartPre=/bin/sh -c 'until journalctl -b -u ${a} --since=-6s -n 1 -o cat --no-pager | grep -Eq "master +offset +[+-]?[0-9]+ +s[23] "; do sleep 2; done'\n`:''
          step('创建 '+b,utc?'启动前检查最近 6 秒的最新网卡日志，出现 s2 或 s3 才开始校时。此模式要求 ptp4l 持续记录逐次偏差。':'phc2sys 等待 ptp4l 在管理接口报告同步，随后校准系统时钟。',ptpUnit(b,sync,a,guard))
          step('接管系统时钟',stopOthers+' 看到 CLOCK_REALTIME 偏差连续更新后，按 Ctrl+C 退出日志查看。',enable(b)+'\nsudo journalctl -fu '+b+' -o cat')
        }
        step('确认开机自启','每项都应显示 enabled 和 active。进程退出后等 5 秒重试，手动停止除外。断开 SSH 后重新登录，在「验收与排障」检查偏差。',
          'systemctl is-enabled '+units+'\nsystemctl is-active '+units)
        return
      }
      step('核对服务和实时偏差','重启主机后也可执行。每个服务只有一个主进程，NRestarts 不应持续增加。检查近期 master offset'+(hw?' 和 CLOCK_REALTIME 偏差都在更新，两路分别保持 s2 或 s3。':' 持续更新并保持 s2 或 s3。')+' 对照可信 UTC，确认日期和时间正确。',
        'systemctl is-enabled '+units+'\nsystemctl show '+units+' -p Id -p ActiveState -p MainPID -p NRestarts\n'+logs(a)+(hw?'\n'+logs(b):'')+'\ndate -u')
      step('确认主时钟与链路',identity+' '+(l2?'一直处于 LISTENING 时，检查域号、物理接口、VLAN 和 0x88F7 组播转发。':'一直处于 LISTENING 时，检查域号、IPv4 接口和 224.0.1.129 的 UDP 319、320 组播转发。')+' 断网后进程仍可能运行，单看系统相对网卡的偏差无法确认外部授时正常。',query)
      if(hw){
        step('持续显示 Waiting for ptp4l','检查端口是否锁定。pmc 只有 sending 时，检查域号和本机管理套接字。标准 PTP 需要有效 UTC 偏移，不能直接改成 -O 0。若已确认设备输出 UTC，可在「常驻运行」选择「已确认 UTC」，对照生成的服务内容更新已有文件。',
          'sudo ss -xlpn | grep ptp4l\n'+pmc+" -s /run/ptp4lro 'GET PORT_DATA_SET' 'GET TIME_PROPERTIES_DATA_SET'\nsystemctl cat "+b)
        step('修改已有系统校时服务后生效','仅在已核对并保存配置后执行。检查覆盖配置是否替换了 ExecStart，再单独重启 phc2sys。',
          'sudo systemctl daemon-reload &&\nsudo systemd-analyze verify /etc/systemd/system/'+b+' &&\nsudo systemctl restart '+b+'\n'+logs(b))
      }
      step('按需恢复原 NTP','仅需回退时执行。先停止系统校时，确认进程退出，再恢复原有 NTP 服务。'+(hw?'网卡可继续跟随主时钟。':'')+'原先使用 systemd-timesyncd 时可用 sudo systemctl enable --now systemd-timesyncd，原先使用 Chrony 时只恢复原 Chrony 服务。',
        'sudo systemctl disable --now '+(hw?b:a)+'\nsystemctl is-active '+(hw?b:a))
    }
    scale.onchange=mode.onchange=input.oninput=refresh
    refresh()
  }
  function guides(r,kind,body){
    const ntp=kind===1, name=ntp?'Chrony':'PTP'
    const head=el('div','','phc-guide-head'),toggle=el('button',name+' 安装手册','phc-guide-toggle')
    const content=el('div'),choices=el('div','','phc-transport')
    content.id='phc-'+name+'-'+r.IP.replaceAll('.','-')+'-'+r.Domain
    toggle.type='button'
    toggle.setAttribute('aria-controls',content.id)
    let expanded=false, selected=ntp?'NTP':''
    const pages=new Map()
    function show(){
      toggle.hidden=content.hidden=!selected
      if(!selected)return
      if(!ntp)head.querySelector('small').textContent='域 '+r.Domain+' · 仅查看客户端配置，不改变监测方式'
      const l2=selected==='L2',nic=l2?(r.PTPInterface||'eno2'):'eth0'
      const key=selected+expanded
      if(!pages.has(key)){
        const page=el('div')
        pages.set(key,page)
        const add=(title,how,cmd)=>page.append(el('b',title),el('p',how),snippet(cmd,title))
        if(expanded){
          page.className='phc-manual'
          manual(r,ntp,page,l2)
        }else if(ntp){
          add('Linux · chrony','在 chrony 配置中加入下行，重载服务后用 chronyc sources -v 检查选源。','server '+r.IP+' iburst')
          add('Windows · 独立主机','在管理员命令提示符中执行，将此设备设为手动时间源。域成员请遵循域时间策略。','w32tm /config /manualpeerlist:"'+r.IP+',0x8" /syncfromflags:manual /update\nw32tm /resync /rediscover')
          add('Windows · 检查时间偏差','在命令提示符中执行，采样 5 次，不更改系统时间源。','w32tm /stripchart /computer:'+r.IP+' /samples:5 /dataonly')
        }else{
          const transport=l2?'L2':'UDPv4'
          add('客户端配置 · ptp-client.conf',l2?'在授时设备上选择 L2。使用接收 0x88F7 的物理网卡，即使网卡加入网桥且没有 IP 也可测试。':'在授时设备上选择 L4。使用接收 224.0.1.129 组播的 IPv4 接口，允许 UDP 319 和 320。',
            '[global]\nclientOnly 1\nnetwork_transport '+transport+'\ndelay_mechanism E2E\ndomainNumber '+r.Domain+'\n\n['+nic+']')
          add('启动客户端','把 '+nic+' 换成客户端实际接口，保存上面的配置为 ptp-client.conf。先检查硬件时间戳和已有进程，再启动校时。','sudo ptp4l -f ptp-client.conf -m')
          page.append(el('p','这条命令在前台运行。需要断开 SSH 后继续校时，请打开「PTP 安装手册 → 常驻运行」。Clock 只展示操作说明。'))
        }
      }
      for(const btn of choices.children)btn.setAttribute('aria-pressed',String(btn.value===selected))
      toggle.setAttribute('aria-expanded',String(expanded))
      toggle.textContent=expanded?'收起手册':name+' 安装手册'
      content.replaceChildren(pages.get(key))
    }
    toggle.onclick=()=>{expanded=!expanded;show()}
    if(!ntp){
      choices.setAttribute('role','group')
      choices.setAttribute('aria-label','PTP 配置方案')
      for(const [value,caption] of [['L2','二层以太网（L2）'],['L4','UDP/IPv4（L4）']]){
        const button=el('button',caption)
        button.type='button'
        button.setAttribute('aria-pressed','false')
        button.setAttribute('aria-controls',content.id)
        button.value=value
        button.onclick=()=>{selected=value;show()}
        choices.append(button)
      }
      head.append(choices)
      head.append(el('small','请选择客户端配置方案 · 域 '+r.Domain))
    }else head.append(el('b','NTP · '+r.IP))
    if(!ntp) head.classList.add('phc-ptp-head')
    head.append(toggle)
    body.append(head,content)
    show()
  }
  function live(r,body){
    const p=r.PTP, a=p.Announce, s=p.Sync,l2=r.PTPTransport==='L2',auto=r.PTPTransport==='AUTO'
    const fields=el('div','','phc-fields')
    const field=(key,value)=>{
      const cell=el('div')
      cell.append(el('small',key),el('span',value))
      fields.append(cell)
    }
    field((auto?'自动识别':l2?'L2':'L4')+' · 域 '+r.Domain,p.State)
    field('同步方式',s.At?(s.TwoStep?'双步':'单步'):'—')
    field('双步报文匹配 · 60 秒',s.TwoStep&&p.Expected?p.Paired+' / '+p.Expected+' · '+(p.Paired/p.Expected*100).toFixed(1)+'%':'—')
    field('Clock Class',a.At?a.Class:'—')
    field('Priority 1 / 2',a.At?a.Priority1+' / '+a.Priority2:'—')
    field('Grandmaster ID',a.At?a.Grandmaster:'—')
    const packets=el('div','','phc-packets')
    for(const [name,port,v] of [['Sync',319,s],['Follow_Up',320,p.Follow],['Announce',320,a]]){
      const row=el('div')
      row.append(el('b',name),el('span',auto?'—':l2?'0x88F7':'UDP '+port),el('span',v.At?'序号 '+v.Sequence:'—'),el('span',v.At?v.Size+' B':'—'),el('time',v.At?fmt(v.At):'未收到'))
      packets.append(row)
    }
    const detail=el('div','','phc-meta')
    const direct=r.Detection?.Direct
    detail.append(el('span','NTP · '+(direct?r.Detection.NTPIP:r.IP)+':123　'+(r.NTP?'Stratum '+r.Stratum+' · LI '+r.Leap:r.At?'无有效回包':'等待采样')))
    if(!direct)detail.append(el('span','ST · UDP 9999　'+(r.ST?'位置已响应':'无有效回包')))
    if(!direct&&r.Position)detail.append(el('span','经度 '+r.Position.Longitude.toFixed(7)+'°　纬度 '+r.Position.Latitude.toFixed(7)+'°　海拔 '+r.Position.AltitudeM.toFixed(2)+' m'))
    if(l2&&r.PTPInterface)detail.append(el('span',r.PTPInterface+' · 源时钟 '+r.PTPClockID))
    if(s.At)detail.append(el('span',(l2?'以太网':'组播 224.0.1.129')+'　源端口标识 '+s.Source))
    const note=el('small',direct?'直连模式仅监听 PTP 报文，NTP 由指定服务器提供。':'显示各类报文的最近接收时间。NTP 和位置按原采集周期更新。')
    if(p.State==='监听中断')note.textContent=direct?'请检查直连网卡名和 clock-ptp 的 NET_RAW 权限。':'请检查 clock-ptp 容器和 Hub 网卡。历史报文仅供参考。'
    if(p.State==='未检测到'||p.State==='未收到报文')note.textContent=l2?'请检查物理网卡、源时钟 ID、域号和二层组播转发。':'请检查设备地址、PTP 域号和交换机组播转发。'
    if(p.ObservationNote)note.textContent=p.ObservationNote
    body.replaceChildren(fields,packets,detail,note)
  }
  let generation=0
  function detection(r,body,apply){
    const form=el('form','','phc-detect'), modes=el('div','','phc-modes')
    modes.setAttribute('role','group')
    modes.setAttribute('aria-label','检测方式')
    const lan=el('button','局域网'), direct=el('button','PTP 直连')
    lan.type=direct.type='button'
    modes.append(lan,direct)
    const note=el('p'),fields=el('div','','phc-inputs'),inputs={}
    const previous=r.Detection||{}
    let selected=!!previous.Direct
    const source=r.PTP?.Sync?.Source?.split(':')[0]
    for(const [name,title,value,example] of [
      ['NTPIP','NTP 服务器地址',previous.NTPIP||r.HubIP,'内网 IPv4 地址'],
      ['PTPInterface','PTP 物理网卡',previous.PTPInterface||r.PTPInterface,'例如 eno2'],
      ['PTPClockID','源时钟 ID',previous.PTPClockID||r.PTPClockID||source,'16 位十六进制数']
    ]){
      const label=el('label',title),input=el('input')
      input.name=name
      input.autocomplete='off'
      input.spellcheck=false
      input.required=true
      input.value=value||''
      input.placeholder=example
      inputs[name]=input
      label.append(input)
      fields.append(label)
    }
    const actions=el('div','','phc-actions'), message=el('span','','phc-message'),save=el('button','保存检测设置','primary')
    message.setAttribute('role','status')
    actions.append(message,save)
    form.append(modes,note,fields,actions)
    body.append(form)
    function change(value){
      selected=value
      lan.setAttribute('aria-pressed',String(!value))
      direct.setAttribute('aria-pressed',String(value))
      fields.hidden=!value
      for(const field of Object.values(inputs))field.disabled=!value
      note.textContent=value?'在指定网卡监听二层 PTP（域 '+r.Domain+'），向下方服务器查询 NTP。直连时不查询位置。':
        '向 '+r.IP+' 查询 NTP 和位置，PTP 沿用原设备配置。直连参数会保留。'
      message.textContent=''
    }
    change(selected)
    lan.onclick=()=>change(false)
    direct.onclick=()=>change(true)
    form.oninput=()=>{message.textContent=''}
    form.onsubmit=async e=>{
      e.preventDefault()
      if(save.disabled)return
      const token=sessionStorage.getItem('pulse')
      if(!token){reset();return}
      const values={Direct:selected}
      if(selected)for(const [name,input] of Object.entries(inputs))values[name]=input.value.trim()
      const controls=[...form.elements].filter(x=>!x.disabled)
      controls.forEach(x=>x.disabled=true)
      message.textContent='正在保存…'
      try{
        const res=await fetch('/plugins/clock/api/detection/'+r.IP+'/'+r.Domain,{
          method:'PUT',headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},
          body:JSON.stringify(values),signal:AbortSignal.timeout(10000)
        })
        if(res.status===401||sessionStorage.getItem('pulse')!==token){reset();return}
        if(!res.ok){
          message.textContent=res.status===400?(await res.text()).trim():res.status===404?'设备已变更，请刷新页面':'未能保存，请检查插件状态目录权限'
          return
        }
        const saved=await res.json()
        generation++
        if(saved.Direct)for(const [k,input] of Object.entries(inputs))input.value=saved[k]
        apply(saved)
        message.textContent=saved.Direct?'已保存直连设置':'已恢复局域网检测'
        last=0
        update()
      }catch{message.textContent='未确认保存结果，请刷新后核对'}
      finally{controls.forEach(x=>x.disabled=false)}
    }
  }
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
  const minuteTime=m=>fmt(m*60000).slice(0,5)
  function historyView(r,body,endMinute){
    const root=el('div','','phc-trends'), controls=el('div','','phc-range')
    const dates=el('b'),ranges=el('div','','phc-period'), message=el('p','正在读取历史记录…')
    const content=el('div')
    let data, loading=false, fetched=0, hours=endMinute===null?24:1, metric=0, position=null
    const date=m=>{
      const d=new Date(m*60000)
      return (d.getMonth()+1)+'月'+d.getDate()+'日 '+minuteTime(m)
    }
    const button=(name,fn)=>{
      const b=el('button',name)
      b.type='button'
      b.onclick=fn
      return b
    }
    for(const h of [1,6,24]){
      ranges.append(button('近 '+h+' 小时',()=>{hours=h;endMinute=null;position=null;draw()}))
    }
    controls.append(dates,ranges)
    root.append(controls,message,content)
    body.replaceChildren(root)
    async function refresh(force=false){
      if(loading||!root.isConnected||(!force&&Date.now()-fetched<60000))return
      const token=sessionStorage.getItem('pulse')
      if(!token)return
      loading=true
      try{
        const res=await fetch('/plugins/clock/api/history/'+r.IP+'/'+r.Domain,{
          headers:{Authorization:'Bearer '+token},cache:'no-store',signal:AbortSignal.timeout(10000)
        })
        if(!root.isConnected)return
        if(res.status===401||sessionStorage.getItem('pulse')!==token){reset();return}
        if(!res.ok)throw Error()
        const next=await res.json()
        if(!root.isConnected||sessionStorage.getItem('pulse')!==token)return
        data=next
        message.hidden=true
        draw()
        fetched=Date.now()
      }catch{
        message.hidden=false
        message.replaceChildren(document.createTextNode(data?'更新失败，保留上次记录。':'暂时无法读取历史记录。'),button('重新加载',()=>refresh(true)))
      }finally{loading=false}
    }

    function draw(){
      if(!data)return
      const end=endMinute??Math.floor(data.Now/60000), n=hours*60, start=end-n+1
      dates.textContent=date(start)+' – '+(new Date(start*60000).toDateString()===new Date(end*60000).toDateString()?minuteTime(end):date(end))
      ;[...ranges.children].forEach((b,i)=>b.setAttribute('aria-pressed',String(endMinute===null&&hours===[1,6,24][i])))
      const points=Array.from({length:n},(_,i)=>data.Trends?.[start+i]||{})
      const states=points.map((_,i)=>data.Minutes?.[start+i]||0)
      const oldFocus=content.contains(document.activeElement)?document.activeElement.dataset.focus:null
      content.replaceChildren()
      const status=el('div','','phc-trend-title'),selected=el('span','','phc-at'),legend=el('div','','phc-legend')
      const colors=['#dfe6ea','#35ac88','#e99b29','#d75465']
      const names=['无数据','正常','告警','未响应']
      function key(name,color){
        const item=el('span',name)
        item.style.setProperty('--line',color)
        return item
      }
      for(const i of [1,2,3,0])legend.append(key(names[i],colors[i]))
      status.append(el('b','设备状态'),selected,legend)
      content.append(status)
      const cursors=[], updates=[]
      const svg=(tag,attrs)=>{
        const node=document.createElementNS('http://www.w3.org/2000/svg',tag)
        for(const [name,v] of Object.entries(attrs))node.setAttribute(name,v)
        return node
      }
      const x=i=>((i+.5)*1000/n).toFixed(2)
      function plot(name,strip=false){
        const area=el('div','','phc-plot'+(strip?' phc-strip':''))
        area.tabIndex=0
        area.dataset.focus=name
        area.setAttribute('role','slider')
        area.setAttribute('aria-label',name+'，按左右键查看每分钟数据')
        area.setAttribute('aria-valuemin','0')
        area.setAttribute('aria-valuemax',n-1)
        const graph=svg('svg',{viewBox:'0 0 1000 100',preserveAspectRatio:'none','aria-hidden':'true'})
        const cursor=el('i','','phc-marker')
        const inspect=e=>{
          const box=area.getBoundingClientRect()
          selectMinute(Math.floor(n*(e.clientX-box.left)/box.width))
        }
        area.onpointermove=e=>{if(e.pointerType!=='touch')inspect(e)}
        area.onpointerdown=inspect
        area.onkeydown=e=>{
          const index=position===null?n-1:position-start
          const dest={ArrowLeft:index-1,ArrowRight:index+1,ArrowUp:index+1,ArrowDown:index-1,Home:0,End:n-1,PageDown:index-10,PageUp:index+10}[e.key]
          if(dest!==undefined){e.preventDefault();selectMinute(dest)}
        }
        area.append(graph,cursor)
        const axis=el('div','','phc-axis')
        for(let j=0;j<=4;j++)axis.append(el('span',minuteTime(start+Math.round((n-1)*j/4))))
        content.append(area,axis)
        cursors.push({area,cursor})
        return {area,graph}
      }
      const strip=plot('设备状态',true)
      for(let i=0;i<n;){
        let j=i+1
        while(j<n&&states[j]===states[i])j++
        strip.graph.append(svg('rect',{x:i*1000/n,y:0,width:(j-i)*1000/n+.1,height:100,fill:colors[states[i]]}))
        i=j
      }
      // Keep isolated one-minute outages visible at narrow widths.
      for(let i=0;i<n;i++)if(states[i]>=2)strip.graph.append(svg('line',{x1:x(i),x2:x(i),y1:0,y2:100,stroke:colors[states[i]],'stroke-width':1,'vector-effect':'non-scaling-stroke'}))
      const ntpChoices=el('div','','phc-period')
      const ntpNames=['往返耗时','时间偏差','Stratum']
      ntpNames.forEach((title,i)=>{
        const b=button(title,()=>{metric=i;draw()})
        b.dataset.focus='ntp'+i
        b.setAttribute('aria-pressed',String(i===metric))
        ntpChoices.append(b)
      })
      const round=v=>Number(v.toFixed(2)).toString()
      function chart(name,series,unit,empty,options={}){
        const head=el('div','','phc-trend-title'),readings=el('div','','phc-legend')
        head.append(el('b',name))
        if(options.choices)head.append(options.choices)
        head.append(readings)
        content.append(head)
        const values=series.flatMap(s=>s.values).filter(Number.isFinite)
        if(!values.length){
          content.append(el('div',empty,'phc-no-points'))
          return
        }
        const {area,graph}=plot(name)
        const min=Math.min(0,...values)
        let max=options.percent?100:Math.max(0,...values)
        if(max===min)max=min+1
        const y=v=>94-88*(v-min)/(max-min)
        for(const v of [max,(min+max)/2,min]){
          const tick=el('span',Math.abs(v)>=10000?v.toExponential(1):round(v),'phc-tick')
          tick.style.top=y(v)+'%'
          area.append(tick)
        }
        if(min<0&&max>0)graph.append(svg('line',{x1:0,x2:1000,y1:y(0),y2:y(0),stroke:'#99abb5','stroke-dasharray':'4 4'}))
        for(const s of series){
          const item=key('',s.color)
          readings.append(item)
          const dot=el('i','','phc-dot')
          dot.style.background=s.color
          area.append(dot)
          updates.push(i=>{
            const v=s.values[i]
            dot.hidden=!Number.isFinite(v)
            if(!dot.hidden){
              dot.style.left=x(i)/10+'%'
              dot.style.top=y(v)+'%'
            }
            item.textContent=s.name+' '+(dot.hidden?'—':round(v)+unit)+(s.extra?.(points[i])||'')
            return item.textContent
          })
          let d='',last=-10
          s.values.forEach((v,i)=>{
            if(!Number.isFinite(v))return
            const join=i-last===1||(options.ntp&&i-last===2&&states[i-1]===1&&points[i-1].Stratum===undefined)
            const coord=x(i)+' '+y(v).toFixed(2)
            d+=(join?'L':'M')+coord+(join?'':'h0.01')
            last=i
          })
          graph.append(svg('path',{d,fill:'none',stroke:s.color,'stroke-width':s.dash?2:1.8,'stroke-dasharray':s.dash||'none','stroke-linejoin':'round','stroke-linecap':'round','vector-effect':'non-scaling-stroke'}))
        }
      }
      chart('NTP',[{name:ntpNames[metric],color:'#087d67',values:points.map(p=>[p.Timing?.RTT,p.Timing?.Offset,p.Stratum][metric])}],
        metric===2?'':' μs','这段时间没有可用的 NTP 样本。',{choices:ntpChoices,ntp:true})
      chart('PTP 报文 · 近 60 秒',['Sync','Follow_Up','Announce'].map((name,i)=>({
        name,color:['#087d67','#4265bf','#b25d0b'][i],dash:i===1?'5 5':'',values:points.map(p=>p.PTP?.Counts[i])
      })),' 条','这段时间没有可归属的 PTP 报文记录。')
      chart('双步匹配率',[{name:'已配对',color:'#087d67',values:points.map(p=>p.PTP?.Expected?p.PTP.Paired*100/p.PTP.Expected:null),
        extra:p=>p.PTP?.Expected?'（'+p.PTP.Paired+'/'+p.PTP.Expected+'）':''}],
        '%','这段时间没有可统计的双步 Sync。',{percent:true})
      content.append(el('small','每分钟记录一次，状态取该分钟最严重的一次。空白表示无样本。NTP 偏差为检测目标时间减去 Hub 时间的估算值，双步匹配率不代表校时精度。'))
      function selectMinute(index){
        const i=Math.max(0,Math.min(n-1,index))
        position=start+i
        selected.textContent=[minuteTime(position),names[states[i]],points[i].Alert,points[i].PTP?.Mode,points[i].NTPIP&&'NTP '+points[i].NTPIP].filter(Boolean).join(' · ')
        const description=[selected.textContent,...updates.map(update=>update(i))].join('，')
        for(const {area,cursor} of cursors){
          cursor.style.left=x(i)/10+'%'
          area.setAttribute('aria-valuenow',i)
          area.setAttribute('aria-valuetext',description)
        }
      }
      const followLatest=position===null
      selectMinute(followLatest?n-1:position-start)
      if(followLatest)position=null
      if(oldFocus)content.querySelector('[data-focus="'+oldFocus+'"]')?.focus({preventScroll:true})
    }
    refresh()
    return refresh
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
    const tabs=['实时报文','历史趋势','NTP 配置','PTP 配置','设备资料','检测设置'].map((name,i)=>{
      const btn=el('button',name)
      btn.type='button'
      btn.onclick=()=>{if(i!==active)select(i)}
      nav.append(btn)
      return btn
    })
    let active=0,refreshHistory=null,anchor=null
    function select(i,end=null){
      refreshHistory=null
      anchor=end
      active=i
      tabs.forEach((b,j)=>b.setAttribute('aria-pressed',String(i===j)))
      body.replaceChildren()
      if(i===0)live(r,body)
      else if(i===1)refreshHistory=historyView(r,body,end)
      else if(i===4)edit(r,body,p=>{Object.assign(r,p);paintTitle()})
      else if(i===5)detection(r,body,saved=>{r.Detection=saved})
      else guides(i===2&&r.Detection?.Direct?{...r,IP:r.Detection.NTPIP}:r,i-1,body)
    }
    info.append(row,nav,body)
    info.ontoggle=()=>{if(info.open){select(active,anchor);update()}else if(active===1){anchor=null}}
    bar.onclick=e=>{
      e.preventDefault()
      e.stopPropagation()
      const cell=e.target.closest('i')
      const cells=[...bar.children]
      const hour=cell?cells.indexOf(cell):cells.findIndex(c=>e.clientX<=c.getBoundingClientRect().right)
      if(hour<0){select(1);info.open=true;return}
      const end=Math.floor(r.Now/60000)-(23-hour)*60
      if(info.open)select(1,end)
      else {active=1;anchor=end;info.open=true}
    }
    panel.append(info)
    return {info,stream:()=>info.open&&active===0,paint(next){
      r=next
      paintTitle()
      state.className='badge '+(!r.At||r.State==='检测中'?'pending':r.State==='正常'?'ok':r.State==='未响应'||(r.Detection?.Direct&&!r.NTP&&r.PTP.State!=='正常')?'down':'warn')
      state.textContent=r.State
      ntp.textContent=r.NTP?'Stratum '+r.Stratum+' · LI '+r.Leap:'NTP —'
      ptp.textContent=r.PTP.State==='正常'?(r.PTPTransport||'L4')+' · 域 '+r.Domain+' · '+(r.PTP.Sync.TwoStep?'双步':'单步'):r.PTP.State
      pos.textContent=r.Detection?.Direct?'直连 · '+r.PTPInterface:r.ST?'已响应':'无数据'
      if(r.Detection?.Direct)ntp.append(el('small',r.Detection.NTPIP))
      time.textContent=r.At?fmt(r.At*1000):'等待采样'
      const texts=r.Hours.map((v,i)=>{
        const cell=bar.children[i]
        cell.className=v
        const end=Math.floor(r.Now/60000)-(23-i)*60
        cell.title=minuteTime(end-59)+' 至 '+minuteTime(end)+' · '+label[v]+' · 查看趋势'
        return cell.title
      })
      bar.setAttribute('aria-label','近 24 小时，'+texts.join('，'))
      if(info.open&&active===0)live(r,body)
      if(info.open&&refreshHistory)refreshHistory()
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
      const directs=rows.filter(r=>r.Detection?.Direct).length
      head.children[4].textContent=directs===0?'位置接口':directs===rows.length?'直连网卡':'位置 / 直连'
      for(const [id,d] of devices)if(!rows.some(r=>r.IP+'@'+r.Domain===id)){d.info.remove();devices.delete(id)}
      for(const r of rows){
        const id=r.IP+'@'+r.Domain
        if(!devices.has(id))devices.set(id,create(r))
        devices.get(id).paint(r)
      }
    }catch{error.textContent='暂时无法获取授时状态，已暂停更新。请检查连接或刷新。';error.hidden=false}
    finally{pending=false;if(version!==generation&&panel.isConnected)update()}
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
