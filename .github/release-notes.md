授时设备详情新增「历史趋势」。可以查看近 1、6、24 小时的状态、NTP 偏差和往返耗时、PTP 报文数量与双步匹配率。点击小时色块可查看该小时的分钟明细。已有状态记录会保留，新增指标从升级后开始累积。

- 默认自动观测二层以太网（L2）和 UDP/IPv4（L4）的 PTPv2 组播。L2 需要设备与监听接口处在同一二层网络，标准升级会按需为 clock-ptp 添加 NET_RAW 权限。
- 设备详情内置 Chrony 和 linuxptp 安装手册。选择 L2 或 L4 会切换命令示例，不会修改设备或系统时钟。
- 已使用 Hub 统一入口的用户可以独立更新 Clock，保留设备配置、插件开关和历史记录。更新程序仅重建 clock 和 clock-ptp。

下载 **PulseHub-Clock.zip** 和 **SHA256SUMS**，放到现有的 Hub-Docker 目录。在该目录中执行以下命令。

```sh
sha256sum -c SHA256SUMS && sudo python3 PulseHub-Clock.zip update
```

安装包支持 Linux amd64 和 arm64。首次安装请查看[安装说明](https://github.com/Czosoft/PulseHub-Clock/blob/v0.6.0/README.md#快速安装与卸载)。旧版 Clock 仍占用管理端口时，请按[升级说明](https://github.com/Czosoft/PulseHub-Clock/blob/v0.6.0/README.md#升级)操作。
