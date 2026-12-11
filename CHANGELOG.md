# Changelog

All notable changes to **YiPanel** will be documented in this file.

## [1.0.2] - 2026-12-11
### Added
- **计划任务独立调度时区与下次执行时间预览**：内置 `time/tzdata`，可在「系统设置 · 常规与镜像源」一键指定计划任务调度时区（如 `Asia/Shanghai`、`UTC` 等，海外 VPS 无需改宿主机时区即可按北京时间准点执行）；「计划任务」页面实时展示调度器当前时间、时区与每条任务的下次预计执行时间。

## [1.0.1] - 2026-12-10
### Added
- **防火墙管理增强（`/#/firewall`）**：新增宿主机 UFW / firewalld 一键启用/停用开关（启用前自动放行 SSH 22、Caddy 80/443、面板端口及 Docker 桥接网段 `172.16.0.0/12`，防止误断反代或锁死 SSH）、监听端口表一键放行/封禁快捷按钮与未安装 UFW 时的安装指引。

### Fixed
- **环境工坊 PHP-FPM 环境变量透传**：自动写入 `clear_env = no` 并向同栈 PHP / Node.js / Python 应用容器透传带栈名隔离的数据库与 Redis 连接变量。
- **安装脚本兼容修复**：修复 Debian/Ubuntu `pipefail` 下随机安全入口生成的 SIGPIPE 问题。

## [1.0.0] - 2026-12-10
### Added
- **TOTP 二次验证（2FA）**：纯 Go RFC 6238 实现 + 离线本地二维码生成 + 8 个一次性应急恢复码，密钥以 AES-256-GCM 静态加密存储。
- **面板专属 HTTPS 域名绑定**：在「系统设置 · 安全与账号」填入域名即可由 Caddy 自动签发证书并反代面板（支持 SSE 流式传输）。
- **宿主机资源 / 容器宕机 / 证书到期自动巡检告警**：每 60 秒低开销巡检，支持磁盘/内存阈值、容器异常停止监测（手动停止不误报）、证书临期预警与冷却去重，无缝接入 7 通道 Webhook。
- **自定义 SSL 证书上传与多站点复用（`/#/certs/upload`）**：提交时自动校验 X.509 证书链与私钥匹配并解析到期时间，站点编辑页可直接下拉复用。
- **容器在线交互终端（`/#/containers/:id/terminal`）**：基于 SSE 实时流式执行 `docker exec`，支持持久工作目录（`cd`）、命令历史、快捷指令、中止执行与操作审计。
- **宿主机防火墙与监听端口视图（`/#/firewall`）**：自动识别 UFW / firewalld 规则与实时 TCP/UDP 监听端口，关联站点反代端口，内置 SSH (22) 与面板端口防锁死保护。
- **面板内一键在线升级与自动回滚（`/#/settings/danger`）**：自动检测 GitHub Releases 新版本，下载后校验 `SHA256SUMS` 与 ELF 文件头，升级前自动热备 SQLite 与旧版二进制，脱离 cgroup 平滑重启，失败自动回滚；同步升级 `deploy/install.sh` 支持原地无感升级。
- **面板配置迁移快照（导出与一键恢复）**：通过 SQLite `VACUUM INTO` 热备份与原子热切恢复，轻松跨 VPS 迁移面板配置，恢复前自动留存安全回滚快照。
- **环境工坊多版本缓存（24 小时）**：多源竞速同步 7 大官方镜像标签并落盘缓存，支持一键刷新与自定义镜像标签；支持自定义 `docker-compose.yml` 导入。
- **多数据库与独立业务库管理（`/#/databases/new`、`/#/databases/:stack/:type`）**：同一数据库实例内快速新建隔离库与专属授权账号。
- **指定目录增量备份与快照链管理（`/#/backups/incremental`）**：目录预扫描、Dry-Run 变更预估、归档内容透视与单文件提取、按时间点精确镜像回滚。
- **高级反向代理与 Git 部署灵活性**：路径去前缀（`handle_path`）、自定义请求头、超时与上传大小限制、SSE 流式刷新、非 80/443 自定义反代端口自动同步、Monorepo 与持久化卷挂载。

### Changed
- **前端路由全面按需懒加载**：首屏 JS 体积由 543 KB 降至 144 KB（gzip 仅 51.8 KB），消除大包警告。
- **站点编辑接入方式锁定保护**：编辑已有站点时默认锁定接入类型，避免误切覆盖配置。

