package dbops

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type SchemaInfo struct {
	Name       string  `json:"name"`
	Charset    string  `json:"charset,omitempty"`
	TableCount int     `json:"table_count"`
	SizeMB     float64 `json:"size_mb"`
	IsPrimary  bool    `json:"is_primary"`
}

type DBUserInfo struct {
	Username  string `json:"username"`
	Host      string `json:"host"`
	IsAdmin   bool   `json:"is_admin"`
	Protected bool   `json:"protected"`
}

var (
	validDBIdentRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,62}$`)
	validDBHostRe  = regexp.MustCompile(`^[a-zA-Z0-9.%_:-]{1,64}$`)
)

var systemDatabases = map[string]bool{
	"information_schema": true,
	"mysql":              true,
	"performance_schema": true,
	"sys":                true,
	"postgres":           true,
	"template0":          true,
	"template1":          true,
}

func validateDBIdent(name, label string) error {
	if !validDBIdentRe.MatchString(name) {
		return fmt.Errorf("%s仅允许以字母开头，包含字母、数字与下划线（最长 63 字符）", label)
	}
	return nil
}

func escapeMySQLString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

func escapePGString(s string) string {
	return strings.ReplaceAll(s, `'`, `''`)
}

func (m *Manager) stackEnv(stack string) map[string]string {
	return parseEnv(filepath.Join(m.cfg.StacksDir(), stack, ".env"))
}

func (m *Manager) execMySQLAdmin(ctx context.Context, inst *DatabaseInstance, sqlStmt string) (string, error) {
	env := m.stackEnv(inst.Stack)
	user := "root"
	pass := env["MYSQL_ROOT_PASSWORD"]
	if pass == "" {
		user = inst.Username
		pass = inst.Password
	}
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
		"-e", "MYSQL_PWD="+pass,
		inst.Container,
		"mysql", "-u"+user, "-N", "-B", "-e", sqlStmt,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("MySQL 执行失败: %s", msg)
	}
	return stdout.String(), nil
}

func (m *Manager) execPGAdmin(ctx context.Context, inst *DatabaseInstance, sqlStmt string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
		"-e", "PGPASSWORD="+inst.Password,
		inst.Container,
		"psql", "-U", inst.Username, "-d", "postgres", "-At", "-F", "\t", "-c", sqlStmt,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("PostgreSQL 执行失败: %s", msg)
	}
	return stdout.String(), nil
}

// GetInstance returns a single discovered database instance.
func (m *Manager) GetInstance(ctx context.Context, stack, dbType string) (*DatabaseInstance, error) {
	return m.findInstance(ctx, stack, dbType)
}

