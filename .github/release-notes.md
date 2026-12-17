适用于 PulseHub v1.3.3 的独立 Docker 插件。下载 **PulseHub-Clock.zip** 和 **SHA256SUMS**，按[升级说明](https://github.com/Czosoft/PulseHub-Clock/blob/v0.2.0/README.md#升级)操作，保留已有 clock.json。无需更新 Hub 主包或采集端。

- 新增 PTPv2 组播监听和 60 秒双步配对统计。展开设备查看三类 UDP 报文、主时钟标识与 NTP、PTP 配置示例。
- 新增近 24 小时状态条，插件重启后保留历史，无数据时显示灰色。
- 升级时需要创建 plugins/clock/state 并启动 clock-ptp 容器。仅重启旧容器无法启用监听。已有配置按域 0 自动识别 PTP。
