#!/bin/bash
set -euo pipefail

# YiPanel Linux 一键卸载脚本
# 用法:
#   sudo /opt/ypanel/uninstall.sh            # 交互选择：仅卸载面板（保留网站与容器）或彻底清除
#   sudo /opt/ypanel/uninstall.sh --keep     # 非交互：仅卸载面板，网站与 Caddy 照常运行
#   sudo /opt/ypanel/uninstall.sh --purge -y # 非交互：彻底清除面板、受管容器及 /opt/ypanel 全部数据

if [[ $EUID -ne 0 ]]; then
  echo "请使用 root / sudo 运行此脚本"
  exit 1
fi

INSTALL_DIR="/opt/ypanel"
MODE=""
AUTO_YES=0

for arg in "$@"; do
  case "$arg" in
    --keep|--keep-data) MODE="keep" ;;
    --purge) MODE="purge" ;;
    -y|--yes) AUTO_YES=1 ;;
    -h|--help)
      echo "用法: sudo $0 [--keep | --purge] [-y]"
      echo "  --keep   仅卸载 YiPanel 面板程序，保留网站文件、Caddy 配置及运行中容器（推荐）"
      echo "  --purge  彻底清除 YiPanel、受管容器 (ypanel-caddy/ypanel-php*) 及 /opt/ypanel 目录"
      exit 0
      ;;
  esac
done

if [[ -z "$MODE" ]]; then
  echo "=========================================="
  echo "         YiPanel 一键卸载向导"
  echo "=========================================="
  echo "1) 仅卸载面板程序（保留网站文件、Caddy 配置与运行中容器，网站不受影响）"
  echo "2) 彻底卸载并清除全部数据（停止删除 ypanel-caddy/ypanel-php* 容器与 /opt/ypanel）"
  echo "0) 取消退出"
  echo ""
  read -r -p "请选择 [1/2/0]（默认 1）: " choice
  case "${choice:-1}" in
    1) MODE="keep" ;;
    2) MODE="purge" ;;
    *) echo "已取消卸载。"; exit 0 ;;
  esac
fi

if [[ "$MODE" == "purge" && "$AUTO_YES" -ne 1 ]]; then
  echo ""
  echo "⚠️  警告：彻底卸载将删除 ${INSTALL_DIR}（含 www/ 网站代码、caddy/ 配置与证书）以及 ypanel-* 受管容器！"
  read -r -p "请输入 DELETE 确认彻底清除: " confirm
  if [[ "$confirm" != "DELETE" ]]; then
    echo "确认词不匹配，已取消。"
    exit 1
  fi
fi

echo "==> 1. 停止并移除 systemd 服务"
if systemctl list-unit-files | grep -q '^ypanel\.service'; then
  systemctl disable --now ypanel 2>/dev/null || true
fi
rm -f /etc/systemd/system/ypanel.service
systemctl daemon-reload 2>/dev/null || true

if [[ "$MODE" == "keep" ]]; then
  echo "==> 2. 清理面板程序与面板元数据（保留网站与 Caddy）"
  rm -rf "${INSTALL_DIR}/bin" "${INSTALL_DIR}/data" "${INSTALL_DIR}/ypanel.env" "${INSTALL_DIR}/uninstall.sh"
  echo ""
  echo "✅ YiPanel 面板已安全卸载！"
  echo "   以下内容已完整保留，你的网站与自动 HTTPS 将继续正常运行："
  echo "   - 网站代码目录 : ${INSTALL_DIR}/www"
  echo "   - Caddy 配置   : ${INSTALL_DIR}/caddy"
  echo "   - 运行时配置   : ${INSTALL_DIR}/runtime"
  exit 0
fi

echo "==> 2. 停止并移除 YiPanel 受管容器（不影响你其他 Docker 容器）"
if command -v docker >/dev/null 2>&1; then
  for c in $(docker ps -a --format '{{.Names}}' | grep '^ypanel-' || true); do
    echo "   移除受管容器: $c"
    docker rm -f "$c" >/dev/null 2>&1 || true
  done
  if docker network ls --format '{{.Name}}' | grep -qx 'ypanel-net'; then
    echo "   移除网络: ypanel-net"
    docker network rm ypanel-net >/dev/null 2>&1 || true
  fi
fi

echo "==> 3. 删除 ${INSTALL_DIR} 目录"
rm -rf "${INSTALL_DIR}"

echo ""
echo "✅ YiPanel 已彻底卸载，系统零残留。"