// ListSchemasAndUsers lists all non-system databases and users inside a MySQL or PostgreSQL container.
func (m *Manager) ListSchemasAndUsers(ctx context.Context, stack, dbType string) (*DatabaseInstance, []SchemaInfo, []DBUserInfo, error) {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return nil, nil, nil, err
	}
	if !inst.Running {
		return inst, nil, nil, fmt.Errorf("容器 %s 未运行，请先启动环境栈", inst.Container)
	}

	schemas := []SchemaInfo{}
	users := []DBUserInfo{}

	switch inst.Type {
	case "mysql":
		qDB := `SELECT s.SCHEMA_NAME, s.DEFAULT_CHARACTER_SET_NAME, COUNT(t.TABLE_NAME), COALESCE(ROUND(SUM(t.DATA_LENGTH + t.INDEX_LENGTH) / 1048576, 2), 0)
FROM information_schema.SCHEMATA s
LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
WHERE s.SCHEMA_NAME NOT IN ('information_schema','mysql','performance_schema','sys')
GROUP BY s.SCHEMA_NAME, s.DEFAULT_CHARACTER_SET_NAME
ORDER BY s.SCHEMA_NAME;`
		out, err := m.execMySQLAdmin(ctx, inst, qDB)
		if err != nil {
			return inst, nil, nil, err
		}
		for _, ln := range strings.Split(strings.TrimSpace(out), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			cols := strings.Split(ln, "\t")
			if len(cols) < 4 {
				continue
			}
			tc, _ := strconv.Atoi(cols[2])
			sz, _ := strconv.ParseFloat(cols[3], 64)
			schemas = append(schemas, SchemaInfo{
				Name:       cols[0],
				Charset:    cols[1],
				TableCount: tc,
				SizeMB:     sz,
				IsPrimary:  cols[0] == inst.Database,
			})
		}

		qUser := `SELECT User, Host FROM mysql.user WHERE User != '' AND User NOT IN ('mysql.infoschema','mysql.session','mysql.sys','debian-sys-maint') ORDER BY User, Host;`
		if uOut, uErr := m.execMySQLAdmin(ctx, inst, qUser); uErr == nil {
			for _, ln := range strings.Split(strings.TrimSpace(uOut), "\n") {
				if strings.TrimSpace(ln) == "" {
					continue
				}
				cols := strings.Split(ln, "\t")
				if len(cols) < 2 {
					continue
				}
				isAdmin := cols[0] == "root"
				users = append(users, DBUserInfo{
					Username:  cols[0],
					Host:      cols[1],
					IsAdmin:   isAdmin,
					Protected: isAdmin || cols[0] == inst.Username,
				})
			}
		}

	case "postgres":
		qDB := `SELECT datname, ROUND(pg_database_size(datname)::numeric / 1048576, 2) FROM pg_database WHERE datistemplate = false AND datname != 'postgres' ORDER BY datname;`
		out, err := m.execPGAdmin(ctx, inst, qDB)
		if err != nil {
			return inst, nil, nil, err
		}
		for _, ln := range strings.Split(strings.TrimSpace(out), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			cols := strings.Split(ln, "\t")
			if len(cols) < 2 {
				continue
			}
			sz, _ := strconv.ParseFloat(cols[1], 64)
			schemas = append(schemas, SchemaInfo{
				Name:      cols[0],
				Charset:   "UTF8",
				SizeMB:    sz,
				IsPrimary: cols[0] == inst.Database,
			})
		}

		qUser := `SELECT usename, usesuper FROM pg_user ORDER BY usename;`
		if uOut, uErr := m.execPGAdmin(ctx, inst, qUser); uErr == nil {
			for _, ln := range strings.Split(strings.TrimSpace(uOut), "\n") {
				if strings.TrimSpace(ln) == "" {
					continue
				}
				cols := strings.Split(ln, "\t")
				if len(cols) < 2 {
					continue
				}
				isAdmin := cols[1] == "t" || cols[0] == "postgres"
				users = append(users, DBUserInfo{
					Username:  cols[0],
					Host:      "%",
					IsAdmin:   isAdmin,
					Protected: isAdmin || cols[0] == inst.Username,
				})
			}
		}

	default:
		return inst, nil, nil, fmt.Errorf("当前数据库类型 %s 暂不支持多库与用户管理（支持 MySQL / PostgreSQL）", inst.Type)
	}

	return inst, schemas, users, nil
}

// CreateDatabaseAndUser creates a new database and (optionally) a dedicated user granted full privileges on it.
func (m *Manager) CreateDatabaseAndUser(ctx context.Context, stack, dbType, dbName, username, password, charset string) (string, error) {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return "", err
	}
	if !inst.Running {
		return "", fmt.Errorf("容器 %s 未运行", inst.Container)
	}
	dbName = strings.TrimSpace(dbName)
	username = strings.TrimSpace(username)
	if err := validateDBIdent(dbName, "数据库名"); err != nil {
		return "", err
	}
	if systemDatabases[strings.ToLower(dbName)] {
		return "", fmt.Errorf("禁止使用系统保留库名: %s", dbName)
	}
	if username != "" {
		if err := validateDBIdent(username, "用户名"); err != nil {
			return "", err
		}
		if len(password) < 6 {
			return "", errors.New("新建用户密码长度至少 6 位")
		}
	}

	switch inst.Type {
	case "mysql":
		cs := strings.TrimSpace(charset)
		if cs != "utf8mb4" && cs != "utf8" && cs != "latin1" {
			cs = "utf8mb4"
		}
		stmt := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS `%s` DEFAULT CHARACTER SET %s;", dbName, cs)
		if username != "" {
			ep := escapeMySQLString(password)
			stmt += fmt.Sprintf(" CREATE USER IF NOT EXISTS '%s'@'%%' IDENTIFIED BY '%s'; GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%%'; FLUSH PRIVILEGES;",
				username, ep, dbName, username)
		}
		if _, err := m.execMySQLAdmin(ctx, inst, stmt); err != nil {
			return "", err
		}
		if username != "" {
			return fmt.Sprintf("mysql://%s:%s@%s:3306/%s", username, password, inst.Host, dbName), nil
		}
		return fmt.Sprintf("mysql://%s:%s@%s:3306/%s", inst.Username, inst.Password, inst.Host, dbName), nil

	case "postgres":
		if _, err := m.execPGAdmin(ctx, inst, fmt.Sprintf(`CREATE DATABASE "%s";`, dbName)); err != nil {
			return "", err
		}
		if username != "" {
			ep := escapePGString(password)
			// Create role if absent, then grant ownership/privileges
			_, _ = m.execPGAdmin(ctx, inst, fmt.Sprintf(`CREATE ROLE "%s" WITH LOGIN PASSWORD '%s';`, username, ep))
			if _, err := m.execPGAdmin(ctx, inst, fmt.Sprintf(`GRANT ALL PRIVILEGES ON DATABASE "%s" TO "%s"; ALTER DATABASE "%s" OWNER TO "%s";`, dbName, username, dbName, username)); err != nil {
				return "", err
			}
			return fmt.Sprintf("postgres://%s:%s@%s:5432/%s?sslmode=disable", username, password, inst.Host, dbName), nil
		}
		return fmt.Sprintf("postgres://%s:%s@%s:5432/%s?sslmode=disable", inst.Username, inst.Password, inst.Host, dbName), nil

	default:
		return "", errors.New("仅支持 MySQL / PostgreSQL")
	}
}

