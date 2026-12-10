package dbops

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ypanel/internal/config"
	"ypanel/internal/docker"
)

type DatabaseInstance struct {
	ID        string `json:"id"`
	Stack     string `json:"stack"`
	Type      string `json:"type"` // mysql | postgres | mongodb | redis
	Container string `json:"container"`
	Host      string `json:"host"`
	Port      string `json:"port"`
	HostPort  string `json:"host_port,omitempty"`
	Database  string `json:"database,omitempty"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	DSN       string `json:"dsn"`
	Running   bool   `json:"running"`
	BackupOK  bool     `json:"backup_supported"`
	Schemas   []string `json:"schemas,omitempty"`
}

type BackupFile struct {
	File      string `json:"file"` // "<stack>/<name>"
	Stack     string `json:"stack"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"created_at"`
}

type Manager struct {
	cfg    *config.Config
	docker *docker.Client
}

func NewManager(cfg *config.Config, dc *docker.Client) *Manager {
	return &Manager{cfg: cfg, docker: dc}
}

func (m *Manager) ListInstances(ctx context.Context) []DatabaseInstance {
	entries, err := os.ReadDir(m.cfg.StacksDir())
	if err != nil {
		return []DatabaseInstance{}
	}
	byName := map[string]docker.ContainerSummary{}
	if cts, err := m.docker.ListContainers(ctx); err == nil {
		for _, ct := range cts {
			byName[ct.Name] = ct
		}
	}

	var out []DatabaseInstance
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sname := e.Name()
		dir := filepath.Join(m.cfg.StacksDir(), sname)
		cBytes, err := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
		if err != nil {
			continue
		}
		cText := string(cBytes)
		env := parseEnv(filepath.Join(dir, ".env"))

		if ctr := "ypanel-mysql-" + sname; strings.Contains(cText, ctr) {
			ct, ok := byName[ctr]
			db := env["MYSQL_DATABASE"]
			user := env["MYSQL_USER"]
			pass := env["MYSQL_PASSWORD"]
			out = append(out, DatabaseInstance{
				ID:        sname + ":mysql",
				Stack:     sname,
				Type:      "mysql",
				Container: ctr,
				Host:      ctr,
				Port:      "3306",
				HostPort:  env["MYSQL_PORT"],
				Database:  db,
				Username:  user,
				Password:  pass,
				DSN:       fmt.Sprintf("mysql://%s:%s@%s:3306/%s", user, pass, ctr, db),
				Running:   ok && ct.State == "running",
				BackupOK:  true,
			})
		}
		if ctr := "ypanel-pg-" + sname; strings.Contains(cText, ctr) {
			ct, ok := byName[ctr]
			db := env["POSTGRES_DB"]
			user := env["POSTGRES_USER"]
			pass := env["POSTGRES_PASSWORD"]
			out = append(out, DatabaseInstance{
				ID:        sname + ":postgres",
				Stack:     sname,
				Type:      "postgres",
				Container: ctr,
				Host:      ctr,
				Port:      "5432",
				HostPort:  env["PG_PORT"],
				Database:  db,
				Username:  user,
				Password:  pass,
				DSN:       fmt.Sprintf("postgres://%s:%s@%s:5432/%s?sslmode=disable", user, pass, ctr, db),
				Running:   ok && ct.State == "running",
				BackupOK:  true,
			})
		}
		if ctr := "ypanel-mongo-" + sname; strings.Contains(cText, ctr) {
			ct, ok := byName[ctr]
			db := env["MONGO_INITDB_DATABASE"]
			user := env["MONGO_INITDB_ROOT_USERNAME"]
			pass := env["MONGO_INITDB_ROOT_PASSWORD"]
			out = append(out, DatabaseInstance{
				ID:        sname + ":mongodb",
				Stack:     sname,
				Type:      "mongodb",
				Container: ctr,
				Host:      ctr,
				Port:      "27017",
				HostPort:  env["MONGO_PORT"],
				Database:  db,
				Username:  user,
				Password:  pass,
				DSN:       fmt.Sprintf("mongodb://%s:%s@%s:27017/%s?authSource=admin", user, pass, ctr, db),
				Running:   ok && ct.State == "running",
				BackupOK:  true,
			})
		}
		if ctr := "ypanel-redis-" + sname; strings.Contains(cText, ctr) {
			ct, ok := byName[ctr]
			pass := env["REDIS_PASSWORD"]
			out = append(out, DatabaseInstance{
				ID:        sname + ":redis",
				Stack:     sname,
				Type:      "redis",
				Container: ctr,
				Host:      ctr,
				Port:      "6379",
				Password:  pass,
				DSN:       fmt.Sprintf("redis://:%s@%s:6379/0", pass, ctr),
				Running:   ok && ct.State == "running",
				BackupOK:  false,
			})
		}
	}
	for i := range out {
		if out[i].Running && (out[i].Type == "mysql" || out[i].Type == "postgres") {
			if names := m.listSchemaNamesFast(ctx, &out[i]); len(names) > 0 {
				out[i].Schemas = names
			}
		}
	}
	return out
}

func (m *Manager) findInstance(ctx context.Context, stack, dbType string) (*DatabaseInstance, error) {
	for _, inst := range m.ListInstances(ctx) {
		if inst.Stack == stack && inst.Type == dbType {
			cp := inst
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("未找到数据库实例 %s:%s", stack, dbType)
}

func (m *Manager) Backup(ctx context.Context, stack, dbType string, keepCount int) (*BackupFile, error) {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return nil, err
	}
	if !inst.BackupOK {
		return nil, errors.New("该类型暂不支持在线导出备份")
	}
	if !inst.Running {
		return nil, fmt.Errorf("容器 %s 未运行，请先启动环境栈", inst.Container)
	}

	bDir := filepath.Join(m.cfg.BackupsDir(), inst.Stack)
	if err := os.MkdirAll(bDir, 0o755); err != nil {
		return nil, err
	}
	ts := time.Now().Format("20060102-150405")

	var filename string
	var cmd *exec.Cmd
	compress := true

	switch inst.Type {
	case "mysql":
		filename = fmt.Sprintf("%s-mysql-%s.sql.gz", inst.Stack, ts)
		cmd = exec.CommandContext(ctx, "docker", "exec", inst.Container,
			"mysqldump", "--no-tablespaces", "--single-transaction", "--routines", "--triggers",
			"-u"+inst.Username, "-p"+inst.Password, inst.Database)
	case "postgres":
		filename = fmt.Sprintf("%s-postgres-%s.sql.gz", inst.Stack, ts)
		cmd = exec.CommandContext(ctx, "docker", "exec", "-e", "PGPASSWORD="+inst.Password,
			inst.Container, "pg_dump", "-U", inst.Username, inst.Database)
	case "mongodb":
		filename = fmt.Sprintf("%s-mongodb-%s.archive.gz", inst.Stack, ts)
		compress = false // mongodump --gzip already gzips
		cmd = exec.CommandContext(ctx, "docker", "exec", inst.Container,
			"mongodump", "--username="+inst.Username, "--password="+inst.Password,
			"--authenticationDatabase=admin", "--db="+inst.Database, "--archive", "--gzip")
	default:
		return nil, errors.New("不支持的数据库类型")
	}

	target := filepath.Join(bDir, filename)
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	var runErr error
	if compress {
		gz := gzip.NewWriter(f)
		cmd.Stdout = gz
		runErr = cmd.Run()
		_ = gz.Close()
	} else {
		cmd.Stdout = f
		runErr = cmd.Run()
	}
	_ = f.Close()

	if runErr != nil {
		_ = os.Remove(target)
		errText := strings.TrimSpace(stderr.String())
		if errText == "" {
			errText = runErr.Error()
		}
		return nil, fmt.Errorf("导出失败: %s", errText)
	}

	if keepCount > 0 {
		m.pruneBackups(bDir, fmt.Sprintf("%s-%s-", inst.Stack, inst.Type), keepCount)
	}

	info, _ := os.Stat(target)
	var sz int64
	if info != nil {
		sz = info.Size()
	}
	return &BackupFile{
		File:      inst.Stack + "/" + filename,
		Stack:     inst.Stack,
		Name:      filename,
		Size:      sz,
		CreatedAt: time.Now().Unix(),
	}, nil
}

func (m *Manager) pruneBackups(dir, prefix string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		mod  int64
	}
	var list []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		if info, err := e.Info(); err == nil {
			list = append(list, item{path: filepath.Join(dir, e.Name()), mod: info.ModTime().UnixNano()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod > list[j].mod })
	for i := keep; i < len(list); i++ {
		_ = os.Remove(list[i].path)
	}
}

func (m *Manager) ListBackups() []BackupFile {
	root := m.cfg.BackupsDir()
	_ = os.MkdirAll(root, 0o755)
	var out []BackupFile
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		parts := strings.Split(rel, "/")
		stack := ""
		if len(parts) >= 3 && parts[0] == "dirs" {
			stack = "dir:" + parts[1]
		} else if len(parts) > 1 {
			stack = parts[0]
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, BackupFile{
			File:      rel,
			Stack:     stack,
			Name:      d.Name(),
			Size:      info.Size(),
			CreatedAt: info.ModTime().Unix(),
		})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (m *Manager) ResolveBackupPath(rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(strings.TrimLeft(strings.TrimSpace(rel), "/")))
	if clean == "." || clean == "" || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", errors.New("非法备份文件路径")
	}
	root, _ := filepath.Abs(m.cfg.BackupsDir())
	target, _ := filepath.Abs(filepath.Join(root, clean))
	if target != root && !strings.HasPrefix(target, root+string(os.PathSeparator)) {
		return "", errors.New("备份路径越界")
	}
	return target, nil
}

func (m *Manager) DeleteBackup(rel string) error {
	p, err := m.ResolveBackupPath(rel)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

func (m *Manager) RestoreFromFile(ctx context.Context, stack, dbType, backupRel string) error {
	abs, err := m.ResolveBackupPath(backupRel)
	if err != nil {
		return err
	}
	f, err := os.Open(abs)
	if err != nil {
		return err
	}
	defer f.Close()
	return m.RestoreStream(ctx, stack, dbType, filepath.Base(abs), f)
}

func (m *Manager) RestoreStream(ctx context.Context, stack, dbType, filename string, r io.Reader) error {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return err
	}
	if !inst.Running {
		return fmt.Errorf("容器 %s 未运行", inst.Container)
	}

	isGzip := strings.HasSuffix(strings.ToLower(filename), ".gz")
	var input io.Reader = r
	var gzReader *gzip.Reader
	if isGzip && inst.Type != "mongodb" {
		gzReader, err = gzip.NewReader(r)
		if err != nil {
			return fmt.Errorf("解压 gzip 失败: %w", err)
		}
		defer gzReader.Close()
		input = gzReader
	}

	var cmd *exec.Cmd
	switch inst.Type {
	case "mysql":
		cmd = exec.CommandContext(ctx, "docker", "exec", "-i", inst.Container,
			"mysql", "-u"+inst.Username, "-p"+inst.Password, inst.Database)
	case "postgres":
		cmd = exec.CommandContext(ctx, "docker", "exec", "-i", "-e", "PGPASSWORD="+inst.Password,
			inst.Container, "psql", "-U", inst.Username, "-d", inst.Database)
	case "mongodb":
		args := []string{"exec", "-i", inst.Container, "mongorestore",
			"--username=" + inst.Username, "--password=" + inst.Password,
			"--authenticationDatabase=admin", "--drop", "--archive"}
		if isGzip {
			args = append(args, "--gzip")
		}
		cmd = exec.CommandContext(ctx, "docker", args...)
	default:
		return errors.New("不支持恢复该数据库类型")
	}

	var stderr bytes.Buffer
	cmd.Stdin = input
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("恢复失败: %s", msg)
	}
	return nil
}

func parseEnv(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		if i := strings.IndexByte(ln, '='); i > 0 {
			out[strings.TrimSpace(ln[:i])] = strings.TrimSpace(ln[i+1:])
		}
	}
	return out
}
