package storage

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Minimal pure-Go SFTP v3 client over golang.org/x/crypto/ssh (no external SFTP SDK needed).
const (
	sftpInit     = 1
	sftpVersion  = 2
	sftpOpen     = 3
	sftpClose    = 4
	sftpRead     = 5
	sftpWrite    = 6
	sftpOpenDir  = 11
	sftpReadDir  = 12
	sftpRemove   = 13
	sftpMkdir    = 14
	sftpStat     = 17
	sftpStatus   = 101
	sftpHandle   = 102
	sftpData     = 103
	sftpName     = 104
	sftpAttrs    = 105

	sftpFxOK  = 0
	sftpFxEOF = 1

	sftpFxfRead  = 0x00000001
	sftpFxfWrite = 0x00000002
	sftpFxfCreat = 0x00000008
	sftpFxfTrunc = 0x00000010

	sftpAttrSize        = 0x00000001
	sftpAttrUIDGID      = 0x00000002
	sftpAttrPermissions = 0x00000004
	sftpAttrACModTime   = 0x00000008
	sftpAttrExtended    = 0x80000000
)

type sftpDriver struct {
	host       string
	port       int
	username   string
	password   string
	privateKey string
	basePath   string
}

func newSFTPDriver(cfg Config) (*sftpDriver, error) {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return nil, errors.New("SFTP 主机地址不能为空")
	}
	port := cfg.Port
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(cfg.Username)
	if user == "" {
		return nil, errors.New("SFTP 用户名不能为空")
	}
	if strings.TrimSpace(cfg.Password) == "" && strings.TrimSpace(cfg.PrivateKey) == "" {
		return nil, errors.New("请提供 SFTP 密码或 SSH 私钥")
	}
	bp := strings.ReplaceAll(strings.TrimSpace(cfg.BasePath), "\\", "/")
	if bp == "" {
		bp = "."
	} else {
		bp = strings.TrimRight(bp, "/")
		if bp == "" {
			bp = "/"
		}
	}
	return &sftpDriver{
		host:       host,
		port:       port,
		username:   user,
		password:   cfg.Password,
		privateKey: cfg.PrivateKey,
		basePath:   bp,
	}, nil
}

func (d *sftpDriver) fullPath(rel string) string {
	rel = strings.Trim(strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"), "/")
	if d.basePath == "." || d.basePath == "" {
		if rel == "" {
			return "."
		}
		return rel
	}
	if rel == "" {
		return d.basePath
	}
	if d.basePath == "/" {
		return "/" + rel
	}
	return d.basePath + "/" + rel
}

type sftpConn struct {
	sshCli  *ssh.Client
	session *ssh.Session
	stdin   io.WriteCloser
	stdout  io.Reader
	reqID   uint32
}

func (d *sftpDriver) connect(ctx context.Context) (*sftpConn, error) {
	var auths []ssh.AuthMethod
	if strings.TrimSpace(d.privateKey) != "" {
		signer, err := ssh.ParsePrivateKey([]byte(d.privateKey))
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if d.password != "" {
		auths = append(auths, ssh.Password(d.password))
		auths = append(auths, ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
			ans := make([]string, len(questions))
			for i := range questions {
				ans[i] = d.password
			}
			return ans, nil
		}))
	}
	sshCfg := &ssh.ClientConfig{
		User:            d.username,
		Auth:            auths,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         15 * time.Second,
	}
	addr := net.JoinHostPort(d.host, strconv.Itoa(d.port))
	dialer := net.Dialer{Timeout: 15 * time.Second}
	netConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("连接 SFTP (%s) 失败: %w", addr, err)
	}
	c, chans, reqs, err := ssh.NewClientConn(netConn, addr, sshCfg)
	if err != nil {
		_ = netConn.Close()
		return nil, fmt.Errorf("SFTP SSH 认证失败: %w", err)
	}
	sshCli := ssh.NewClient(c, chans, reqs)
	sess, err := sshCli.NewSession()
	if err != nil {
		_ = sshCli.Close()
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		_ = sshCli.Close()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		_ = sshCli.Close()
		return nil, err
	}
	if err := sess.RequestSubsystem("sftp"); err != nil {
		_ = sess.Close()
		_ = sshCli.Close()
		return nil, fmt.Errorf("启动 SFTP 子系统失败: %w", err)
	}

	sc := &sftpConn{sshCli: sshCli, session: sess, stdin: stdin, stdout: stdout}
	// Send SSH_FXP_INIT (version 3)
	var initPayload [4]byte
	binary.BigEndian.PutUint32(initPayload[:], 3)
	if err := sc.sendRaw(sftpInit, initPayload[:]); err != nil {
		sc.close()
		return nil, err
	}
	typ, _, err := sc.recvPacket()
	if err != nil {
		sc.close()
		return nil, fmt.Errorf("SFTP 握手失败: %w", err)
	}
	if typ != sftpVersion {
		sc.close()
		return nil, fmt.Errorf("SFTP 握手返回未知包类型 %d", typ)
	}
	return sc, nil
}

