#!/bin/bash
set -euo pipefail

# YiPanel 一行在线安装 / 升级脚本
# 用法:
#   curl -fsSL https://raw.githubusercontent.com/samsamsue/yipanel/main/deploy/get.sh | sudo bash
# 可选环境变量 / 参数:
#   YPANEL_REPO="owner/ypanel"      指定 GitHub 仓库
#   YPANEL_VERSION="v1.0.0"         指定版本（默认 latest）

if [[ $EUID -ne 0 ]]; then
  echo "❌ 请使用 root 或 sudo 运行此安装脚本"
  exit 1
fi

REPO="${YPANEL_REPO:-samsamsue/yipanel}"
VERSION="${YPANEL_VERSION:-latest}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --repo) REPO="$2"; shift 2 ;;
    --version) VERSION="$2"; shift 2 ;;
    *) shift ;;
  esac
done

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "❌ 不支持的 CPU 架构: ${ARCH_RAW}（目前支持 amd64 / arm64）"
    exit 1
    ;;
esac

if [[ "$VERSION" == "latest" ]]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

BIN_NAME="ypanel-linux-${ARCH}"
echo "==> 1. 下载 YiPanel (${BIN_NAME}) 来自 ${REPO} (${VERSION})"
curl -fsSL "${BASE_URL}/${BIN_NAME}" -o "${TMP_DIR}/${BIN_NAME}"
curl -fsSL "${BASE_URL}/SHA256SUMS" -o "${TMP_DIR}/SHA256SUMS" || true
curl -fsSL "${BASE_URL}/install.sh" -o "${TMP_DIR}/install.sh"
curl -fsSL "${BASE_URL}/uninstall.sh" -o "${TMP_DIR}/uninstall.sh"
curl -fsSL "${BASE_URL}/ypanel.service" -o "${TMP_DIR}/ypanel.service"

if [[ -s "${TMP_DIR}/SHA256SUMS" ]] && command -v sha256sum >/dev/null 2>&1; then
  echo "==> 2. 校验 SHA256 完整性"
  (cd "$TMP_DIR" && grep " ${BIN_NAME}$" SHA256SUMS | sha256sum -c -)
fi

chmod +x "${TMP_DIR}/${BIN_NAME}" "${TMP_DIR}/install.sh" "${TMP_DIR}/uninstall.sh"
echo "==> 3. 执行本地安装与 systemd 注册"
bash "${TMP_DIR}/install.sh" "${TMP_DIR}/${BIN_NAME}"
