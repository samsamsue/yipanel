package stacks

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ypanel/internal/config"
	"ypanel/internal/docker"
)

var validStackNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,38}$`)

type ComponentChoice struct {
	Type        string   `json:"type"`                   // php | mysql | redis | mongodb | postgres | nodejs | python
	Version     string   `json:"version,omitempty"`      // e.g. "8.2", "8.0", "7", "22", "3.12"
	MemLimitMB  int      `json:"mem_limit_mb,omitempty"` // 0 = auto safe default
	Port        int      `json:"port,omitempty"`         // localhost bind port for DBs, or app port for node/python
	Extensions  []string `json:"extensions,omitempty"`   // PHP extensions or Python pip packages
	StartCmd    string   `json:"start_cmd,omitempty"`    // optional start command for nodejs/python
	DBName      string   `json:"db_name,omitempty"`
	DBUser      string   `json:"db_user,omitempty"`
}

type BuildRequest struct {
	Name       string            `json:"name"`
	Components []ComponentChoice `json:"components"`
}

type BudgetItem struct {
	Type       string `json:"type"`
	Label      string `json:"label"`
	MemLimitMB int    `json:"mem_limit_mb"`
}

type MemoryBudget struct {
	HostTotalMB int64        `json:"host_total_mb"`
	AllocatedMB int          `json:"allocated_mb"`
	Percent     int          `json:"percent"`
	Warning     string       `json:"warning,omitempty"`
	Items       []BudgetItem `json:"items"`
}

type GeneratedStack struct {
	Name        string            `json:"name"`
	ComposeYAML string            `json:"compose_yaml"`
	EnvContent  string            `json:"env_content"`
	ExtraFiles  map[string]string `json:"extra_files"`
	Budget      MemoryBudget      `json:"budget"`
}

type ComboPreset struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	DefaultName string            `json:"default_name"`
	Components  []ComponentChoice `json:"components"`
}

func DefaultCombos() []ComboPreset {
	return []ComboPreset{
		{
			ID:          "lnmp",
			Title:       "PHP 8.2 + MySQL 8 + Redis",
			Description: "经典 PHP 建站底座（自带安全内存限制、本地回环数据库与 Asia/Shanghai 时区）",
			DefaultName: "php-stack",
			Components: []ComponentChoice{
				{Type: "php", Version: "8.2", Extensions: []string{"pdo_mysql", "mysqli", "redis", "gd", "zip", "opcache"}},
				{Type: "mysql", Version: "8.0", Port: 3306, DBName: "app_db", DBUser: "app_user"},
				{Type: "redis", Version: "7"},
			},
		},
		{
			ID:          "node-mongo",
			Title:       "Node.js 22 + MongoDB 7 + Redis",
			Description: "适合 Express / NestJS / Next.js 后端与文档数据库组合",
			DefaultName: "node-stack",
			Components: []ComponentChoice{
				{Type: "nodejs", Version: "22", Port: 3000, StartCmd: "node app.js"},
				{Type: "mongodb", Version: "7", Port: 27017, DBName: "app_db", DBUser: "app_user"},
				{Type: "redis", Version: "7"},
			},
		},
		{
			ID:          "python-pg",
			Title:       "Python 3.12 + PostgreSQL 16 + Redis",
			Description: "适合 FastAPI / Django / AI 工具后端服务",
			DefaultName: "python-stack",
			Components: []ComponentChoice{
				{Type: "python", Version: "3.12", Port: 8000, Extensions: []string{"fastapi", "uvicorn"}, StartCmd: "uvicorn main:app --host 0.0.0.0 --port 8000"},
				{Type: "postgres", Version: "16", Port: 5432, DBName: "app_db", DBUser: "app_user"},
				{Type: "redis", Version: "7"},
			},
		},
		{
			ID:          "db-only",
			Title:       "纯数据库共享底座（MySQL + Redis）",
			Description: "仅启动共享数据库，供多个站点和 Git 自动部署项目复用",
			DefaultName: "shared-db",
			Components: []ComponentChoice{
				{Type: "mysql", Version: "8.0", Port: 3306, DBName: "app_db", DBUser: "app_user"},
				{Type: "redis", Version: "7"},
			},
		},
	}
}

func SanitizeStackName(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if !validStackNameRe.MatchString(s) {
		return "", errors.New("环境名称仅支持小写字母、数字、- 和 _（1~39 位）")
	}
	return s, nil
}

func defaultMemMB(compType string, hostMemMB int64) int {
	small := hostMemMB > 0 && hostMemMB <= 2560
	switch compType {
	case "php":
		if small {
			return 384
		}
		return 768
	case "mysql":
		if small {
			return 640
		}
		return 1280
	case "mongodb":
		if small {
			return 512
		}
		return 1024
	case "postgres":
		if small {
			return 384
		}
		return 768
	case "redis":
		if small {
			return 128
		}
		return 256
	case "nodejs":
		if small {
			return 384
		}
		return 512
	case "python":
		if small {
			return 384
		}
		return 768
	default:
		return 256
	}
}

// Generate synthesizes readable docker-compose.yml, .env, Dockerfiles, and memory budget.
func Generate(req BuildRequest, cfg *config.Config, hostMemMB int64, mirrorMode string) (*GeneratedStack, error) {
	name, err := SanitizeStackName(req.Name)
	if err != nil {
		return nil, err
	}
	if len(req.Components) == 0 {
		return nil, errors.New("请至少勾选一个环境组件")
	}
	if hostMemMB <= 0 {
		hostMemMB = 2048
	}
	useCN := strings.EqualFold(strings.TrimSpace(mirrorMode), "cn")
	smallHost := hostMemMB <= 2560

	var compose strings.Builder
	var env strings.Builder
	extraFiles := make(map[string]string)
	var volumes []string
	var budgetItems []BudgetItem
	totalAlloc := 0

	compose.WriteString("# Generated by YiPanel Environment Workshop — standard Docker Compose, 100% readable & portable.\n")
	compose.WriteString("# Managed safe baselines: localhost-only DB ports, memory caps, 20m x 3 log rotation, Asia/Shanghai TZ.\n\n")
	compose.WriteString("x-logging: &default-logging\n")
	compose.WriteString("  driver: \"json-file\"\n")
	compose.WriteString("  options:\n")
	compose.WriteString("    max-size: \"20m\"\n")
	compose.WriteString("    max-file: \"3\"\n\n")
	compose.WriteString("services:\n")

	env.WriteString("# YiPanel Stack Environment Variables (auto-generated strong credentials)\n")
	fmt.Fprintf(&env, "STACK_NAME=%s\n", name)
	env.WriteString("TZ=Asia/Shanghai\n\n")

	hasComp := make(map[string]bool)
	for _, c := range req.Components {
		hasComp[strings.ToLower(strings.TrimSpace(c.Type))] = true
	}
	var appEnvBuf strings.Builder
	if hasComp["mysql"] {
		fmt.Fprintf(&appEnvBuf, "\n      MYSQL_HOST: ypanel-mysql-%s\n      MYSQL_PORT: \"3306\"\n      MYSQL_DATABASE: ${MYSQL_DATABASE}\n      MYSQL_USER: ${MYSQL_USER}\n      MYSQL_PASSWORD: ${MYSQL_PASSWORD}", name)
	}
	if hasComp["redis"] {
		fmt.Fprintf(&appEnvBuf, "\n      REDIS_HOST: ypanel-redis-%s\n      REDIS_PORT: \"6379\"\n      REDIS_PASSWORD: ${REDIS_PASSWORD}", name)
	}
	if hasComp["postgres"] {
		fmt.Fprintf(&appEnvBuf, "\n      POSTGRES_HOST: ypanel-pg-%s\n      POSTGRES_PORT: \"5432\"\n      POSTGRES_DB: ${POSTGRES_DB}\n      POSTGRES_USER: ${POSTGRES_USER}\n      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}", name)
	}
	if hasComp["mongodb"] {
		fmt.Fprintf(&appEnvBuf, "\n      MONGO_HOST: ypanel-mongo-%s\n      MONGO_PORT: \"27017\"\n      MONGO_USER: ${MONGO_INITDB_ROOT_USERNAME}\n      MONGO_PASSWORD: ${MONGO_INITDB_ROOT_PASSWORD}\n      MONGO_DATABASE: ${MONGO_INITDB_DATABASE}", name)
	}
	appCompanionEnv := appEnvBuf.String()

	seenType := make(map[string]bool)
	for _, c := range req.Components {
		ct := strings.ToLower(strings.TrimSpace(c.Type))
		if seenType[ct] {
			continue
		}
		seenType[ct] = true

		mem := c.MemLimitMB
		if mem <= 0 {
			mem = defaultMemMB(ct, hostMemMB)
		}
		totalAlloc += mem

		switch ct {
		case "php":
			ver := defaultStr(c.Version, "8.2")
			verSlug := strings.ReplaceAll(ver, ".", "")
			svcName := "php" + verSlug
			ctrName := "ypanel-php-" + name
			exts := c.Extensions
			if len(exts) == 0 {
				exts = []string{"pdo_mysql", "mysqli", "redis", "gd", "zip", "opcache"}
			}
			budgetItems = append(budgetItems, BudgetItem{Type: "php", Label: "PHP " + ver + "-FPM", MemLimitMB: mem})

			maxC, startS, minS, maxS := docker.CalcSafePHPChildren(hostMemMB)
			extraFiles["php/Dockerfile"] = buildPHPDockerfile(ver, exts, useCN)
			extraFiles["php/www.conf"] = fmt.Sprintf(`[www]