func (sc *sftpConn) close() {
	if sc.stdin != nil {
		_ = sc.stdin.Close()
	}
	if sc.session != nil {
		_ = sc.session.Close()
	}
	if sc.sshCli != nil {
		_ = sc.sshCli.Close()
	}
}

func (sc *sftpConn) nextID() uint32 {
	sc.reqID++
	return sc.reqID
}

func (sc *sftpConn) sendRaw(typ byte, payload []byte) error {
	hdr := make([]byte, 5)
	binary.BigEndian.PutUint32(hdr[0:4], uint32(1+len(payload)))
	hdr[4] = typ
	if _, err := sc.stdin.Write(hdr); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := sc.stdin.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func (sc *sftpConn) recvPacket() (byte, []byte, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(sc.stdout, lenBuf[:]); err != nil {
		return 0, nil, err
	}
	pktLen := binary.BigEndian.Uint32(lenBuf[:])
	if pktLen < 1 || pktLen > 16<<20 {
		return 0, nil, fmt.Errorf("SFTP 包长度异常: %d", pktLen)
	}
	buf := make([]byte, pktLen)
	if _, err := io.ReadFull(sc.stdout, buf); err != nil {
		return 0, nil, err
	}
	return buf[0], buf[1:], nil
}

func appendU32(b []byte, v uint32) []byte {
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], v)
	return append(b, tmp[:]...)
}

func appendU64(b []byte, v uint64) []byte {
	var tmp [8]byte
	binary.BigEndian.PutUint64(tmp[:], v)
	return append(b, tmp[:]...)
}

func appendStr(b []byte, s string) []byte {
	b = appendU32(b, uint32(len(s)))
	return append(b, s...)
}

func appendBytes(b, data []byte) []byte {
	b = appendU32(b, uint32(len(data)))
	return append(b, data...)
}

