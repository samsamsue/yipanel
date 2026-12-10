#!/bin/bash
set -euo pipefail

# YiPanel Linux 一键安装 / 原地无感升级脚本
# 用法: sudo ./install.sh [二进制路径，默认 ./ypanel-linux-amd64]

if [[ $EUID -ne 0 ]]; then
  echo "请使用 root / sudo 运行此脚本"
  exit 1
fi

BIN_SRC="${1:-./ypanel-linux-amd64}"
INSTALL_DIR="/opt/ypanel"
TARGET_BIN="${INSTALL_DIR}/bin/ypanel"
IS_UPGRADE=0

if [[ ! -f "$BIN_SRC" ]]; then
  echo "❌ 未找到二进制文件: $BIN_SRC"
  echo "请先在开发机运行: make build-linux"
  exit 1
fi

if [[ -f "$TARGET_BIN" ]]; then
  IS_UPGRADE=1
  echo "==> 检测到已安装 YiPanel，进入原地无缝升级模式（不影响 Caddy 与任何业务容器）"
fi

echo "==> 1. 初始化目录 ${INSTALL_DIR}"
mkdir -p "${INSTALL_DIR}"/{bin,data,backups,caddy/sites,caddy/certs,caddy/data,caddy/logs,runtime,www}

# 升级前自动备份旧二进制与 SQLite 数据库
if [[ "$IS_UPGRADE" -eq 1 ]]; then
  cp -f "$TARGET_BIN" "${TARGET_BIN}.prev"
  if [[ -f "${INSTALL_DIR}/data/ypanel.db" ]]; then
    TS="$(date +%Y%m%d-%H%M%S)"
    cp -f "${INSTALL_DIR}/data/ypanel.db" "${INSTALL_DIR}/backups/pre-upgrade-${TS}.db" || true
  fi
fi

# 同目录原子替换二进制，避免覆盖正在执行的进程映像出错
install -m 0755 "$BIN_SRC" "${TARGET_BIN}.new"
mv -f "${TARGET_BIN}.new" "$TARGET_BIN"

if [[ -f "$(dirname "$0")/uninstall.sh" ]]; then
  install -m 0755 "$(dirname "$0")/uninstall.sh" "${INSTALL_DIR}/uninstall.sh"
fi

if [[ ! -f "${INSTALL_DIR}/ypanel.env" ]]; then
  RAND_ENTRANCE="/_yp_$(openssl rand -hex 4 2>/dev/null || od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
  cat <<ENVEOF > "${INSTALL_DIR}/ypanel.env"
YPANEL_LISTEN=127.0.0.1:8090
YPANEL_DATA_DIR=${INSTALL_DIR}
YPANEL_CADDY_ADMIN=http://127.0.0.1:2019
YPANEL_DOCKER_SOCK=/var/run/docker.sock
YPANEL_ENTRANCE=${RAND_ENTRANCE}
ENVEOF
  chmod 0600 "${INSTALL_DIR}/ypanel.env"
fi

echo "==> 2. 更新并重启 systemd 服务"
if [[ -f "$(dirname "$0")/ypanel.service" ]]; then
  cp -f "$(dirname "$0")/ypanel.service" /etc/systemd/system/ypanel.service
fi
systemctl daemon-reload
systemctl enable ypanel
systemctl restart ypanel

# 启动健康校验：升级后若启动异常自动回滚旧版
sleep 2
if ! systemctl is-active --quiet ypanel; then
  echo "❌ 新版 YiPanel 启动失败！"
  journalctl -u ypanel -n 20 --no-pager || true
  if [[ "$IS_UPGRADE" -eq 1 && -f "${TARGET_BIN}.prev" ]]; then
    echo "↩️  正在自动回滚至升级前版本..."
    cp -f "${TARGET_BIN}.prev" "$TARGET_BIN"
    chmod 0755 "$TARGET_BIN"
    systemctl restart ypanel || true
  fi
  exit 1
fi

source "${INSTALL_DIR}/ypanel.env"
echo ""
if [[ "$IS_UPGRADE" -eq 1 ]]; then
  echo "✅ YiPanel 原地升级完成！所有站点、容器与配置均完整保留。"
else
  echo "✅ YiPanel 安装完成！"
fi
echo "   监听地址 : http://${YPANEL_LISTEN}${YPANEL_ENTRANCE}/"
echo "   数据目录 : ${INSTALL_DIR}"
echo ""
echo "💡 推荐通过 SSH 隧道安全访问（或通过面板内绑定专属域名走 HTTPS）："
echo "   ssh -N -L 8090:127.0.0.1:8090 <你的服务器>"
echo "   然后浏览器打开: http://127.0.0.1:8090${YPANEL_ENTRANCE}/"
echo ""
echo "📦 一键卸载命令（支持保留网站仅卸面板，或彻底零残留清除）："
echo "   sudo ${INSTALL_DIR}/uninstall.sh"
