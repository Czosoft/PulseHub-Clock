适用于已运行的 PulseHub v1.3.3 Docker 部署。下载 **PulseHub-Clock.zip** 和 **SHA256SUMS**，按[安装与卸载指南](https://github.com/Czosoft/PulseHub-Clock/blob/v0.1.0/README.md)操作。GitHub 自动生成的 Source code 需要自行编译。

- 在运行概览查看 FPGA 授时设备的 NTP 层级、LI 和 ST 位置接口状态。支持 1 至 32 台设备，坐标默认隐藏。
- 包内提供 Linux amd64 和 arm64 程序。启用前在 `plugins/clock/clock.json` 填写实际设备内网 IPv4。
- 安装和停用会短暂重建 Hub 容器。插件代理原管理入口，采集端继续直连 Hub，沿用 mTLS。