user = www-data
group = www-data
listen = 9000
clear_env = no
pm = dynamic
pm.max_children = %d
pm.start_servers = %d
pm.min_spare_servers = %d
pm.max_spare_servers = %d
pm.max_requests = 500
request_terminate_timeout = 30s
request_slowlog_timeout = 3s
slowlog = /proc/self/fd/2
`, maxC, startS, minS, maxS)
			extraFiles["php/custom.ini"] = "date.timezone = Asia/Shanghai\nupload_max_filesize = 64M\npost_max_size = 64M\nmemory_limit = 256M\n"

			wwwPath := filepath.ToSlash(cfg.SitesWWWDir())
			fmt.Fprintf(&compose, `  %s:
    build: ./php
    container_name: %s
    environment:
      TZ: Asia/Shanghai%s
    volumes:
      - %s:/var/www
      - ./php/www.conf:/usr/local/etc/php-fpm.d/www.conf:ro
      - ./php/custom.ini:/usr/local/etc/php/conf.d/zz-custom.ini:ro
    mem_limit: %dm
    logging: *default-logging
    networks:
      - %s
    restart: unless-stopped

`, svcName, ctrName, appCompanionEnv, wwwPath, mem, docker.NetworkName)

		case "mysql":
			ver := defaultStr(c.Version, "8.0")
			port := c.Port
			if port <= 0 {
				port = 3306
			}
			dbName := defaultStr(c.DBName, "app_db")
			dbUser := defaultStr(c.DBUser, "app_user")
			rootPass := randPassword(20)
			userPass := randPassword(20)
			volName := name + "_mysql_data"
			volumes = append(volumes, volName)

			bufPool := "384M"
			maxConn := 100
			if smallHost {
				bufPool = "192M"
				maxConn = 80
			}
			budgetItems = append(budgetItems, BudgetItem{Type: "mysql", Label: "MySQL " + ver, MemLimitMB: mem})

			fmt.Fprintf(&env, "MYSQL_PORT=%d\nMYSQL_DATABASE=%s\nMYSQL_USER=%s\nMYSQL_PASSWORD=%s\nMYSQL_ROOT_PASSWORD=%s\n\n",
				port, dbName, dbUser, userPass, rootPass)

			authFlag := ""
			if strings.HasPrefix(ver, "5.") {
				authFlag = "\n      --default-authentication-plugin=mysql_native_password"
			}
			fmt.Fprintf(&compose, `  mysql:
    image: mysql:%s
    container_name: ypanel-mysql-%s
    ports:
      - "127.0.0.1:${MYSQL_PORT}:3306"
    environment:
      TZ: Asia/Shanghai
      MYSQL_ROOT_PASSWORD: ${MYSQL_ROOT_PASSWORD}
      MYSQL_DATABASE: ${MYSQL_DATABASE}
      MYSQL_USER: ${MYSQL_USER}
      MYSQL_PASSWORD: ${MYSQL_PASSWORD}
    command: >-
      --character-set-server=utf8mb4
      --collation-server=utf8mb4_unicode_ci%s
      --performance_schema=OFF
      --innodb-buffer-pool-size=%s
      --max-connections=%d
      --table-open-cache=300
    volumes:
      - %s:/var/lib/mysql
    mem_limit: %dm
    logging: *default-logging
    networks:
      - %s
    restart: unless-stopped

