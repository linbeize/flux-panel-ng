#!/usr/bin/env bash
set -euo pipefail

PANEL_URL=""
SECRET=""
BINARY_URL=""
KEEP_LEGACY=0
SKIP_NEXTTRACE=0
UNINSTALL=0

usage() {
  cat <<'EOF'
Flux Agent 一键安装与旧版迁移脚本

用法:
  install-agent.sh -p <PANEL_URL> -s <SECRET> [选项]
  install-agent.sh --uninstall

选项:
  -p, --panel <url>       面板地址，例如 https://panel.example.com
  -s, --secret <secret>   节点密钥 (未传入时，若检测到旧版 /etc/gost/config.json 会尝试自动读取)
      --binary-url <url>  自定义 flux-agent 二进制下载地址 (默认从面板 /downloads/ 拉取)
      --keep-legacy       保留旧版 gost.service 与 /etc/gost，不自动迁移停用
      --no-nexttrace      跳过自动安装 nexttrace
      --uninstall         卸载 flux-agent 服务与二进制文件
  -h, --help              显示此帮助信息
EOF
}

log()  { printf '\033[1;34m[flux-agent]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[flux-agent]\033[0m %s\n' "$*"; }
err()  { printf '\033[1;31m[flux-agent]\033[0m %s\n' "$*" >&2; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    -p|--panel)
      PANEL_URL="${2:-}"
      shift 2
      ;;
    -s|--secret)
      SECRET="${2:-}"
      shift 2
      ;;
    --binary-url)
      BINARY_URL="${2:-}"
      shift 2
      ;;
    --keep-legacy)
      KEEP_LEGACY=1
      shift
      ;;
    --no-nexttrace)
      SKIP_NEXTTRACE=1
      shift
      ;;
    --uninstall)
      UNINSTALL=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      err "未知参数: $1"
      usage
      exit 1
      ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  err "请使用 root 权限运行 (例如 sudo bash ...)"
  exit 1
fi

if [[ "${UNINSTALL}" -eq 1 ]]; then
  log "正在卸载 flux-agent..."
  systemctl stop flux-agent >/dev/null 2>&1 || true
  systemctl disable flux-agent >/dev/null 2>&1 || true
  rm -f /etc/systemd/system/flux-agent.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  rm -f /usr/local/bin/flux-agent
  log "flux-agent 已卸载完成。"
  exit 0
fi

if [[ "$(uname -s)" != "Linux" ]]; then
  err "当前一键安装脚本仅支持 Linux (检测到: $(uname -s))"
  exit 1
fi

RAW_ARCH="$(uname -m)"
case "${RAW_ARCH}" in
  x86_64|amd64)
    ARCH="amd64"
    ;;
  aarch64|arm64)
    ARCH="arm64"
    ;;
  *)
    err "不支持的 CPU 架构: ${RAW_ARCH} (支持 x86_64/amd64, aarch64/arm64)"
    exit 1
    ;;
esac

# --- 检测并迁移旧版 bqlpfy/flux-panel (gost.service / /etc/gost) ---
LEGACY_FOUND=0
if [[ -f /etc/systemd/system/gost.service ]] || [[ -d /etc/gost ]]; then
  LEGACY_FOUND=1
elif command -v systemctl >/dev/null 2>&1 && systemctl list-unit-files 2>/dev/null | grep -q '^gost\.service'; then
  LEGACY_FOUND=1
fi

if [[ "${LEGACY_FOUND}" -eq 1 ]]; then
  if [[ "${KEEP_LEGACY}" -eq 1 ]]; then
    warn "检测到旧版 Flux (gost.service / /etc/gost)，已指定 --keep-legacy，跳过自动迁移。"
  else
    log "检测到旧版 Flux (gost.service / /etc/gost)，开始自动备份并迁移..."

    if [[ -z "${SECRET}" ]] && [[ -f /etc/gost/config.json ]]; then
      LEGACY_SECRET="$(sed -n 's/.*"secret"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' /etc/gost/config.json | head -n 1 || true)"
      if [[ -n "${LEGACY_SECRET}" ]]; then
        SECRET="${LEGACY_SECRET}"
        log "已从 /etc/gost/config.json 自动读取节点 secret。"
      fi
    fi

    BACKUP_DIR="/etc/flux-agent/legacy-backup-$(date +%Y%m%d-%H%M%S)"
    mkdir -p "${BACKUP_DIR}"
    if [[ -d /etc/gost ]]; then
      cp -a /etc/gost "${BACKUP_DIR}/gost"
    fi
    if [[ -f /etc/systemd/system/gost.service ]]; then
      cp -a /etc/systemd/system/gost.service "${BACKUP_DIR}/gost.service"
    fi
    log "旧版配置已备份至: ${BACKUP_DIR}"

    if command -v systemctl >/dev/null 2>&1; then
      systemctl stop gost >/dev/null 2>&1 || true
      systemctl disable gost >/dev/null 2>&1 || true
      rm -f /etc/systemd/system/gost.service
      systemctl daemon-reload >/dev/null 2>&1 || true
    fi
    pkill -f '/etc/gost/gost' >/dev/null 2>&1 || true
    log "已停止并移除旧版 gost 服务，后续规则将由 flux-agent 自动下发接管。"
  fi
