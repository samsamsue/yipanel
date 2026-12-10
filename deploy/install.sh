#!/bin/bash
set -euo pipefail

# YiPanel Linux 一键安装脚本
# 用法: sudo ./install.sh [二进制路径，默认 ./ypanel-linux-amd64]

if [[ $EUID -ne 0 ]]; then
  echo "请使用 root / sudo 运行此脚本"
  exit 1
fi

BIN_SRC="${1:-./ypanel-linux-amd64}"
INSTALL_DIR="/opt/ypanel"

if [[ ! -f "$BIN_SRC" ]]; then
  echo "❌ 未找到二进制文件: $BIN_SRC"
  echo "请先在开发机运行: make build-linux"
  exit 1
fi

echo "==> 1. 初始化目录 ${INSTALL_DIR}"
mkdir -p "${INSTALL_DIR}"/{bin,data,caddy/sites,caddy/certs,caddy/data,caddy/logs,runtime,www}

install -m 0755 "$BIN_SRC" "${INSTALL_DIR}/bin/ypanel"
if [[ -f "$(dirname "$0")/uninstall.sh" ]]; then
  install -m 0755 "$(dirname "$0")/uninstall.sh" "${INSTALL_DIR}/uninstall.sh"
fi

if [[ ! -f "${INSTALL_DIR}/ypanel.env" ]]; then
  RAND_ENTRANCE="/_yp_$(tr -dc 'a-z0-9' </dev/urandom | head -c 8)"
  cat <<EOF > "${INSTALL_DIR}/ypanel.env"
YPANEL_LISTEN=127.0.0.1:8090
YPANEL_DATA_DIR=${INSTALL_DIR}
YPANEL_CADDY_ADMIN=http://127.0.0.1:2019
YPANEL_DOCKER_SOCK=/var/run/docker.sock
YPANEL_ENTRANCE=${RAND_ENTRANCE}
EOF
  chmod 0600 "${INSTALL_DIR}/ypanel.env"
fi

echo "==> 2. 安装 systemd 服务"
cp -f "$(dirname "$0")/ypanel.service" /etc/systemd/system/ypanel.service
systemctl daemon-reload
systemctl enable --now ypanel

source "${INSTALL_DIR}/ypanel.env"
echo ""
echo "✅ YiPanel 安装完成！"
echo "   监听地址 : http://${YPANEL_LISTEN}${YPANEL_ENTRANCE}/"
echo "   数据目录 : ${INSTALL_DIR}"
echo ""
echo "💡 推荐通过 SSH 隧道安全访问（或通过 Caddy 绑定域名走 HTTPS）："
echo "   ssh -N -L 8090:127.0.0.1:8090 <你的服务器>"
echo "   然后浏览器打开: http://127.0.0.1:8090${YPANEL_ENTRANCE}/"
echo ""
echo "📦 一键卸载命令（支持保留网站仅卸面板，或彻底零残留清除）："
echo "   sudo ${INSTALL_DIR}/uninstall.sh"
