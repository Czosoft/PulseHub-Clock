# PulseHub Clock

给 [PulseHub](https://github.com/Czosoft/PulseHub) 的「运行概览」增加授时设备面板。插件监听 PTPv2 组播，支持局域网和 PTP 直连两种检测方式。每台设备可以单独选择。

[下载插件 ZIP](https://github.com/Czosoft/PulseHub-Clock/releases/latest/download/PulseHub-Clock.zip) · [下载 SHA256SUMS](https://github.com/Czosoft/PulseHub-Clock/releases/latest/download/SHA256SUMS) · [版本记录](https://github.com/Czosoft/PulseHub-Clock/releases)

## 快速安装与卸载

将新版安装包放入 Linux 服务器的 Hub-Docker 目录，在该目录操作。首次安装需要带「插件」菜单的 Hub。已有 Clock 时先只提取脚本，保护现有配置。

```sh
sudo unzip -o PulseHub-Clock.zip pulsehub-clock.sh
```

- **首次安装**　执行 `sudo sh pulsehub-clock.sh install`，编辑 `plugins/clock/clock.json` 填写授时设备内网 IP，再执行 `sudo sh pulsehub-clock.sh up`。
- **卸载新旧版本**　执行 `sudo sh pulsehub-clock.sh uninstall`。标准安装的设备配置和历史将移到 `clock-backup-XXXXXXXX/clock/`。旧版管理端口自动交还 Hub。
- **升级**　保留现有插件，按下方「升级」操作。支持保留同一覆盖文件中的其他服务。更多安装方式见[安装与卸载说明](Clock-安装与卸载.txt)。

## 界面预览

以下为演示数据。[手机预览](https://github.com/Czosoft/PulseHub-Clock/blob/v0.2.1/docs/mobile.png)

![授时设备实时报文](https://raw.githubusercontent.com/Czosoft/PulseHub-Clock/v0.2.1/docs/desktop.png)

## 安装前

本版需要带「插件」菜单的 PulseHub Linux Docker Compose 发行包，支持 amd64 和 arm64。Clock 独立运行，管理端口由 Hub 提供，无需安装 Notify。若旧版 Clock 已占用管理端口，请直接看「升级」。

在运行中的 **Hub-Docker 目录**执行以下命令。该目录应包含原版 `compose.yaml`、`.env` 和 `data/`。确认 hub 正在运行，证书文件已生成，并检查是否已存在其他覆盖配置。

```bash
sudo docker compose version
sudo docker compose ps
sudo ls -l data/dashboard.json
ls -d compose.override.* docker-compose.override.* plugins/clock 2>/dev/null
```

最后一条没有输出时可首次安装。已有本插件请看「升级」。已有 Clock 请直接使用下方独立升级命令，首次安装存在其他覆盖配置时请手动合并服务及端口，下面的安装和停用命令假设本插件独占 `compose.override.yaml`。使用自定义 `-f` 或 `COMPOSE_FILE` 时需显式包含这份覆盖配置。

## 手动首次安装

将同一版本的 **PulseHub-Clock.zip** 和 **SHA256SUMS** 放进 Hub-Docker 目录。GitHub 的 Source code 包需要自行编译。校验成功后解压，编辑设备配置。

```bash
sha256sum -c SHA256SUMS &&
sudo unzip -n PulseHub-Clock.zip &&
sudo chmod 644 plugins/clock/clock.json &&
sudo mkdir -p plugins/clock/state &&
sudo chown 10001:10001 plugins/clock/state &&
sudo chmod 750 plugins/clock/state &&
sudo nano plugins/clock/clock.json
```

将占位文字替换为实际设备的内网 IPv4。以下地址仅作示例。支持 1 至 32 台设备，IP 不能重复，名称不能为空。配置文件无需填写 Hub 密钥。

```json
{
  "ShowPosition": false,
  "Devices": [
    { "Name": "TIME-01", "Service": "网络授时", "IP": "10.0.0.7", "Region": "机房 A", "Domain": 0, "MonitorPTP": true }
  ]
}
```

查看服务列表，应包含 `hub`、`clock` 和 `clock-ptp`。以下命令用包内程序构建镜像并检查配置与证书。检查失败时先修正问题，原容器仍在运行。检查不测试设备连通性。

```bash
sudo docker compose config --services &&
sudo docker compose build clock &&
sudo docker compose run --rm --no-deps -T clock check &&
sudo docker compose up -d --no-build &&
sudo docker compose ps
```

登录原管理地址，打开「插件 → 授时设备」或查看「运行概览」中的授时面板。点击设备可展开详情。若显示未响应，检查容器到设备 UDP 9999、123 的连通性。

```bash
sudo docker compose logs --tail 40 clock clock-ptp
```

## 切换检测方式

升级后沿用原配置。在「运行概览」或「插件 → 授时设备」里展开设备，进入「检测设置」。选择检测方式后点击「保存检测设置」。

- **局域网** 使用 `clock.json` 中的设备 IP 查询 NTP 和 ST 位置，沿用原 PTP 设置。恢复原接线并确认设备 IP 可达后，选回此项即可。
- **PTP 直连** 在指定物理网卡上按原域号和源时钟 ID 识别二层报文，要求 PTP 持续可用。只向指定的内网 IPv4 地址查询 NTP（UDP 123），停止查询位置（UDP 9999）。直连网卡可以没有 IP，无需入桥。

直连时，NTP 服务器填写插件容器能访问的时间服务地址。页面会优先填入上次保存的地址，首次使用时建议值为 Hub 地址。PTP 物理网卡填写宿主机上的接口名，例如 `eno2`。源时钟 ID 取自该端口收到的 Sync 的 sourcePortIdentity，填写冒号前的 16 位十六进制数，可带分隔点。域号沿用设备配置。

保存后打开「实时报文」，检查 Sync 和 Announce 的时间持续更新，双步时检查 Follow_Up 配对。另行核对 NTP 目标、Stratum 和 LI。PTP 报文正常只能说明插件收到了预期来源的报文。若 NTP 由本机提供，检测结果反映本机 NTP 服务，无法据此判断板卡 NTP 或公网映射是否可达。

设置保存在 `plugins/clock/state/detection.json`，按原设备 IP 和域号区分。保存后重新采样，保留设备资料和已有历史。切回局域网仍会保留上次直连参数。切换只影响插件检测，接线及主机授时配置需单独管理。

默认 AUTO 和已启用 L2 的标准安装支持直接切换。如果原部署仅启用 L4 或关闭了 PTP，监听容器可能缺少 `NET_RAW`。若保存直连后显示「监听中断」，先检查网卡名和 `sudo docker compose logs --tail 40 clock-ptp`。确认缺少权限时，在 Hub-Docker 目录再次执行 `sudo python3 PulseHub-Clock.zip update`，更新器会按已保存的直连设置为 clock-ptp 补充权限。

## 客户端安装手册

从「运行概览」或「插件 → 授时设备」展开目标设备。点击「NTP 配置 → Chrony 安装手册」或「PTP 配置 → 二层以太网（L2）或 UDP/IPv4（L4）→ PTP 安装手册」。手册内置在插件中，支持逐段复制，收起后返回快速配置示例。

- Chrony 手册面向使用 apt 的 AnduinOS、Ubuntu 和 Debian 客户端。命令自动填入当前检测的 NTP 服务器 IP，说明如何检查服务、添加内网时间源、重载配置及确认实际选源。
- PTP 手册面向 linuxptp 客户端，使用当前设备域号。输入实际网卡名后，时间戳检查、ptp4l 和 phc2sys 示例随之更新。两套方案均为 PTPv2 组播、E2E。L2 使用 -2，L4 使用 -4。手册分为「配通验证」「常驻运行」「验收与排障」。先用 free_running 观测选源，再前台试运行。已配通时可直接查看常驻步骤。选择按钮只展示配置，不会修改监听、授时设备或系统。
- 在需要校时的客户端执行命令。页面不会在 Hub、容器或授时设备上自动安装程序。请避免同时用多个服务调整同一个时钟。

## L2 和 L4 监听

局域网模式默认自动观测同一台设备的 L2 与 L4 报文，无需填写额外参数。PTP 配置页上的两个按钮只切换客户端安装手册和命令示例。插件不会发送 PTP 请求、参与主时钟选举或调整时钟。原有 NTP 和位置查询继续运行。

- **UDP/IPv4（L4）** 按设备 IP 和域号识别。
- **二层以太网（L2）** 只接收 0x88F7 组播。使用 HUB_IP 所在接口的 IPv4 邻居表按源 MAC 匹配已登记设备，并核对域号。仅有一个物理端口的网桥会在该端口接收，使用内核过滤器在网桥处理前提取 PTP 帧。设备需在同一二层网络。若邻居缺失或源 MAC 对应多个 IP，来源不明的报文不会计入任何设备。
- 两种传输分别统计。两者均有新鲜 Sync 时优先展示 L4。双步报文匹配指同一来源、域和序号的 Sync 与 Follow_Up 是否成对出现，不表示客户端已锁定。

标准安装的更新命令会按需给 clock-ptp 增加 NET_RAW 权限。手动部署时，自动观测和 L2 需要为 clock-ptp 设置 cap_add 为 [NET_BIND_SERVICE, NET_RAW]。若只需 IPv4，可在设备中显式指定 PTPTransport 为 L4。仍兼容旧版的显式 L2 监听字段。

## 从配通到持续校时

在 PTP 安装手册选定客户端网卡和时间戳模式。硬件模式下，ptp4l 先校准网卡，phc2sys 再校准系统。标准 PTP 需要通过管理接口取得正确的 UTC 偏移。只有确认设备直接输出 UTC 后，才可选择「已确认 UTC」，按近期锁定日志等待启动。软件模式只由 ptp4l 校准系统。

「常驻运行」提供按所选接口和域号生成的 systemd 命令，在客户端 SSH 中逐段执行，无需上传文件。服务开机自启、退出后重试，手动停止除外。「验收与排障」说明如何核对主时钟和两段偏差、排查 Waiting for ptp4l、恢复原 NTP。

## PTP 与近 24 小时

`clock-ptp` 是单独的 Linux 容器，使用宿主机网络，默认只保留 NET_BIND_SERVICE，启用 L2 时额外需要 NET_RAW。它以 UID 0、GID 10001 运行，只读挂载插件配置和状态目录，不挂载 Hub 私钥。L4 监听器根据 `.env` 里的 HUB_IP 选择网卡，加入 224.0.1.129，接收 UDP 319、320。无需向公网映射这两个端口。需使用具有该 IP 的 Linux 主机，允许组播到达网卡，且端口没有被独占。无法监听时检查 `sudo docker compose logs --tail 40 clock-ptp`。

- 已有配置默认域号为 0。省略 `MonitorPTP` 时自动识别，首次收到有效 PTP 报文后才将其纳入告警。设为 `true` 可从首次启动就要求 PTP，设为 `false` 仅监测 NTP 和位置。
- 点开设备查看最新 Sync、Follow_Up 和 Announce 的序号、长度及接收时间。双步配对按来源、域和序号匹配，允许 2 秒乱序。最近 60 秒已配对数除以已到期或已配对的 Sync 数即配对率。没有收到的 Sync 不计入分母，不能据此推断端到端精度或丢包率。单步模式无需 Follow_Up。
- 启动后预留 8 秒接收报文。历史记录只用于判断是否需要告警。本次启动尚未收到过的报文显示为未收到，只有本次收到过又超时才显示中断。看到「L2 来源未确认」时可对比 `sudo docker compose logs --tail 40 clock-ptp` 中的源 MAC 和 `ip neigh` 中的设备 IP。Sync 和 Announce 若连续至少 6 秒且超过 3 个通告周期未收到，显示中断。监听器心跳中断单独提示。NTP 和 PTP 配置页提供客户端示例，页面本身不会修改设备或操作系统。
- 近 24 小时从左到右由旧到新，每格显示该小时内最严重的综合状态。绿色正常，橙色告警，红色未响应，灰色没有采样。鼠标悬停可查看时间段。每分钟保留最严重的采样，按 IP 和域号保存到 `plugins/clock/state/history.json`，不会保存原始报文或坐标。首次安装不会补造历史。不要将运行中的 state 目录复制到其他 Hub。

## 历史趋势

在运行概览或独立页展开授时设备，选择「历史趋势」查看近 1、6 或 24 小时。也可以直接点设备行里的小时色块，查看对应的 60 分钟。鼠标移动、触屏点选或聚焦图表后按左右键，所有图表会对齐到同一分钟。

- 状态时间轴显示该分钟的最严重状态。升级前已有的状态记录继续保留。新增指标从升级后开始记录，空白表示没有可用样本。
- NTP 沿用原有查询周期。往返耗时包含服务端处理时间，偏差估算为所查 NTP 服务器时间减去 Hub 时间，单位为微秒。偏差受网络不对称、系统调度和本机时钟影响。设备未同步或时间戳不可用时不显示偏差。Stratum 表示层级。
- PTP 每分钟取最近一次观测，统计截至采样时最近 60 秒内收到的 Sync、Follow_Up、Announce 数量。启动或来源切换后的首个窗口可能不足 60 秒。按当前选中的传输方式分别统计。监听中断时留空，已识别来源且监听正常时可记录零条。
- 双步匹配率与实时报文使用同一统计方法，无可统计的双步 Sync 时留空。图表展示报文观测情况，不能据此判断客户端校时偏差。
- 历史数据按 IP 和域号保留最近 1440 分钟。每分钟及状态变化时写入原有 history.json。历史接口沿用 Hub 登录验证，打开趋势页后只加载当前设备，约每分钟刷新一次。

## 编辑设备资料

在「运行概览 → 授时设备」展开设备，选择「设备资料」。填写设备名称、所属服务和区域，点击「保存修改」。名称必填，其余两项可留空，每项最多 120 字节。修改立即生效，无需重启。示例名称为 TIME-01，所属服务为网络授时。

页面沿用 Hub 管理登录，将修改保存在 `plugins/clock/state/profiles.json`。设备以 IP 和 PTP 域号识别，改名不影响采集、配对或 24 小时历史。「恢复配置文件值」会清除该设备的页面覆盖值，恢复本次启动加载的配置。改 IP 或域号后视为另一台设备。

![设备资料编辑](https://raw.githubusercontent.com/Czosoft/PulseHub-Clock/v0.2.1/docs/edit.png)

## 修改设备

`ShowPosition` 默认为 `false`，仍查询位置接口并验证回包，状态 API 不返回具体坐标。改为 `true` 后，登录用户可查看经纬度和海拔。编辑配置或更换管理证书后重新创建插件容器，确保加载当前文件。

```bash
sudo nano plugins/clock/clock.json
sudo sh pulsehub-clock.sh up
```

## 升级

若旧版 Clock 占用了 Hub 管理端口，请将新版 PulseHub-Hub-Update.zip 和 PulseHub-Clock.zip 放在 Hub-Docker 目录，按 Hub 更新包内「先读我.txt」的「旧版 Clock 联合升级」执行。需要先停止旧 clock 释放端口，再启动新版 Hub。保留原有 `clock.json` 和 `state/`。

在已使用统一入口的 Hub-Docker 目录放入新版 ZIP。使用 Python 3 直接运行安装包，自动备份要更新的文件并校验 Compose 配置。只重建 clock 和 clock-ptp。保留设备、插件开关、历史和其他服务。

~~~bash
sudo python3 PulseHub-Clock.zip update
~~~

如需 NET_RAW，更新器只在 compose.override.yaml 的 clock-ptp 权限列表补上该项。预检发现其他服务也会变化时会停止。失败时保留备份目录。更新无需先解压覆盖配置文件。

## 停用和卸载

在「插件管理」关闭入口会隐藏授时页面和面板，后台仍在采集。已使用统一入口时，可运行 `sudo docker compose stop clock-ptp clock` 暂停采集，运行 `sudo sh pulsehub-clock.sh up` 恢复。

```bash
sudo unzip -o PulseHub-Clock.zip pulsehub-clock.sh &&
sudo sh pulsehub-clock.sh uninstall
```

脚本只处理已识别的标准版本。若覆盖配置有修改，请参考[手动卸载步骤](Clock-安装与卸载.txt)保留其他服务。旧版 Clock 占用管理端口时，卸载过程中管理页会短暂中断。

## 网络与权限

- Hub 从 `plugins/clock/plugin.json` 发现独立容器，代理 `/plugins/clock/`，并在运行概览加载授时面板。插件接口沿用当前标签页的 Hub 登录，每次由 Hub 校验管理令牌。只安装可信插件。
- clock 以 UID 10001 运行，只读挂载 `data/dashboard.json`（含管理证书和私钥）及插件配置。不要公开这些运行文件。插件不保存登录令牌。管理端口默认 18443，插件故障时 Hub 保持可用。
- 上报端口默认 19443，Windows 和 Linux 采集端继续通过 mTLS 直连原 Hub。无需更新客户端。两个项目独立发布。
- 插件向设备发送普通内网 UDP 查询，未加密也不验证设备身份。仅在可信网络使用。每轮查询结束后等待 64 秒。列表每 15 秒读取最近结果，展开实时报文时每秒刷新一次，刷新页面不会增加板卡查询次数。

## 报文和监测范围

UDP 9999 发送 `7B 53 54 00 7D`。仅解析下表所示的 30 字节 ST 响应，偏移从 0 开始。该格式是设备专用协议，普通 NTP 服务器可能只响应 UDP 123。

| 偏移 | 含义 |
| --- | --- |
| 0–2、29 | 帧头 `7B 53 54` 和帧尾 `7D` |
| 3–10、11 | 经度，度分格式的小端 float64，方向 1 东、0 西 |
| 12–19、20 | 纬度，度分格式的小端 float64，方向 1 北、0 南 |
| 21–28 | 海拔米数，小端 float64 |

UDP 123 用于读取 NTP Stratum 和 LI。Stratum 16 或 LI 3 表示未同步。收到 Stratum 0 时停止轮询该设备，检查访问策略后重新创建 clock。有效的位置回包不能证明卫星已锁定。当前不测量 PPS、卫星锁定或授时精度。结果不进入 Hub 的设备统计或联邦同步。

## 从源码构建

使用 Go 1.23 或更高版本及 Python 3.9+，在仓库根目录运行。输出位于 `dist/`。构建脚本只打包指定文件，使用 `clock.example.json` 生成部署模板。

```bash
go test ./...
python3 package.py
```

MIT License © 2026 Czosoft.