fi

if [[ -z "${PANEL_URL}" ]] || [[ -z "${SECRET}" ]]; then
  err "缺少必要参数: 必须提供 -p <PANEL_URL> 和 -s <SECRET>"
  usage
  exit 1
fi

PANEL_URL="${PANEL_URL%/}"
if [[ -z "${BINARY_URL}" ]]; then
  BINARY_URL="${PANEL_URL}/downloads/flux-agent-linux-${ARCH}"
fi

# --- 开启内核转发参数 ---
log "配置内核转发参数 (/etc/sysctl.d/99-flux-agent.conf)..."
mkdir -p /etc/sysctl.d
cat > /etc/sysctl.d/99-flux-agent.conf <<'EOF'
net.ipv4.ip_forward = 1
net.ipv6.conf.all.accept_ra = 2
net.ipv6.conf.default.accept_ra = 2
net.ipv6.conf.all.forwarding = 1
EOF
sysctl --system >/dev/null 2>&1 || sysctl -p /etc/sysctl.d/99-flux-agent.conf >/dev/null 2>&1 || true

# --- 下载并安装 flux-agent ---
log "正在下载 flux-agent (${ARCH}): ${BINARY_URL}"
TMP_BIN="/usr/local/bin/flux-agent.tmp"
if command -v curl >/dev/null 2>&1; then
  curl -fL --retry 3 --connect-timeout 10 -o "${TMP_BIN}" "${BINARY_URL}"
elif command -v wget >/dev/null 2>&1; then
  wget -O "${TMP_BIN}" "${BINARY_URL}"
else
  err "未找到 curl 或 wget，无法下载二进制文件。"
  exit 1
fi

if [[ ! -s "${TMP_BIN}" ]]; then
  rm -f "${TMP_BIN}"
  err "下载的 flux-agent 二进制为空，请检查面板 downloads 目录是否已放置 flux-agent-linux-${ARCH}"
  exit 1
fi

chmod +x "${TMP_BIN}"
if command -v systemctl >/dev/null 2>&1; then
  systemctl stop flux-agent >/dev/null 2>&1 || true
fi
mv -f "${TMP_BIN}" /usr/local/bin/flux-agent

# --- 写入 Systemd 服务 ---
log "注册 systemd 服务 (/etc/systemd/system/flux-agent.service)..."
cat > /etc/systemd/system/flux-agent.service <<EOF
[Unit]
Description=Flux Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
LimitNOFILE=1048576
ExecStart=/usr/local/bin/flux-agent -panel ${PANEL_URL} -secret ${SECRET}
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now flux-agent

sleep 1
if systemctl is-active --quiet flux-agent; then
  log "flux-agent 已启动并运行正常！"
else
  err "flux-agent 启动失败，请查看日志: journalctl -u flux-agent -n 50 --no-pager"
  exit 1
fi

if [[ "${SKIP_NEXTTRACE}" -eq 0 ]] && ! command -v nexttrace >/dev/null 2>&1; then
  log "未检测到 nexttrace，正在自动安装（失败不影响转发服务）..."
  if command -v curl >/dev/null 2>&1; then
    (curl -fsSL --connect-timeout 10 --max-time 60 https://nxtrace.org/nt | bash) || warn "nexttrace 自动安装失败，将保留内置降级路由探测。"
  elif command -v wget >/dev/null 2>&1; then
    (wget -qO- --timeout=15 https://nxtrace.org/nt | bash) || warn "nexttrace 自动安装失败，将保留内置降级路由探测。"
  fi
fi

CAP_NFT="未检测到 (将使用用户态转发)"
CAP_TC="未检测到"
CAP_NT="未安装 (路由测试将用内置降级探测)"
command -v nft >/dev/null 2>&1 && CAP_NFT="就绪"
command -v tc >/dev/null 2>&1 && CAP_TC="就绪"
command -v nexttrace >/dev/null 2>&1 && CAP_NT="就绪"

log "环境探测: nftables=${CAP_NFT} | tc=${CAP_TC} | nexttrace=${CAP_NT}"
log "常用命令: journalctl -u flux-agent -f"