// DropDatabase drops a non-system database inside the instance.
func (m *Manager) DropDatabase(ctx context.Context, stack, dbType, dbName string) error {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return err
	}
	if !inst.Running {
		return fmt.Errorf("容器 %s 未运行", inst.Container)
	}
	dbName = strings.TrimSpace(dbName)
	if err := validateDBIdent(dbName, "数据库名"); err != nil {
		return err
	}
	if systemDatabases[strings.ToLower(dbName)] {
		return fmt.Errorf("禁止删除系统数据库: %s", dbName)
	}
	switch inst.Type {
	case "mysql":
		_, err = m.execMySQLAdmin(ctx, inst, fmt.Sprintf("DROP DATABASE IF EXISTS `%s`;", dbName))
		return err
	case "postgres":
		_, err = m.execPGAdmin(ctx, inst, fmt.Sprintf(`DROP DATABASE IF EXISTS "%s";`, dbName))
		return err
	default:
		return errors.New("仅支持 MySQL / PostgreSQL")
	}
}

// ChangeUserPassword updates a database user's password (compatible with MySQL 5.7, MySQL 8.0, and PostgreSQL).
func (m *Manager) ChangeUserPassword(ctx context.Context, stack, dbType, username, host, newPassword string) error {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return err
	}
	if !inst.Running {
		return fmt.Errorf("容器 %s 未运行", inst.Container)
	}
	username = strings.TrimSpace(username)
	if err := validateDBIdent(username, "用户名"); err != nil {
		return err
	}
	if len(newPassword) < 6 {
		return errors.New("新密码长度至少 6 位")
	}

	switch inst.Type {
	case "mysql":
		host = strings.TrimSpace(host)
		if host == "" {
			host = "%"
		}
		if !validDBHostRe.MatchString(host) {
			return errors.New("无效的 Host 格式")
		}
		ep := escapeMySQLString(newPassword)
		stmt := fmt.Sprintf("ALTER USER '%s'@'%s' IDENTIFIED BY '%s'; FLUSH PRIVILEGES;", username, host, ep)
		if _, err := m.execMySQLAdmin(ctx, inst, stmt); err != nil {
			// Fallback syntax for older MySQL 5.7 configurations
			stmt2 := fmt.Sprintf("SET PASSWORD FOR '%s'@'%s' = PASSWORD('%s'); FLUSH PRIVILEGES;", username, host, ep)
			if _, err2 := m.execMySQLAdmin(ctx, inst, stmt2); err2 != nil {
				return err
			}
		}
		return nil

	case "postgres":
		ep := escapePGString(newPassword)
		_, err = m.execPGAdmin(ctx, inst, fmt.Sprintf(`ALTER USER "%s" WITH PASSWORD '%s';`, username, ep))
		return err

	default:
		return errors.New("仅支持 MySQL / PostgreSQL")
	}
}

