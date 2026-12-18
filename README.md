# PulseHub Clock

给 [PulseHub](https://github.com/Czosoft/PulseHub) 的「运行概览」增加授时设备面板。插件通过内网主动查询 FPGA，并监听 PTPv2 组播。板卡沿用已有的 ST 位置接口和 NTP 服务，无需安装客户端或向 Hub 推送 JSON。

[下载插件 ZIP](https://github.com/Czosoft/PulseHub-Clock/releases/latest/download/PulseHub-Clock.zip) · [下载 SHA256SUMS](https://github.com/Czosoft/PulseHub-Clock/releases/latest/download/SHA256SUMS) · [版本记录](https://github.com/Czosoft/PulseHub-Clock/releases)

## 快速安装与卸载

将新版安装包放入 Linux 服务器的 Hub-Docker 目录，在该目录操作。首次安装需要带「插件」菜单的 Hub。已有 Clock 时先只提取脚本，保护现有配置。

```sh
sudo unzip -o PulseHub-Clock.zip pulsehub-clock.sh
```

- **首次安装**　执行 `sudo sh pulsehub-clock.sh install`，编辑 `plugins/clock/clock.json` 填写授时设备内网 IP，再执行 `sudo sh pulsehub-clock.sh up`。
- **卸载新旧版本**　执行 `sudo sh pulsehub-clock.sh uninstall`。标准安装的设备配置和历史将移到 `clock-backup-XXXXXXXX/clock/`。旧版管理端口自动交还 Hub。
- **升级**　保留现有插件，按下方「升级」操作。共用或自定义 Compose 文件请看[安装与卸载说明](Clock-安装与卸载.txt)。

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

最后一条没有输出时可首次安装。已有本插件请看「升级」。已有其他覆盖配置时请手动合并服务及端口，下面的安装和停用命令假设本插件独占 `compose.override.yaml`。使用自定义 `-f` 或 `COMPOSE_FILE` 时需显式包含这份覆盖配置。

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

## PTP 与近 24 小时

`clock-ptp` 是单独的 Linux 容器，使用宿主机网络，仅保留绑定低端口的 NET_BIND_SERVICE 能力。它以 UID 0、GID 10001 运行，只读挂载插件配置和状态目录，不挂载 Hub 私钥。监听器根据 `.env` 里的 HUB_IP 选择网卡，加入 224.0.1.129，接收 UDP 319、320。无需向公网映射这两个端口。需使用具有该 IP 的 Linux 主机，允许组播到达网卡，且端口没有被独占。无法监听时检查 `sudo docker compose logs --tail 40 clock-ptp`。

- 已有配置默认域号为 0，按设备的内网 IPv4 和域号匹配。省略 `MonitorPTP` 时自动识别，首次收到有效 PTP 报文后才将其纳入告警。设为 `true` 可从首次启动就要求 PTP，设为 `false` 仅监测 NTP 和位置。仅支持 PTPv2 的 UDP/IPv4 组播。
- 点开设备查看最新 Sync、Follow_Up 和 Announce 的序号、长度及接收时间。双步配对按来源、域和序号匹配，允许 2 秒乱序。最近 60 秒已配对数除以已到期或已配对的 Sync 数即配对率。没有收到的 Sync 不计入分母，不能据此推断端到端精度或丢包率。单步模式无需 Follow_Up。
- 启动后预留 8 秒接收报文。Sync 和 Announce 若连续至少 6 秒且超过 3 个通告周期未收到，显示中断。监听器心跳中断单独提示。NTP 和 PTP 配置页提供客户端示例，页面本身不会修改设备或操作系统。
- 近 24 小时从左到右由旧到新，每格显示该小时内最严重的综合状态。绿色正常，橙色告警，红色未响应，灰色没有采样。鼠标悬停可查看时间段。每分钟保留最严重的采样，按 IP 和域号保存到 `plugins/clock/state/history.json`，不会保存原始报文或坐标。首次安装不会补造历史。不要将运行中的 state 目录复制到其他 Hub。

## 编辑设备资料

在「运行概览 → 授时设备」展开设备，选择「设备资料」。填写设备名称、所属服务和区域，点击「保存修改」。名称必填，其余两项可留空，每项最多 120 字节。修改立即生效，无需重启。示例名称为 TIME-01，所属服务为网络授时。

页面沿用 Hub 管理登录，将修改保存在 `plugins/clock/state/profiles.json`。设备以 IP 和 PTP 域号识别，改名不影响采集、配对或 24 小时历史。「恢复配置文件值」会清除该设备的页面覆盖值，恢复本次启动加载的配置。改 IP 或域号后视为另一台设备。

![设备资料编辑](https://raw.githubusercontent.com/Czosoft/PulseHub-Clock/v0.2.1/docs/edit.png)

## 修改设备

`ShowPosition` 默认为 `false`，仍查询位置接口并验证回包，状态 API 不返回具体坐标。改为 `true` 后，登录用户可查看经纬度和海拔。编辑配置或更换管理证书后重新创建插件容器，确保加载当前文件。

```bash
sudo nano plugins/clock/clock.json
sudo docker compose run --rm --no-deps -T clock check &&
sudo docker compose up -d --no-deps --force-recreate clock clock-ptp
```

## 升级

若旧版 Clock 占用了 Hub 管理端口，请将新版 PulseHub-Hub-Update.zip 和 PulseHub-Clock.zip 放在 Hub-Docker 目录，按 Hub 更新包内「先读我.txt」的「旧版 Clock 联合升级」执行。需要先停止旧 clock 释放端口，再启动新版 Hub。保留原有 `clock.json` 和 `state/`。

已使用统一入口时，以下命令仅更新 Clock。将新版 ZIP 和校验文件放到 Hub-Docker 目录，备份插件和覆盖配置，并跳过现有的 `clock.json`。

```bash
sha256sum -c SHA256SUMS &&
sudo tar --exclude='plugins/clock/state/ptp.sock' -czf "clock-backup-$(date +%Y%m%d-%H%M%S).tar.gz" compose.override.yaml plugins/clock &&
sudo unzip -o PulseHub-Clock.zip -x plugins/clock/clock.json &&
sudo mkdir -p plugins/clock/state &&
sudo chown 10001:10001 plugins/clock/state &&
sudo chmod 750 plugins/clock/state &&
sudo docker compose build clock &&
sudo docker compose run --rm --no-deps -T clock check &&
sudo docker compose up -d --no-build &&
sudo docker compose ps
```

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