func readU32(r *bytes.Reader) (uint32, error) {
	var tmp [4]byte
	if _, err := io.ReadFull(r, tmp[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(tmp[:]), nil
}

func readU64(r *bytes.Reader) (uint64, error) {
	var tmp [8]byte
	if _, err := io.ReadFull(r, tmp[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(tmp[:]), nil
}

func readStr(r *bytes.Reader) (string, error) {
	n, err := readU32(r)
	if err != nil {
		return "", err
	}
	if n > 4<<20 {
		return "", errors.New("SFTP 字符串过长")
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

type sftpFileAttrs struct {
	Size  int64
	Mode  uint32
	MTime int64
}

func readAttrs(r *bytes.Reader) (sftpFileAttrs, error) {
	var a sftpFileAttrs
	flags, err := readU32(r)
	if err != nil {
		return a, err
	}
	if flags&sftpAttrSize != 0 {
		sz, err := readU64(r)
		if err != nil {
			return a, err
		}
		a.Size = int64(sz)
	}
	if flags&sftpAttrUIDGID != 0 {
		if _, err := readU32(r); err != nil {
			return a, err
		}
		if _, err := readU32(r); err != nil {
			return a, err
		}
	}
	if flags&sftpAttrPermissions != 0 {
		m, err := readU32(r)
		if err != nil {
			return a, err
		}
		a.Mode = m
	}
	if flags&sftpAttrACModTime != 0 {
		if _, err := readU32(r); err != nil {
			return a, err
		}
		mt, err := readU32(r)
		if err != nil {
			return a, err
		}
		a.MTime = int64(mt)
	}
	if flags&sftpAttrExtended != 0 {
		cnt, err := readU32(r)
		if err != nil {
			return a, err
		}
		for i := uint32(0); i < cnt; i++ {
			if _, err := readStr(r); err != nil {
				return a, err
			}
			if _, err := readStr(r); err != nil {
				return a, err
			}
		}
	}
	return a, nil
}

func parseSFTPStatus(payload []byte) (uint32, string) {
	r := bytes.NewReader(payload)
	_, _ = readU32(r) // reqID
	code, err := readU32(r)
	if err != nil {
		return 4, "未知 SFTP 状态"
	}
	msg, _ := readStr(r)
	return code, msg
}

func (sc *sftpConn) mkdirAll(dir string) {
	if dir == "" || dir == "." || dir == "/" {
		return
	}
	isAbs := strings.HasPrefix(dir, "/")
	parts := strings.Split(strings.Trim(dir, "/"), "/")
	cur := ""
	if isAbs {
		cur = "/"
	}
	for _, p := range parts {
		if p == "" {
			continue
		}
		if cur == "" || cur == "/" {
			cur += p
		} else {
			cur += "/" + p
		}
		var b []byte
		b = appendU32(b, sc.nextID())
		b = appendStr(b, cur)
		b = appendU32(b, 0) // attrs flags = 0
		if err := sc.sendRaw(sftpMkdir, b); err == nil {
			_, _, _ = sc.recvPacket()
		}
	}
}

func (sc *sftpConn) statPath(p string) (sftpFileAttrs, error) {
	var b []byte
	b = appendU32(b, sc.nextID())
	b = appendStr(b, p)
	if err := sc.sendRaw(sftpStat, b); err != nil {
		return sftpFileAttrs{}, err
	}
	typ, payload, err := sc.recvPacket()
	if err != nil {
		return sftpFileAttrs{}, err
	}
	if typ == sftpAttrs {
		r := bytes.NewReader(payload)
		_, _ = readU32(r)
		return readAttrs(r)
	}
	code, msg := parseSFTPStatus(payload)
	return sftpFileAttrs{}, fmt.Errorf("SFTP STAT 失败 (code %d): %s", code, msg)
}

func (sc *sftpConn) closeHandle(h []byte) {
	var b []byte
	b = appendU32(b, sc.nextID())
	b = appendBytes(b, h)
	if err := sc.sendRaw(sftpClose, b); err == nil {
		_, _, _ = sc.recvPacket()
	}
}

func (d *sftpDriver) Test(ctx context.Context) error {
	sc, err := d.connect(ctx)
	if err != nil {
		return err
	}
	defer sc.close()
	target := d.fullPath("")
	if _, err := sc.statPath(target); err != nil {
		sc.mkdirAll(target)
		if _, err2 := sc.statPath(target); err2 != nil {
			return fmt.Errorf("SFTP 目录 %s 不可访问: %w", target, err2)
		}
	}
	return nil
}

func (d *sftpDriver) Upload(ctx context.Context, relPath string, r io.Reader, size int64) error {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return errors.New("上传路径无效")
	}
	sc, err := d.connect(ctx)
	if err != nil {
		return err
	}
	defer sc.close()

	full := d.fullPath(clean)
	sc.mkdirAll(path.Dir(full))

	var ob []byte
	ob = appendU32(ob, sc.nextID())
	ob = appendStr(ob, full)
	ob = appendU32(ob, sftpFxfWrite|sftpFxfCreat|sftpFxfTrunc)
	ob = appendU32(ob, 0) // attrs flags
	if err := sc.sendRaw(sftpOpen, ob); err != nil {
		return err
	}
	typ, payload, err := sc.recvPacket()
	if err != nil {
		return err
	}
	if typ != sftpHandle {
		code, msg := parseSFTPStatus(payload)
		return fmt.Errorf("SFTP 打开远程文件失败 (code %d): %s", code, msg)
	}
	hr := bytes.NewReader(payload)
	_, _ = readU32(hr)
	hStr, err := readStr(hr)
	if err != nil {
		return err
	}
	handle := []byte(hStr)
	defer sc.closeHandle(handle)

	buf := make([]byte, 32*1024)
	var offset uint64
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, rErr := r.Read(buf)
		if n > 0 {
			var wb []byte
			wb = appendU32(wb, sc.nextID())
			wb = appendBytes(wb, handle)
			wb = appendU64(wb, offset)
			wb = appendBytes(wb, buf[:n])
			if err := sc.sendRaw(sftpWrite, wb); err != nil {
				return err
			}
			rt, rp, err := sc.recvPacket()
			if err != nil {
				return err
			}
			if rt == sftpStatus {
				code, msg := parseSFTPStatus(rp)
				if code != sftpFxOK {
					return fmt.Errorf("SFTP 写入失败 (code %d): %s", code, msg)
				}
			}
			offset += uint64(n)
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return rErr
		}
	}
	return nil
}

type sftpReadCloser struct {
	sc     *sftpConn
	handle []byte
	offset uint64
	buf    []byte
	eof    bool
}

func (sr *sftpReadCloser) Read(p []byte) (int, error) {
	if len(sr.buf) > 0 {
		n := copy(p, sr.buf)
		sr.buf = sr.buf[n:]
		return n, nil
	}
	if sr.eof {
		return 0, io.EOF
	}
	var rb []byte
	rb = appendU32(rb, sr.sc.nextID())
	rb = appendBytes(rb, sr.handle)
	rb = appendU64(rb, sr.offset)
	rb = appendU32(rb, 32*1024)
	if err := sr.sc.sendRaw(sftpRead, rb); err != nil {
		return 0, err
	}
	typ, payload, err := sr.sc.recvPacket()
	if err != nil {
		return 0, err
	}
	if typ == sftpStatus {
		code, msg := parseSFTPStatus(payload)
		if code == sftpFxEOF {
			sr.eof = true
			return 0, io.EOF
		}
		return 0, fmt.Errorf("SFTP 读取失败 (code %d): %s", code, msg)
	}
	if typ != sftpData {
		return 0, fmt.Errorf("SFTP 读取返回异常包类型 %d", typ)
	}
	dr := bytes.NewReader(payload)
	_, _ = readU32(dr)
	dLen, err := readU32(dr)
	if err != nil {
		return 0, err
	}
	data := make([]byte, dLen)
	if _, err := io.ReadFull(dr, data); err != nil {
		return 0, err
	}
	if len(data) == 0 {
		sr.eof = true
		return 0, io.EOF
	}
	sr.offset += uint64(len(data))
	n := copy(p, data)
	if n < len(data) {
		sr.buf = data[n:]
	}
	return n, nil
}

func (sr *sftpReadCloser) Close() error {
	if sr.sc != nil {
		if len(sr.handle) > 0 {
			sr.sc.closeHandle(sr.handle)
			sr.handle = nil
		}
		sr.sc.close()
		sr.sc = nil
	}
	return nil
}

func (d *sftpDriver) Download(ctx context.Context, relPath string) (io.ReadCloser, int64, error) {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return nil, 0, errors.New("下载路径无效")
	}
	sc, err := d.connect(ctx)
	if err != nil {
		return nil, 0, err
	}
	full := d.fullPath(clean)
	attrs, _ := sc.statPath(full)

	var ob []byte
	ob = appendU32(ob, sc.nextID())
	ob = appendStr(ob, full)
	ob = appendU32(ob, sftpFxfRead)
	ob = appendU32(ob, 0)
	if err := sc.sendRaw(sftpOpen, ob); err != nil {
		sc.close()
		return nil, 0, err
	}
	typ, payload, err := sc.recvPacket()
	if err != nil {
		sc.close()
		return nil, 0, err
	}
	if typ != sftpHandle {
		code, msg := parseSFTPStatus(payload)
		sc.close()
		return nil, 0, fmt.Errorf("SFTP 打开文件失败 (code %d): %s", code, msg)
	}
	hr := bytes.NewReader(payload)
	_, _ = readU32(hr)
	hStr, err := readStr(hr)
	if err != nil {
		sc.close()
		return nil, 0, err
	}
	return &sftpReadCloser{sc: sc, handle: []byte(hStr)}, attrs.Size, nil
}

func (d *sftpDriver) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	cleanPref, err := SanitizeRelPath(prefix)
	if err != nil {
		return nil, err
	}
	sc, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer sc.close()

	dir := d.fullPath(cleanPref)
	var ob []byte
	ob = appendU32(ob, sc.nextID())
	ob = appendStr(ob, dir)
	if err := sc.sendRaw(sftpOpenDir, ob); err != nil {
		return nil, err
	}
	typ, payload, err := sc.recvPacket()
	if err != nil {
		return nil, err
	}
	if typ != sftpHandle {
		code, msg := parseSFTPStatus(payload)
		if code == 2 { // SSH_FX_NO_SUCH_FILE
			return []ObjectInfo{}, nil
		}
		return nil, fmt.Errorf("SFTP 打开目录失败 (code %d): %s", code, msg)
	}
	hr := bytes.NewReader(payload)
	_, _ = readU32(hr)
	hStr, err := readStr(hr)
	if err != nil {
		return nil, err
	}
	handle := []byte(hStr)
	defer sc.closeHandle(handle)

	var out []ObjectInfo
	for {
		var rb []byte
		rb = appendU32(rb, sc.nextID())
		rb = appendBytes(rb, handle)
		if err := sc.sendRaw(sftpReadDir, rb); err != nil {
			return nil, err
		}
		rt, rp, err := sc.recvPacket()
		if err != nil {
			return nil, err
		}
		if rt == sftpStatus {
			code, msg := parseSFTPStatus(rp)
			if code == sftpFxEOF {
				break
			}
			return nil, fmt.Errorf("SFTP 读取目录失败 (code %d): %s", code, msg)
		}
		if rt != sftpName {
			break
		}
		nr := bytes.NewReader(rp)
		_, _ = readU32(nr)
		cnt, err := readU32(nr)
		if err != nil {
			break
		}
		for i := uint32(0); i < cnt; i++ {
			name, err := readStr(nr)
			if err != nil {
				break
			}
			_, err = readStr(nr) // longname
			if err != nil {
				break
			}
			attrs, err := readAttrs(nr)
			if err != nil {
				break
			}
			if name == "." || name == ".." {
				continue
			}
			isDir := (attrs.Mode & 0170000) == 0040000
			key := name
			if cleanPref != "" {
				key = cleanPref + "/" + name
			}
			out = append(out, ObjectInfo{
				Key:     key,
				Name:    name,
				Size:    attrs.Size,
				ModTime: attrs.MTime,
				IsDir:   isDir,
			})
		}
	}
	sortObjects(out)
	return out, nil
}

func (d *sftpDriver) Delete(ctx context.Context, relPath string) error {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return errors.New("删除路径无效")
	}
	sc, err := d.connect(ctx)
	if err != nil {
		return err
	}
	defer sc.close()
	var b []byte
	b = appendU32(b, sc.nextID())
	b = appendStr(b, d.fullPath(clean))
	if err := sc.sendRaw(sftpRemove, b); err != nil {
		return err
	}
	_, payload, err := sc.recvPacket()
	if err != nil {
		return err
	}
	code, msg := parseSFTPStatus(payload)
	if code != sftpFxOK && code != 2 {
		return fmt.Errorf("SFTP 删除失败 (code %d): %s", code, msg)
	}
	return nil
}
