# Flux Panel NG

基于原 [`bqlpfy/flux-panel`](https://github.com/bqlpfy/flux-panel) 全面重构的**轻量级双二进制 + 内核级转发控制面板**。

去除了原有的 Spring Boot + MySQL + Nginx + Docker Compose 复杂架构，改为纯 Go 编写的两个极简静态单文件程序（`CGO_ENABLED=0`，零外部运行时依赖）：

- **`flux-panel`**：面板控制端（REST API + WebSocket 调度中心 + 内嵌 React SPA 前端 + SQLite WAL 单文件数据库 + 自带 Agent 分发服务）
- **`flux-agent`**：节点转发端（支持 `nftables` 内核级 DNAT/Masquerade + `tc` HTB 限速 + 用户态 TCP/UDP/TLS/KCP+FEC 隧道 + `nexttrace` 路由探测 + 预留 `eBPF` 接口）

## 核心特性

- **双静态二进制部署**：无需 Docker、MySQL、Redis 或 Nginx，一条命令部署即用。
- **Linux 内核级转发与限速**：直接通过 Netlink 操作独立 `nftables` 表（`flux_panel_v4` / `flux_panel_v6`）与 `tc` HTB 队列，不干扰宿主机原有防火墙规则；预留 `eBPF` 接口与 BTF 探测。
- **多模式隧道与 FEC 纠错**：支持直连转发、TLS 加密隧道、以及 **KCP + Reed-Solomon FEC 前向纠错隧道**（默认无加密适合纯海外中转降抖动，可选开启 AES-256 加密）。
- **节点路由探测**：内置独立「路由测试」页面，支持基于 `nexttrace`（以及非 root 降级探测）的 ICMP / TCP / UDP 全链路跳数、ASN、地理位置与耗时可视化。
- **兼容旧版无痛迁移**：`flux-agent` 一键安装脚本会自动检测旧版 `bqlpfy/flux-panel` 的 `gost.service` / `/etc/gost`，备份并平滑接管转发端口。
- **极简多主题界面**：内置 4 套主题风格（极简蓝 / 工业橙 / 暗夜青 / 经典石墨）与亮暗双色模式，支持规则空端口随机分配、批量导入导出、流量配额、兑换码与审计日志。

## 架构概览

```text
+-----------------------------------+          WebSocket (/ws/agent)          +----------------------------------------+
|           flux-panel              | <=====================================> |              flux-agent                |
|  - Embedded React SPA (go:embed)  |   auth / sync_rules / apply / delete    |  Engine Manager:                       |
|  - REST API (/api/v1/*)           |   heartbeat / flow / diagnose / trace   |   1. nftables (Linux netlink DNAT+Masq)|
|  - SQLite (WAL, pure Go)          |                                         |      + tc HTB fwmark rate limiting     |
|  - Script & Agent Binary Server   |                                         |   2. userspace (TCP/UDP/TLS/KCP+FEC)   |
+-----------------------------------+                                         |   3. ebpf (BTF probe + interface stub) |
                                                                              +----------------------------------------+
```

## 一键安装

### 1. 一键安装面板端 (`flux-panel`)

在面板服务器（Linux `x86_64/amd64` 或 `aarch64/arm64`）执行：

```bash
curl -fsSL https://raw.githubusercontent.com/linbeize/flux-panel-ng/main/scripts/install-panel.sh | sudo bash
```

自定义监听端口或卸载：

```bash
# 指定端口安装（默认 8080）
curl -fsSL https://raw.githubusercontent.com/linbeize/flux-panel-ng/main/scripts/install-panel.sh | sudo bash -s -- --port 8080

# 卸载面板（默认保留数据库；加 --purge 可同时清理数据目录）
curl -fsSL https://raw.githubusercontent.com/linbeize/flux-panel-ng/main/scripts/install-panel.sh | sudo bash -s -- --uninstall
```

- 默认安装路径：`/opt/flux-panel`（数据库位于 `/opt/flux-panel/data/flux-panel.db`）
- 安装时会自动同步 `flux-agent-linux-amd64` / `arm64` 到 `/opt/flux-panel/bin/`，供面板直接分发节点程序
- 默认管理员账号密码：`admin` / `admin123`（**登录后请立即修改**）
- 常用运维命令：`systemctl status flux-panel` / `journalctl -u flux-panel -f`

### 2. 一键安装 / 自动迁移节点端 (`flux-agent`)

登录面板进入 **「节点」** 页面新增节点并点击安装图标，复制生成的一键命令在节点服务器执行即可：

```bash
curl -fsSL http://你的面板地址:8080/install-agent.sh | sudo bash -s -- -p http://你的面板地址:8080 -s <节点密钥>
```

> **旧版 Flux 自动迁移**：脚本会自动检测节点上的旧版 `/etc/systemd/system/gost.service` 和 `/etc/gost`，将其备份至 `/etc/flux-agent/legacy-backup-<时间戳>/` 并停用 `gost`，随后由 `flux-agent` 自动接管所有规则（如需保留旧版请追加 `--keep-legacy` 参数）。

一键卸载节点：

```bash
curl -fsSL http://你的面板地址:8080/install-agent.sh | sudo bash -s -- --uninstall
```

## 从源码构建

```bash
# 1. 构建前端并编译当前平台二进制 (bin/flux-panel, bin/flux-agent)
make all

# 2. 交叉编译 Linux x86_64 / ARM64 无 CGO 静态二进制
make linux-amd64
make linux-arm64

# 3. 手动启动
./bin/flux-panel -listen :8080 -db ./data/flux-panel.db
sudo ./bin/flux-agent -panel http://你的面板IP:8080 -secret <节点密钥>
```

## 内核级转发前置条件（Linux）

`flux-agent` 的 `nftables` 引擎通过 Netlink 直接维护独立表 `flux_panel_v4` 与 `flux_panel_v6`，不会干扰宿主机原有防火墙规则，并在安装及应用规则时自动开启：

- `net.ipv4.ip_forward = 1`
- `net.ipv6.conf.all.forwarding = 1`

如需使用内核级端口限速，请确保系统已安装 `iproute2`（提供 `tc` 命令）；如需使用高精度路由可视化，建议在节点安装 `nexttrace`（未安装时会自动降级使用系统 `traceroute` / 内置 TCP 探测）。
