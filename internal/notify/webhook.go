package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"ypanel/internal/store"
)

const (
	EventBackupFailed  = "backup.failed"
	EventBackupSuccess = "backup.success"
	EventStorageError  = "storage.error"
	EventCronFailed    = "cron.failed"
	EventDeployFailed   = "deploy.failed"
	EventSystemDiskHigh = "system.disk_high"
	EventSystemMemHigh  = "system.mem_high"
	EventContainerDown  = "container.down"
	EventCertExpiring   = "cert.expiring"
	EventTest           = "test"

	LevelError = "error"
	LevelInfo  = "info"
)

type Event struct {
	Type     string            `json:"event"`
	Level    string            `json:"level"` // error | info
	Title    string            `json:"title"`
	Message  string            `json:"message"`
	Target   string            `json:"target,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Time     time.Time         `json:"time"`
}

type Dispatcher struct {
	store  *store.Store
	client *http.Client
	host   string
}

func NewDispatcher(st *store.Store) *Dispatcher {
	h, _ := os.Hostname()
	if h == "" {
		h = "ypanel-host"
	}
	return &Dispatcher{
		store:  st,
		client: &http.Client{Timeout: 12 * time.Second},
		host:   h,
	}
}

// Emit dispatches an event asynchronously to all enabled webhooks subscribed to ev.Type.
func (d *Dispatcher) Emit(ev Event) {
	if d == nil || d.store == nil {
		return
	}
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	if ev.Level == "" {
		if strings.HasSuffix(ev.Type, ".failed") || strings.HasSuffix(ev.Type, ".error") || strings.HasSuffix(ev.Type, "_high") || strings.HasSuffix(ev.Type, ".down") || strings.HasSuffix(ev.Type, ".expiring") {
			ev.Level = LevelError
		} else {
			ev.Level = LevelInfo
		}
	}
	go d.dispatchSync(context.Background(), ev)
}

// EmitSync dispatches synchronously (useful in tests).
func (d *Dispatcher) EmitSync(ctx context.Context, ev Event) {
	if d == nil || d.store == nil {
		return
	}
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	if ev.Level == "" {
		if strings.HasSuffix(ev.Type, ".failed") || strings.HasSuffix(ev.Type, ".error") {
			ev.Level = LevelError
		} else {
			ev.Level = LevelInfo
		}
	}
	d.dispatchSync(ctx, ev)
}

func (d *Dispatcher) dispatchSync(ctx context.Context, ev Event) {
	hooks, err := d.store.ListWebhooks()
	if err != nil || len(hooks) == 0 {
		return
	}
	for _, wh := range hooks {
		if !wh.Enabled || !subscribes(wh.Events, ev.Type) {
			continue
		}
		_, _ = d.SendTo(ctx, wh, ev)
	}
}

// SendTest sends a test event to a single webhook regardless of subscription filters.
func (d *Dispatcher) SendTest(ctx context.Context, wh *store.Webhook) (*store.WebhookDelivery, error) {
	ev := Event{
		Type:    EventTest,
		Level:   LevelInfo,
		Title:   "YiPanel 告警通道测试通知",
		Message: "这是一条来自 YiPanel 的测试 Webhook 通知，说明当前通道已配置正常，可在备份或远程存储异常时第一时间收到告警。",
		Target:  wh.Name,
		Metadata: map[string]string{
			"channel":  wh.Name,
			"provider": wh.Provider,
		},
		Time: time.Now(),
	}
	return d.SendTo(ctx, wh, ev)
}

func (d *Dispatcher) SendTo(ctx context.Context, wh *store.Webhook, ev Event) (*store.WebhookDelivery, error) {
	start := time.Now()
	deliv := &store.WebhookDelivery{
		WebhookID: wh.ID,
		Webhook:   wh.Name,
		Event:     ev.Type,
		Title:     ev.Title,
		Status:    "ok",
	}

	req, err := d.buildRequest(ctx, wh, ev)
	if err != nil {
		deliv.Status = "fail"
		deliv.Error = err.Error()
		deliv.DurationMs = time.Since(start).Milliseconds()
		_ = d.store.RecordWebhookDelivery(deliv)
		return deliv, err
	}

	resp, err := d.client.Do(req)
	deliv.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		deliv.Status = "fail"
		deliv.Error = err.Error()
		_ = d.store.RecordWebhookDelivery(deliv)
		return deliv, err
	}
	defer resp.Body.Close()
	deliv.HTTPCode = resp.StatusCode
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		deliv.Status = "fail"
		msg := strings.TrimSpace(string(body))
		if msg != "" {
			deliv.Error = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, msg)
		} else {
			deliv.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		_ = d.store.RecordWebhookDelivery(deliv)
		return deliv, errors.New(deliv.Error)
	}

	// Check provider-specific JSON error codes (DingTalk errcode != 0, Feishu code != 0, WeCom errcode != 0)
	if errMsg := checkProviderRespError(wh.Provider, body); errMsg != "" {
		deliv.Status = "fail"
		deliv.Error = errMsg
		_ = d.store.RecordWebhookDelivery(deliv)
		return deliv, errors.New(errMsg)
	}

	_ = d.store.RecordWebhookDelivery(deliv)
	return deliv, nil
}

func subscribes(events []string, evType string) bool {
	if evType == EventTest {
		return true
	}
	for _, e := range events {
		if e == "*" || e == evType {
			return true
		}
	}
	return false
}

func (d *Dispatcher) formatSummaryText(ev Event) string {
	var b strings.Builder
	badge := "ℹ️"
	if ev.Level == LevelError {
		badge = "🚨"
	}
	fmt.Fprintf(&b, "%s %s\n", badge, ev.Title)
	fmt.Fprintf(&b, "主机: %s\n", d.host)
	fmt.Fprintf(&b, "事件: %s\n", ev.Type)
	if ev.Target != "" {
		fmt.Fprintf(&b, "目标: %s\n", ev.Target)
	}
	fmt.Fprintf(&b, "时间: %s\n", ev.Time.Format("2006-01-02 15:04:05"))
	if ev.Message != "" {
		fmt.Fprintf(&b, "详情: %s", ev.Message)
	}
	return b.String()
}

func (d *Dispatcher) buildRequest(ctx context.Context, wh *store.Webhook, ev Event) (*http.Request, error) {
	provider := strings.ToLower(strings.TrimSpace(wh.Provider))
	if provider == "" {
		provider = "generic"
	}
	rawURL := strings.TrimSpace(wh.URL)
	if rawURL == "" {
		return nil, errors.New("Webhook URL 不能为空")
	}

	var payload []byte
	targetURL := rawURL
	headers := map[string]string{
		"Content-Type":    "application/json; charset=utf-8",
		"User-Agent":      "YiPanel-Webhook/1.0",
		"X-YiPanel-Event": ev.Type,
	}

	switch provider {
	case "feishu":
		ts := strconv.FormatInt(ev.Time.Unix(), 10)
		templateColor := "blue"
		if ev.Level == LevelError {
			templateColor = "red"
		}
		card := map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"header": map[string]any{
					"title":    map[string]string{"tag": "plain_text", "content": ev.Title},
					"template": templateColor,
				},
				"elements": []map[string]any{
					{
						"tag":     "markdown",
						"content": fmt.Sprintf("**主机**：`%s`\n**事件**：`%s`\n**目标**：`%s`\n**时间**：%s\n\n%s", d.host, ev.Type, ev.Target, ev.Time.Format("2006-01-02 15:04:05"), ev.Message),
					},
				},
			},
		}
		if sec := strings.TrimSpace(wh.Secret); sec != "" {
			stringToSign := ts + "\n" + sec
			mac := hmac.New(sha256.New, []byte(stringToSign))
			card["timestamp"] = ts
			card["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
		}
		payload, _ = json.Marshal(card)

	case "dingtalk":
		if sec := strings.TrimSpace(wh.Secret); sec != "" {
			tsMs := strconv.FormatInt(ev.Time.UnixMilli(), 10)
			mac := hmac.New(sha256.New, []byte(sec))
			mac.Write([]byte(tsMs + "\n" + sec))
			sign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))
			sep := "?"
			if strings.Contains(targetURL, "?") {
				sep = "&"
			}
			targetURL = fmt.Sprintf("%s%stimestamp=%s&sign=%s", targetURL, sep, tsMs, sign)
		}
		md := map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"title": ev.Title,
				"text":  fmt.Sprintf("### %s\n- **主机**：`%s`\n- **事件**：`%s`\n- **目标**：`%s`\n- **时间**：%s\n\n> %s", ev.Title, d.host, ev.Type, ev.Target, ev.Time.Format("2006-01-02 15:04:05"), ev.Message),
			},
		}
		payload, _ = json.Marshal(md)

	case "wecom":
		color := "info"
		if ev.Level == LevelError {
			color = "warning"
		}
		md := map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"content": fmt.Sprintf("### <font color=\"%s\">%s</font>\n> 主机：`%s`\n> 事件：`%s`\n> 目标：`%s`\n> 时间：%s\n\n%s", color, ev.Title, d.host, ev.Type, ev.Target, ev.Time.Format("2006-01-02 15:04:05"), ev.Message),
			},
		}
		payload, _ = json.Marshal(md)

	case "slack":
		color := "#2563eb"
		if ev.Level == LevelError {
			color = "#dc2626"
		}
		body := map[string]any{
			"text": ev.Title,
			"attachments": []map[string]any{
				{
					"color": color,
					"text":  d.formatSummaryText(ev),
					"ts":    ev.Time.Unix(),
				},
			},
		}
		payload, _ = json.Marshal(body)

	case "discord":
		color := 2563051 // blue
		if ev.Level == LevelError {
			color = 14427686 // red
		}
		body := map[string]any{
			"embeds": []map[string]any{
				{
					"title":       ev.Title,
					"description": ev.Message,
					"color":       color,
					"fields": []map[string]any{
						{"name": "Host", "value": d.host, "inline": true},
						{"name": "Event", "value": ev.Type, "inline": true},
						{"name": "Target", "value": nonEmpty(ev.Target, "-"), "inline": true},
					},
					"timestamp": ev.Time.UTC().Format(time.RFC3339),
				},
			},
		}
		payload, _ = json.Marshal(body)

	case "telegram":
		// Support either full sendMessage URL or bot token directly
		if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
			targetURL = "https://api.telegram.org/bot" + targetURL + "/sendMessage"
		} else if !strings.Contains(targetURL, "/sendMessage") {
			targetURL = strings.TrimRight(targetURL, "/") + "/sendMessage"
		}
		if strings.TrimSpace(wh.ChatID) == "" {
			return nil, errors.New("Telegram 通道必须填写 Chat ID")
		}
		body := map[string]any{
			"chat_id": wh.ChatID,
			"text":    d.formatSummaryText(ev),
		}
		payload, _ = json.Marshal(body)

	default: // generic
		body := map[string]any{
			"source":    "ypanel",
			"host":      d.host,
			"event":     ev.Type,
			"level":     ev.Level,
			"title":     ev.Title,
			"message":   ev.Message,
			"target":    ev.Target,
			"metadata":  ev.Metadata,
			"timestamp": ev.Time.UTC().Format(time.RFC3339),
		}
		payload, _ = json.Marshal(body)
		if sec := strings.TrimSpace(wh.Secret); sec != "" {
			mac := hmac.New(sha256.New, []byte(sec))
			mac.Write(payload)
			headers["X-YiPanel-Signature-256"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func checkProviderRespError(provider string, body []byte) string {
	if len(body) == 0 {
		return ""
	}
	switch strings.ToLower(provider) {
	case "dingtalk", "wecom":
		var r struct {
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if json.Unmarshal(body, &r) == nil && r.ErrCode != 0 {
			return fmt.Sprintf("errcode=%d: %s", r.ErrCode, r.ErrMsg)
		}
	case "feishu":
		var r struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(body, &r) == nil && r.Code != 0 {
			return fmt.Sprintf("code=%d: %s", r.Code, r.Msg)
		}
	case "telegram":
		var r struct {
			OK          bool   `json:"ok"`
			Description string `json:"description"`
		}
		if json.Unmarshal(body, &r) == nil && !r.OK && r.Description != "" {
			return r.Description
		}
	}
	return ""
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