`, ver, name, authFlag, bufPool, maxConn, volName, mem, docker.NetworkName)

		case "redis":
			ver := defaultStr(c.Version, "7")
			redisPass := randPassword(20)
			volName := name + "_redis_data"
			volumes = append(volumes, volName)
			maxMem := mem * 65 / 100
			if maxMem < 48 {
				maxMem = 48
			}
			budgetItems = append(budgetItems, BudgetItem{Type: "redis", Label: "Redis " + ver, MemLimitMB: mem})
			fmt.Fprintf(&env, "REDIS_PASSWORD=%s\n\n", redisPass)

			fmt.Fprintf(&compose, `  redis:
    image: redis:%s-alpine
    container_name: ypanel-redis-%s
    command: ["redis-server", "--appendonly", "yes", "--requirepass", "${REDIS_PASSWORD}", "--maxmemory", "%dmb", "--maxmemory-policy", "allkeys-lru"]
    volumes:
      - %s:/data
    mem_limit: %dm
    logging: *default-logging
    networks:
      - %s
    restart: unless-stopped

`, ver, name, maxMem, volName, mem, docker.NetworkName)

		case "mongodb":
			ver := defaultStr(c.Version, "7")
			port := c.Port
			if port <= 0 {
				port = 27017
			}
			dbName := defaultStr(c.DBName, "app_db")
			dbUser := defaultStr(c.DBUser, "mongo_admin")
			dbPass := randPassword(20)
			volName := name + "_mongo_data"
			volumes = append(volumes, volName)
			wtCache := "0.5"
			if smallHost {
				wtCache = "0.25"
			}
			budgetItems = append(budgetItems, BudgetItem{Type: "mongodb", Label: "MongoDB " + ver, MemLimitMB: mem})
			fmt.Fprintf(&env, "MONGO_PORT=%d\nMONGO_INITDB_ROOT_USERNAME=%s\nMONGO_INITDB_ROOT_PASSWORD=%s\nMONGO_INITDB_DATABASE=%s\n\n",
				port, dbUser, dbPass, dbName)

			fmt.Fprintf(&compose, `  mongodb:
    image: mongo:%s
    container_name: ypanel-mongo-%s
    ports:
      - "127.0.0.1:${MONGO_PORT}:27017"
    environment:
      TZ: Asia/Shanghai
      MONGO_INITDB_ROOT_USERNAME: ${MONGO_INITDB_ROOT_USERNAME}
      MONGO_INITDB_ROOT_PASSWORD: ${MONGO_INITDB_ROOT_PASSWORD}
      MONGO_INITDB_DATABASE: ${MONGO_INITDB_DATABASE}
    command: ["mongod", "--wiredTigerCacheSizeGB", "%s"]
    volumes:
      - %s:/data/db
    mem_limit: %dm
    logging: *default-logging
    networks:
      - %s
    restart: unless-stopped