## [0.5.0]
- 新增 **远程存储管理 (`/#/storage`)**：纯 Go SigV4 S3 兼容存储、WebDAV、SFTP 与本地扩展目录驱动，支持测试连接、在线浏览/下载/上传/删除及远程流式恢复数据库
- 增强 **数据库与计划任务备份**：手动备份与定时 `db_backup` / `site_backup` 均支持指定本地或远程存储目标、本地副本开关与远端滚动清理
- 新增 **告警与 Webhook 中心 (`/#/settings/notifications`)**：支持通用 JSON (HMAC)、飞书、钉钉、企业微信、Slack、Discord、Telegram，备份失败/远程存储异常/计划任务失败自动触发并保留投递日志
 - 2026-12-10
### Added
- **宿主机实时监控**：零依赖采集 Linux CPU、内存、Swap、磁盘、系统负载与运行时间，仪表盘支持 5 秒自动刷新。
- **沙箱文件管理**：安全受管目录浏览（`www/`、`stacks/`、`apps/`、`backups/`），支持全页在线代码编辑（`Ctrl+S`）、上传、ZipSlip 防护解压与一键 `www-data` 可写权限。
- **数据库快捷运维与备份**：自动发现环境栈内 MySQL / PostgreSQL / MongoDB / Redis，支持一键复制 DSN/密码、导出备份、下载、上传导入 SQL、回滚恢复与自动保留份数。
- **内置计划任务（Cron）**：纯 Go 5 段 Cron 调度器，支持定时数据库备份、HTTP URL 触发、Shell 脚本与 Docker 镜像清理，支持立即执行与日志回显。
- **Docker 镜像管理（`/#/images`）**：本地镜像空间统计、关联容器使用状态标注、SSE 实时拉取、单镜像删除与一键清理悬空/未使用镜像。
- **单容器全生命周期控制**：支持全部 Docker 容器的启动、停止、重启、删除与 SSE 实时日志流。
- **环境栈多文件在线编辑**：全页编辑 `docker-compose.yml`、`.env`、`Dockerfile`、`www.conf`、`custom.ini` 等全部栈内文件。
- **完整 DNS-01 凭据与 Caddy 重建**：新增阿里云 DNS、腾讯云 DNSPod 凭据及一键重建 Caddy 加载最新凭据。
- **安全加固**：敏感凭据采用本地密钥 **AES-256-GCM 静态加密**落库，新增同源 **CSRF 校验**与端到端 API 集成测试。
- **开源工程化**：新增 MIT `LICENSE`、GitHub Actions CI & `amd64`/`arm64` 多架构自动发布流水线及 `deploy/get.sh` 一行在线安装脚本。

### Changed
- **语言无关的站点创建模型**：移除顶级「PHP 站点」硬编码，改为「环境栈应用 / 静态网站 / 自定义反代」，按所选环境栈服务自动适配表单与配置。
- **多页面路由架构**：接入 `vue-router` v4、全站扫光骨架屏、分组侧边栏，并将所有重型新建/编辑/配置流程从抽屉升级为独立全屏页面；系统设置拆分为 4 个嵌套子路由页。
- **PHP 环境栈隔离命名**：环境工坊 PHP 容器按栈独立命名（`ypanel-php-<stack>`），支持多套不同扩展的 PHP 栈并存且互不冲突。

## [0.4.0] - 2026-12-09
- 新增 **Docker 环境工坊（Environment Workshop）**：自由勾选 PHP / MySQL / Redis / MongoDB / PostgreSQL / Node.js / Python，实时宿主机内存预算、生成标准可读 `docker-compose.yml` 与一键 SSE 拉起，支持国内/海外镜像源切换。

## [0.3.1] - 2026-12-09
- 新增零 Dockerfile `node_server` 自动部署模式（基于 Debian glibc 镜像兼容原生插件，蓝绿无停机切换）。

## [0.3.0] - 2026-12-09
- 新增 GitHub OAuth Device Flow 授权接入，支持直接搜索公开/私有仓库、自动拉取分支与一键安装 Webhook。

## [0.2.0] - 2026-12-09
- 新增类 Vercel Git 自动部署引擎：串行构建队列防 OOM、框架自动探测、原子软链切换与秒级回滚。

## [0.1.0] - 2026-12-09
- 首个极简 MVP：单二进制 Go + 嵌入式 Vue 3 + Caddy 原生自动 HTTPS + Argon2id 安全认证 + 一键安全卸载。