// DropUser drops a non-protected database user.
func (m *Manager) DropUser(ctx context.Context, stack, dbType, username, host string) error {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return err
	}
	if !inst.Running {
		return fmt.Errorf("容器 %s 未运行", inst.Container)
	}
	username = strings.TrimSpace(username)
	if err := validateDBIdent(username, "用户名"); err != nil {
		return err
	}
	if username == "root" || username == "postgres" || username == inst.Username {
		return fmt.Errorf("禁止删除系统管理员或栈主账号: %s", username)
	}
	switch inst.Type {
	case "mysql":
		host = strings.TrimSpace(host)
		if host == "" {
			host = "%"
		}
		if !validDBHostRe.MatchString(host) {
			return errors.New("无效的 Host 格式")
		}
		_, err = m.execMySQLAdmin(ctx, inst, fmt.Sprintf("DROP USER IF EXISTS '%s'@'%s'; FLUSH PRIVILEGES;", username, host))
		return err
	case "postgres":
		_, err = m.execPGAdmin(ctx, inst, fmt.Sprintf(`DROP ROLE IF EXISTS "%s";`, username))
		return err
	default:
		return errors.New("仅支持 MySQL / PostgreSQL")
	}
}

// BackupNamedDatabase dumps one specific database inside a MySQL or PostgreSQL instance.
func (m *Manager) BackupNamedDatabase(ctx context.Context, stack, dbType, dbName string, keepCount int) (*BackupFile, error) {
	inst, err := m.findInstance(ctx, stack, dbType)
	if err != nil {
		return nil, err
	}
	if !inst.Running {
		return nil, fmt.Errorf("容器 %s 未运行", inst.Container)
	}
	dbName = strings.TrimSpace(dbName)
	if err := validateDBIdent(dbName, "数据库名"); err != nil {
		return nil, err
	}

	bDir := filepath.Join(m.cfg.BackupsDir(), inst.Stack)
	if err := os.MkdirAll(bDir, 0o755); err != nil {
		return nil, err
	}
	ts := time.Now().Format("20060102-150405")
	filename := fmt.Sprintf("%s-%s-%s-%s.sql.gz", inst.Stack, inst.Type, dbName, ts)
	target := filepath.Join(bDir, filename)

	var cmd *exec.Cmd
	switch inst.Type {
	case "mysql":
		env := m.stackEnv(inst.Stack)
		user := "root"
		pass := env["MYSQL_ROOT_PASSWORD"]
		if pass == "" {
			user = inst.Username
			pass = inst.Password
		}
		cmd = exec.CommandContext(ctx, "docker", "exec",
			"-e", "MYSQL_PWD="+pass,
			inst.Container,
			"mysqldump", "--single-transaction", "--quick", "-u"+user, dbName,
		)
	case "postgres":
		cmd = exec.CommandContext(ctx, "docker", "exec",
			"-e", "PGPASSWORD="+inst.Password,
			inst.Container,
			"pg_dump", "-U", inst.Username, dbName,
		)
	default:
		return nil, errors.New("仅支持按库名备份 MySQL / PostgreSQL")
	}

	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return nil, err
	}
	gw := gzip.NewWriter(f)
	var stderr bytes.Buffer
	cmd.Stdout = gw
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	_ = gw.Close()
	_ = f.Close()
	if runErr != nil {
		_ = os.Remove(target)
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("导出数据库 %s 失败: %s", dbName, msg)
	}
	if keepCount > 0 {
		m.pruneBackups(bDir, fmt.Sprintf("%s-%s-%s-", inst.Stack, inst.Type, dbName), keepCount)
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

func (m *Manager) listSchemaNamesFast(ctx context.Context, inst *DatabaseInstance) []string {
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var out string
	var err error
	switch inst.Type {
	case "mysql":
		out, err = m.execMySQLAdmin(qCtx, inst, "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME NOT IN ('information_schema','mysql','performance_schema','sys') ORDER BY SCHEMA_NAME;")
	case "postgres":
		out, err = m.execPGAdmin(qCtx, inst, "SELECT datname FROM pg_database WHERE datistemplate = false AND datname != 'postgres' ORDER BY datname;")
	default:
		return nil
	}
	if err != nil {
		return nil
	}
	var names []string
	for _, ln := range strings.Split(strings.TrimSpace(out), "\n") {
		if s := strings.TrimSpace(ln); s != "" {
			names = append(names, s)
		}
	}
	return names
}
