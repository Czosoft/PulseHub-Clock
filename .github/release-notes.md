授时设备通过独立网卡直连主机时，现在可以分别检测板卡的二层 PTP 报文和内网服务器的 NTP 服务。升级后沿用原有检测方式。

在「授时设备」展开目标设备，进入「检测设置」选择 **PTP 直连**，填写 NTP 服务器的内网 IPv4 地址、宿主机物理网卡名和源时钟 ID，保存后打开「实时报文」核对结果。

- 直连模式按网卡、域号和源时钟 ID 监听 PTP，停止查询 UDP 9999 位置接口。直连网卡无需配置 IP 或加入网桥。
- 实时报文和 NTP 客户端配置示例显示当前查询的服务器地址。NTP 无响应时仍可查看 PTP 报文状态。
- 恢复原接线后，选择 **局域网** 并保存即可恢复原检测方式。设备资料、历史和上次直连参数都会保留。

使用 Hub 统一入口的现有安装可下载 **PulseHub-Clock.zip** 和 **SHA256SUMS**，在 Hub-Docker 目录执行以下命令。

```sh
sha256sum -c SHA256SUMS && sudo python3 PulseHub-Clock.zip update
```

如果此前只启用了 L4 或关闭了 PTP，且日志显示监听容器缺少 `NET_RAW`，保存直连设置后再执行一次更新命令即可补充权限。

支持 Linux amd64 和 arm64。详见[安装与检测设置说明](https://github.com/Czosoft/PulseHub-Clock/blob/v0.7.0/README.md#切换检测方式)。
