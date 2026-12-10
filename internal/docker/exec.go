package docker

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var validCtrRefRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

type ExecResult struct {
	ExitCode   int    `json:"exit_code"`
	Cwd        string `json:"cwd"`
	DurationMs int64  `json:"duration_ms"`
}

// ExecStream runs a shell command inside a running Docker container, streaming combined stdout/stderr
// line-by-line via onLine and returning the updated working directory and exit code.
func (c *Client) ExecStream(ctx context.Context, containerRef, cmdStr, cwd, shell string, onLine func(string)) (ExecResult, error) {
	ref := strings.TrimSpace(containerRef)
	if !validCtrRefRe.MatchString(ref) {
		return ExecResult{}, fmt.Errorf("无效的容器标识")
	}
	cmdStr = strings.TrimSpace(cmdStr)
	if cmdStr == "" {
		return ExecResult{}, fmt.Errorf("命令不能为空")
	}
	if shell != "/bin/bash" && shell != "/bin/sh" {
		shell = "/bin/sh"
	}
	if cwd == "" {
		cwd = "/"
	}

	nonceBytes := make([]byte, 6)
	_, _ = rand.Read(nonceBytes)
	marker := "__YP_EXEC_END_" + hex.EncodeToString(nonceBytes) + "__:"

	// Wrap command so we capture final exit code and post-execution working directory
	wrapped := fmt.Sprintf("cd %s 2>/dev/null || true; %s\n__yp_ec=$?\nprintf '\\n%s%%d:%%s\\n' \"$__yp_ec\" \"$(pwd)\"",
		shellSingleQuote(cwd), cmdStr, marker)

	t0 := time.Now()
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", ref, shell, "-c", wrapped)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ExecResult{}, err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		return ExecResult{}, fmt.Errorf("无法启动 docker exec：%w", err)
	}

	res := ExecResult{ExitCode: 0, Cwd: cwd}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if idx := strings.Index(line, marker); idx >= 0 {
			prefix := line[:idx]
			if prefix != "" && onLine != nil {
				onLine(prefix)
			}
			tail := line[idx+len(marker):]
			parts := strings.SplitN(tail, ":", 2)
			if len(parts) == 2 {
				if ec, pErr := strconv.Atoi(strings.TrimSpace(parts[0])); pErr == nil {
					res.ExitCode = ec
				}
				if p := strings.TrimSpace(parts[1]); p != "" {
					res.Cwd = p
				}
			}
			continue
		}
		if onLine != nil {
			onLine(line)
		}
	}
	_, _ = io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait()
	res.DurationMs = time.Since(t0).Milliseconds()

	if ctx.Err() != nil {
		return res, fmt.Errorf("命令执行超时或已中止")
	}
	if waitErr != nil && res.ExitCode == 0 {
		// e.g. container stopped or shell missing
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			res.ExitCode = exitErr.ExitCode()
		} else {
			return res, waitErr
		}
	}
	return res, nil
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
