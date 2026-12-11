#!/usr/bin/env bash
set -euo pipefail

PORT="8080"
INSTALL_DIR="/opt/flux-panel"
VERSION="latest"
UNINSTALL=0
PURGE=0
REPO="linbeize/flux-panel-ng"

usage() {
  cat <<'EOF'
Flux Panel NG 一键安装脚本

用法:
  install-panel.sh [选项]

选项:
      --port <port>       面板监听端口 (默认: 8080)
      --dir <path>        安装目录 (默认: /opt/flux-panel)
      --version <tag>     指定发布版本，例如 v1.0.0 (默认: latest)
      --uninstall         卸载 flux-panel 服务与二进制 (默认保留数据库)
      --purge             配合 --uninstall 使用，同时删除数据目录
  -h, --help              显示此帮助信息
EOF
}

log()  { printf '\033[1;34m[flux-panel]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[flux-panel]\033[0m %s\n' "$*"; }
err()  { printf '\033[1;31m[flux-panel]\033[0m %s\n' "$*" >&2; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --port)
      PORT="${2:-}"
      shift 2
      ;;
    --dir)
      INSTALL_DIR="${2:-}"
      shift 2
      ;;
    --version)
      VERSION="${2:-}"
      shift 2
      ;;
    --uninstall)
      UNINSTALL=1
      shift
      ;;
    --purge)
      PURGE=1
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
  log "正在卸载 flux-panel..."
  systemctl stop flux-panel >/dev/null 2>&1 || true
  systemctl disable flux-panel >/dev/null 2>&1 || true
  rm -f /etc/systemd/system/flux-panel.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  rm -f "${INSTALL_DIR}/flux-panel"
  rm -rf "${INSTALL_DIR}/bin"
  if [[ "${PURGE}" -eq 1 ]]; then
    rm -rf "${INSTALL_DIR}"
    log "已彻底删除安装目录及数据库 (${INSTALL_DIR})。"
  else
    log "已卸载服务与二进制文件 (数据库保留在 ${INSTALL_DIR}/data)。"
  fi
  exit 0
fi

if [[ "$(uname -s)" != "Linux" ]]; then
  err "当前一键安装脚本仅支持 Linux (检测到: $(uname -s))"
  exit 1
fi

if ! [[ "${PORT}" =~ ^[0-9]+$ ]] || [[ "${PORT}" -lt 1 ]] || [[ "${PORT}" -gt 65535 ]]; then
  err "无效端口: ${PORT}"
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

if [[ "${VERSION}" == "latest" ]]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi

download_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --connect-timeout 15 -o "${dest}" "${url}"
  elif command -v wget >/dev/null 2>&1; then
    wget -O "${dest}" "${url}"
  else
    err "未找到 curl 或 wget，无法下载文件。"
    exit 1
  fi
}

mkdir -p "${INSTALL_DIR}/bin" "${INSTALL_DIR}/data"

log "正在下载 flux-panel (${ARCH}) from ${BASE_URL}..."
TMP_PANEL="${INSTALL_DIR}/flux-panel.tmp"
download_file "${BASE_URL}/flux-panel-linux-${ARCH}" "${TMP_PANEL}"
if [[ ! -s "${TMP_PANEL}" ]]; then
  rm -f "${TMP_PANEL}"
  err "下载的 flux-panel 二进制为空。"
  exit 1
fi
chmod +x "${TMP_PANEL}"

if command -v systemctl >/dev/null 2>&1; then
  systemctl stop flux-panel >/dev/null 2>&1 || true
fi
mv -f "${TMP_PANEL}" "${INSTALL_DIR}/flux-panel"

# 预置全架构 flux-agent 二进制，使面板的一键安装脚本 /downloads/ 开箱即用
for AGENT_ARCH in amd64 arm64; do
  AGENT_FILE="flux-agent-linux-${AGENT_ARCH}"
  TMP_AGENT="${INSTALL_DIR}/bin/${AGENT_FILE}.tmp"
  log "正在同步节点二进制 ${AGENT_FILE}..."
  if download_file "${BASE_URL}/${AGENT_FILE}" "${TMP_AGENT}" && [[ -s "${TMP_AGENT}" ]]; then
    chmod +x "${TMP_AGENT}"
    mv -f "${TMP_AGENT}" "${INSTALL_DIR}/bin/${AGENT_FILE}"
  else
    rm -f "${TMP_AGENT}"
    warn "未能下载 ${AGENT_FILE} (不影响面板启动，可稍后手动放入 ${INSTALL_DIR}/bin/)"
  fi
done

log "写入 systemd 服务 (/etc/systemd/system/flux-panel.service)..."
cat > /etc/systemd/system/flux-panel.service <<EOF
[Unit]
Description=Flux Panel NG
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
LimitNOFILE=1048576
ExecStart=${INSTALL_DIR}/flux-panel -listen :${PORT} -db ${INSTALL_DIR}/data/flux-panel.db
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now flux-panel

sleep 1
if systemctl is-active --quiet flux-panel; then
  log "flux-panel 已启动成功！"
else
  err "flux-panel 启动失败，请查看日志: journalctl -u flux-panel -n 50 --no-pager"
  exit 1
fi

SERVER_IP="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
if [[ -z "${SERVER_IP}" ]]; then
  SERVER_IP="<服务器IP>"
fi

log "================================================"
log "访问地址: http://${SERVER_IP}:${PORT}"
log "默认账号: admin / admin123 (登录后请立即修改密码)"
log "查看日志: journalctl -u flux-panel -f"
log "================================================"