`, ver, name, wtCache, volName, mem, docker.NetworkName)

		case "postgres":
			ver := defaultStr(c.Version, "16")
			port := c.Port
			if port <= 0 {
				port = 5432
			}
			dbName := defaultStr(c.DBName, "app_db")
			dbUser := defaultStr(c.DBUser, "pg_user")
			dbPass := randPassword(20)
			volName := name + "_pg_data"
			volumes = append(volumes, volName)
			budgetItems = append(budgetItems, BudgetItem{Type: "postgres", Label: "PostgreSQL " + ver, MemLimitMB: mem})
			fmt.Fprintf(&env, "POSTGRES_PORT=%d\nPOSTGRES_DB=%s\nPOSTGRES_USER=%s\nPOSTGRES_PASSWORD=%s\n\n",
				port, dbName, dbUser, dbPass)

			pgMount := "/var/lib/postgresql/data"
			if maj, _ := parseSemverPair(ver); maj >= 18 {
				pgMount = "/var/lib/postgresql"
			}
			fmt.Fprintf(&compose, `  postgres:
    image: postgres:%s-alpine
    container_name: ypanel-pg-%s
    ports:
      - "127.0.0.1:${POSTGRES_PORT}:5432"
    environment:
      TZ: Asia/Shanghai
      POSTGRES_DB: ${POSTGRES_DB}
      POSTGRES_USER: ${POSTGRES_USER}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
    volumes:
      - %s:%s
    mem_limit: %dm
    logging: *default-logging
    networks:
      - %s
    restart: unless-stopped

