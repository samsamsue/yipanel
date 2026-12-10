package stacks

import (
	"strings"
	"testing"

	"ypanel/internal/config"
	"ypanel/internal/docker"
)

func TestGenerateLNMPStackAndCNMirror(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	gen, err := Generate(BuildRequest{
		Name: "my-lnmp",
		Components: []ComponentChoice{
			{Type: "php", Version: "8.2", Extensions: []string{"pdo_mysql", "redis", "gd"}},
			{Type: "mysql", Version: "8.0", Port: 3838, DBName: "shop", DBUser: "shopuser"},
			{Type: "redis", Version: "7"},
		},
	}, cfg, 2048, "cn")
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Verify localhost-only DB port, performance_schema=OFF, log rotation, and external ypanel-net
	for _, want := range []string{
		`127.0.0.1:${MYSQL_PORT}:3306`,
		`--performance_schema=OFF`,
		`--innodb-buffer-pool-size=192M`,
		`max-size: "20m"`,
		`ypanel-php-my-lnmp`,
		`external: true`,
	} {
		if !strings.Contains(gen.ComposeYAML, want) {
			t.Errorf("compose missing %q:\n%s", want, gen.ComposeYAML)
		}
	}

	// Verify CN mirror injected in PHP Dockerfile
	phpDF := gen.ExtraFiles["php/Dockerfile"]
	if !strings.Contains(phpDF, "mirrors.aliyun.com") || !strings.Contains(phpDF, "pecl install redis") {
		t.Errorf("unexpected PHP Dockerfile:\n%s", phpDF)
	}
	if gen.Budget.AllocatedMB <= 0 || gen.Budget.HostTotalMB != 2048 {
		t.Errorf("unexpected budget: %+v", gen.Budget)
	}
}

func TestGeneratePythonAndMongoDBStack(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	gen, err := Generate(BuildRequest{
		Name: "ai-api",
		Components: []ComponentChoice{
			{Type: "python", Version: "3.12", Port: 8000, Extensions: []string{"fastapi", "uvicorn"}},
			{Type: "mongodb", Version: "7", Port: 27017},
		},
	}, cfg, 4096, "cn")
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if !strings.Contains(gen.ExtraFiles["python/Dockerfile"], "pypi.tuna.tsinghua.edu.cn") {
		t.Errorf("expected Tsinghua PyPI mirror in CN mode, got:\n%s", gen.ExtraFiles["python/Dockerfile"])
	}
	if !strings.Contains(gen.ComposeYAML, `127.0.0.1:${MONGO_PORT}:27017`) {
		t.Errorf("expected localhost-only MongoDB port")
	}
}

func TestExtractBindTargetsMultiRuntime(t *testing.T) {
	compose := `
services:
  php82:
    build: ./php
    container_name: ypanel-php-web
  api:
    image: golang:1.24-alpine
    container_name: custom-go-api
    environment:
      PORT: "9090"
  mysql:
    image: mysql:8.0
    container_name: ypanel-mysql-web
  redis:
    image: redis:7-alpine
    container_name: ypanel-redis-web
`
	targets := extractBindTargets("web", t.TempDir(), compose, map[string]docker.ContainerSummary{
		"ypanel-php-web": {Name: "ypanel-php-web", State: "running"},
	})
	if len(targets) != 2 {
		t.Fatalf("expected 2 web-bindable targets (php + custom go api, skipping mysql/redis), got %d: %+v", len(targets), targets)
	}
	if targets[0].SiteType != "php" || targets[0].Upstream != "ypanel-php-web:9000" || !targets[0].Running {
		t.Errorf("unexpected php target: %+v", targets[0])
	}
	if targets[1].SiteType != "proxy" || targets[1].Runtime != "custom" || targets[1].Upstream != "custom-go-api:9090" {
		t.Errorf("unexpected custom target: %+v", targets[1])
	}
}

func TestGenerateCompanionEnvAndPHPClearEnvNo(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	_ = cfg.EnsureDirs()
	res, err := Generate(BuildRequest{
		Name: "shop",
		Components: []ComponentChoice{
			{Type: "php", Version: "8.2"},
			{Type: "mysql", Version: "8.0"},
			{Type: "redis", Version: "7.4"},
		},
	}, cfg, 2048, "global")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !strings.Contains(res.ExtraFiles["php/www.conf"], "clear_env = no") {
		t.Fatalf("expected clear_env = no in php/www.conf:\n%s", res.ExtraFiles["php/www.conf"])
	}
	for _, want := range []string{
		"MYSQL_HOST: ypanel-mysql-shop",
		"MYSQL_DATABASE: ${MYSQL_DATABASE}",
		"REDIS_HOST: ypanel-redis-shop",
		"REDIS_PASSWORD: ${REDIS_PASSWORD}",
	} {
		if !strings.Contains(res.ComposeYAML, want) {
			t.Fatalf("expected %q in generated compose:\n%s", want, res.ComposeYAML)
		}
	}
}
