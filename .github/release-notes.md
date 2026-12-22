PTP 安装手册新增常驻校时与验收步骤。打开「授时设备 → PTP 配置」，选择二层以太网（L2）或 UDP/IPv4（L4），再打开「PTP 安装手册」。已经确认选源的客户端可直接进入「常驻运行」。

- **配通验证**　检查组播、主时钟和偏差，区分只测量和前台校时。
- **常驻运行**　按网卡、域号和时间戳模式生成可复制的 systemd 命令。硬件模式分别配置网卡时钟和系统时钟，软件模式只使用 ptp4l。
- **验收与排障**　核对开机自启、实际选源和连续偏差，排查 `Waiting for ptp4l`，按需恢复原 NTP 服务。

Clock 仅展示操作说明。校时命令由管理员在目标客户端执行。请先确认时间尺度，只有设备直接输出 UTC 时才选择「已确认 UTC」。

使用 Hub 统一入口的现有安装可下载 **PulseHub-Clock.zip** 和 **SHA256SUMS**，在 Hub-Docker 目录执行以下命令。

```sh
sha256sum -c SHA256SUMS && sudo python3 PulseHub-Clock.zip update
```

支持 Linux amd64 和 arm64。首次安装请参阅[安装与升级说明](https://github.com/Czosoft/PulseHub-Clock/blob/v0.6.1/README.md#快速安装与卸载)。