`, ver, name, volName, pgMount, mem, docker.NetworkName)

		case "nodejs":
			ver := defaultStr(c.Version, "22")
			port := c.Port
			if port <= 0 {
				port = 3000
			}
			startCmd := defaultStr(c.StartCmd, "node app.js")
			appHostDir := filepath.ToSlash(filepath.Join(cfg.AppsDir(), name))
			budgetItems = append(budgetItems, BudgetItem{Type: "nodejs", Label: "Node.js " + ver, MemLimitMB: mem})

			npmMirror := ""
			if useCN {
				npmMirror = "\n      NPM_CONFIG_REGISTRY: https://registry.npmmirror.com"
			}
			extraFiles["app/app.js"] = fmt.Sprintf(`const http = require('http');
const port = process.env.PORT || %d;
http.createServer((req, res) => {
  res.writeHead(200, { 'Content-Type': 'application/json; charset=utf-8' });
  res.end(JSON.stringify({ ok: true, stack: %q, node: process.version, time: new Date().toISOString() }));
}).listen(port, '0.0.0.0', () => console.log('Listening on ' + port));
`, port, name)

			fmt.Fprintf(&compose, `  nodejs:
    image: node:%s-slim
    container_name: ypanel-node-%s
    working_dir: /app
    environment:
      TZ: Asia/Shanghai
      NODE_ENV: production
      PORT: "%d"%s%s
    volumes:
      - %s:/app
    command: ["sh", "-c", %q]
    mem_limit: %dm
    logging: *default-logging
    networks:
      - %s
    restart: unless-stopped

`, ver, name, port, npmMirror, appCompanionEnv, appHostDir, startCmd, mem, docker.NetworkName)

		case "python":
			ver := defaultStr(c.Version, "3.12")
			port := c.Port
			if port <= 0 {
				port = 8000
			}
			startCmd := defaultStr(c.StartCmd, fmt.Sprintf("uvicorn main:app --host 0.0.0.0 --port %d", port))
			appHostDir := filepath.ToSlash(filepath.Join(cfg.AppsDir(), name))
			pkgs := c.Extensions
			if len(pkgs) == 0 {
				pkgs = []string{"fastapi", "uvicorn"}
			}
			budgetItems = append(budgetItems, BudgetItem{Type: "python", Label: "Python " + ver, MemLimitMB: mem})
			extraFiles["python/Dockerfile"] = buildPythonDockerfile(ver, pkgs, useCN)
			extraFiles["app/main.py"] = fmt.Sprintf(`from fastapi import FastAPI
app = FastAPI()

@app.get("/")
def root():
    return {"ok": True, "stack": %q, "runtime": "Python %s"}
`, name, ver)

			fmt.Fprintf(&compose, `  python:
    build: ./python
    container_name: ypanel-py-%s
    working_dir: /app
    environment:
      TZ: Asia/Shanghai
      PYTHONUNBUFFERED: "1"
      PORT: "%d"%s
    volumes:
      - %s:/app
    command: ["sh", "-c", %q]
    mem_limit: %dm
    logging: *default-logging
    networks:
      - %s
    restart: unless-stopped

