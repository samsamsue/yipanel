# YiPanel

极简、透明、面向 Docker 与 Caddy 的现代 Linux 服务器面板。  
单二进制部署（~13MB）、零 CGO、仅 2 个直接 Go 依赖、极低内存占用（< 30MB），适合 **1GB–4GB 小内存 VPS** 与个人开发者自建服务。

> **核心理念：文件即配置，安全可退场。**  
> 所有网站反代直接落盘为标准可读的 `Caddyfile`，所有运行环境直接落盘为标准 `docker-compose.yml` + `.env`。即使停止或卸载 YiPanel，你的所有网站、HTTPS 证书与容器依然照常运行。

---

## 核心特性

- **仪表盘实时监控与自动告警**：零依赖采集 Linux CPU、内存、Swap、磁盘与负载；内置后台巡检守护，磁盘/内存超阈值、受管容器异常宕机或 SSL 证书临期时自动去重推送至 7 通道 Webhook。
- **环境工坊（Docker Compose Stacks）**：
  - 自由勾选 PHP、MySQL、Redis、MongoDB、PostgreSQL、Node.js、Python，**多源竞速自动同步官方镜像全版本清单并本地缓存 24 小时**，同时支持输入任意自定义镜像标签；
  - 支持直接导入任意已有 `docker-compose.yml` + `.env` 纳入统一编排，支持独立纯数据库栈；
  - 内置宿主机内存预算防 OOM、数据库默认仅绑 `127.0.0.1`、容器日志轮转、国内/海外源一键切换与全页多文件在线编辑。
- **站点管理（Caddy 2 原生驱动）**：
  - 语言无关的 3 种正交接入模式：**环境栈应用**、**静态网站**、**自定义反代**（编辑时默认锁定接入方式防误切）；
  - 支持多路径前缀反代（`handle_path` 去前缀）、自定义请求头、超时控制、上传体积上限、SSE 流式响应（`flush_interval -1`）、自动回环重写（`host.docker.internal`）及自定义非 80/443 监听端口自动同步；
  - 支持 ACME 自动 HTTPS、DNS-01 泛域名（Cloudflare / 阿里云 DNS / 腾讯云 DNSPod）与**自定义 SSL 证书上传/校验/多站点复用**；保存前 `/adapt` 校验，`/load` 零停机热重载，失败自动回滚。
- **Git 自动部署（类 Vercel 体验）**：
  - 支持 GitHub OAuth Device Flow 免回调域名授权，串行构建防 OOM，支持 Monorepo 子目录、自定义内存上限、持久化卷挂载、零 Dockerfile 蓝绿切换与秒级回滚。
- **容器、终端与镜像管理**：
  - 宿主机全部 Docker 容器启停/重启/删除、实时 SSE 日志流、**容器在线交互终端（SSE 流式执行 + 持久 `cwd` + 命令历史 + 快捷指令）**；
  - 本地镜像占用统计、关联容器标注、SSE 实时拉取与悬空/未使用镜像一键清理。
- **多库管理、目录增量备份与远程存储**：
  - 自动发现环境栈数据库，支持同实例内**新建多业务库与隔离授权账号**、在线改密、单库备份/恢复；
  - 支持任意指定目录的全量与**文件级增量备份链**（备份前目录预扫描、Dry-Run 预估变更、归档内容透视与单文件提取、按时间点精确镜像回滚及链式删除保护）；
  - 纯 Go 零重型 SDK 原生支持 **S3 兼容对象存储**（R2/AWS/OSS/COS/MinIO）、**WebDAV**、**SFTP** 与本地挂载盘，支持在线浏览、上传下载与流式直连恢复。
- **告警中心（7 通道 Webhook）**：支持通用 JSON（HMAC-SHA256）、飞书、钉钉、企业微信、Slack、Discord 与 Telegram Bot，覆盖资源告警、容器宕机、证书到期、备份/存储/Cron/部署异常。
- **防火墙与监听端口视图**：自动识别 UFW / firewalld 规则与宿主机全部 TCP/UDP 实时监听端口（高亮对外暴露与业务端口），内置防锁死保护（禁止封禁 SSH 22 及面板端口）。
- **沙箱文件管理与计划任务**：受管目录在线编辑（`Ctrl+S`）、ZipSlip 安全解压、`www-data` 权限修正；内置 5 段 Cron 调度器。
- **纵深安全与迁移能力**：
  - **面板专属 HTTPS 域名一键绑定**、**TOTP 二次验证 (2FA)**（纯本地离线二维码 + 8 个一次性恢复码）、隐藏安全入口（`/_yp_xxxx/`）、Argon2id 密码哈希、登录防爆破限流、CSRF 校验、AES-256-GCM 凭据加密与审计日志；
  - **面板配置迁移快照**：SQLite `VACUUM INTO` 在线一致热备导出/恢复（含加密密钥、站点、证书与环境栈编排），以及安全退场/零残留双模式一键卸载。
---

## 快速安装

### 方式一：一行在线安装（推荐，发布 Release 后使用）

```bash
curl -fsSL https://raw.githubusercontent.com/samsamsue/yipanel/main/deploy/get.sh | sudo YPANEL_REPO="samsamsue/yipanel" bash
```

### 方式二：源码编译安装

需要 Go 1.23+ 与 Node.js 20+ / pnpm：

```bash
git clone https://github.com/samsamsue/yipanel.git
cd ypanel
make build
sudo bash deploy/install.sh ./bin/ypanel-linux-amd64
```

### 本地开发运行

```bash
# 编译前端并启动本地开发实例（避开宿主机 80/443 可传自定义端口）
cd web && pnpm install && pnpm run build && cd ..
go build -o bin/ypanel ./cmd/ypanel
./bin/ypanel -listen 0.0.0.0:8090 -data ./.ypanel-dev -caddy-http-port 8080 -caddy-https-port 8443
```

---

## 一键卸载

支持在 Web 面板「系统设置 → 维护与卸载」中操作，或直接执行命令行：

```bash
# 安全退场：仅卸载面板程序，保留全部网站、Caddy 配置与运行中容器
sudo /opt/ypanel/uninstall.sh --keep

# 彻底清除：停止移除所有 ypanel-* 受管容器及 /opt/ypanel 目录
sudo /opt/ypanel/uninstall.sh --purge
```

---

## 技术栈

- **后端**：Go 1.24 · `net/http` · 纯 Go SQLite（`modernc.org/sqlite`，零 CGO）· Argon2id · AES-256-GCM
- **前端**：Vue 3 · TypeScript · Vue Router 4 · Tailwind CSS v4 · Lucide Icons（`//go:embed` 静态嵌入）
- **网关与运行时**：Caddy 2 Admin API · Docker Engine Unix Socket REST API · Docker Compose v2

## License

[MIT](./LICENSE)