`, name, port, appCompanionEnv, appHostDir, startCmd, mem, docker.NetworkName)

		default:
			return nil, fmt.Errorf("不支持的环境组件类型: %s", ct)
		}
	}

	if len(volumes) > 0 {
		sort.Strings(volumes)
		compose.WriteString("volumes:\n")
		for _, v := range volumes {
			fmt.Fprintf(&compose, "  %s:\n", v)
		}
		compose.WriteString("\n")
	}

	fmt.Fprintf(&compose, "networks:\n  %s:\n    external: true\n", docker.NetworkName)

	pct := int(int64(totalAlloc) * 100 / hostMemMB)
	warn := ""
	if pct >= 85 {
		warn = fmt.Sprintf("预计内存上限已达宿主机总内存的 %d%%，在 %dMB 小机上存在 OOM 风险，建议精简组件、调低单容器上限或开启 Swap", pct, hostMemMB)
	} else if pct >= 70 {
		warn = fmt.Sprintf("预计内存上限占宿主机 %d%%，请注意为系统与其他容器预留空间", pct)
	}

	return &GeneratedStack{
		Name:        name,
		ComposeYAML: compose.String(),
		EnvContent:  env.String(),
		ExtraFiles:  extraFiles,
		Budget: MemoryBudget{
			HostTotalMB: hostMemMB,
			AllocatedMB: totalAlloc,
			Percent:     pct,
			Warning:     warn,
			Items:       budgetItems,
		},
	}, nil
}

func buildPHPDockerfile(ver string, exts []string, useCN bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "FROM php:%s-fpm-alpine\n\n", ver)
	if useCN {
		b.WriteString("RUN sed -i 's/dl-cdn.alpinelinux.org/mirrors.aliyun.com/g' /etc/apk/repositories\n\n")
	}
	extSet := make(map[string]bool)
	var coreExts []string
	var peclExts []string
	needGD := false
	needZip := false
	needIntl := false

	for _, raw := range exts {
		e := strings.ToLower(strings.TrimSpace(raw))
		if e == "" || extSet[e] {
			continue
		}
		extSet[e] = true
		switch e {
		case "redis", "mongodb", "imagick":
			peclExts = append(peclExts, e)
		case "gd":
			needGD = true
			coreExts = append(coreExts, "gd")
		case "zip":
			needZip = true
			coreExts = append(coreExts, "zip")
		case "intl":
			needIntl = true
			coreExts = append(coreExts, "intl")
		case "pdo_mysql", "mysqli", "opcache", "bcmath", "pcntl", "exif", "sockets":
			coreExts = append(coreExts, e)
		}
	}

	apkDeps := []string{"tzdata"}
	if needGD {
		apkDeps = append(apkDeps, "freetype-dev", "libjpeg-turbo-dev", "libpng-dev", "libwebp-dev")
	}
	if needZip {
		apkDeps = append(apkDeps, "libzip-dev")
	}
	if needIntl {
		apkDeps = append(apkDeps, "icu-dev")
	}

	fmt.Fprintf(&b, "RUN apk add --no-cache %s \\\n", strings.Join(apkDeps, " "))
	b.WriteString("    && cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime \\\n")
	b.WriteString("    && echo \"Asia/Shanghai\" > /etc/timezone")
	if needGD {
		b.WriteString(" \\\n    && docker-php-ext-configure gd --with-freetype --with-jpeg --with-webp")
	}
	if len(coreExts) > 0 {
		sort.Strings(coreExts)
		fmt.Fprintf(&b, " \\\n    && docker-php-ext-install -j$(nproc) %s", strings.Join(coreExts, " "))
	}
	if len(peclExts) > 0 {
		sort.Strings(peclExts)
		b.WriteString(" \\\n    && apk add --no-cache --virtual .build-deps $PHPIZE_DEPS")
		for _, pe := range peclExts {
			fmt.Fprintf(&b, " \\\n    && pecl install %s && docker-php-ext-enable %s", pe, pe)
		}
		b.WriteString(" \\\n    && apk del .build-deps && rm -rf /tmp/pear")
	}
	b.WriteString("\n")
	return b.String()
}

func buildPythonDockerfile(ver string, pkgs []string, useCN bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "FROM python:%s-slim\n", ver)
	b.WriteString("WORKDIR /app\n")
	b.WriteString("ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 TZ=Asia/Shanghai\n")
	var cleanPkgs []string
	for _, p := range pkgs {
		if t := strings.TrimSpace(p); t != "" {
			cleanPkgs = append(cleanPkgs, t)
		}
	}
	if len(cleanPkgs) > 0 {
		idxFlag := ""
		if useCN {
			idxFlag = "-i https://pypi.tuna.tsinghua.edu.cn/simple "
		}
		fmt.Fprintf(&b, "RUN pip install --no-cache-dir %s%s\n", idxFlag, strings.Join(cleanPkgs, " "))
	}
	return b.String()
}

func randPassword(n int) string {
	b := make([]byte, (n+1)/2)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

func defaultStr(v, fallback string) string {
	if t := strings.TrimSpace(v); t != "" {
		return t
	}
	return fallback
}
