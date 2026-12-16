//go:build !linux

package sysinfo

import (
	"context"
	"fmt"
)

type ListeningPort struct {
	Port    int    `json:"port"`
	Proto   string `json:"proto"`
	Bind    string `json:"bind"`
	Process string `json:"process"`
	Exposed bool   `json:"exposed"`
	Label   string `json:"label,omitempty"`
}

type FirewallRule struct {
	ID      string `json:"id"`
	To      string `json:"to"`
	Action  string `json:"action"`
	From    string `json:"from"`
	Comment string `json:"comment,omitempty"`
}

type BlockedIP struct {
	IP      string `json:"ip"`
	RuleID  string `json:"rule_id,omitempty"`
	Comment string `json:"comment,omitempty"`
	Backend string `json:"backend,omitempty"`
}

type FirewallStatus struct {
	Backend        string          `json:"backend"`
	Active         bool            `json:"active"`
	DefaultIn      string          `json:"default_in,omitempty"`
	Message        string          `json:"message,omitempty"`
	Rules          []FirewallRule  `json:"rules"`
	BlockedIPs     []BlockedIP     `json:"blocked_ips"`
	ListeningPorts []ListeningPort `json:"listening_ports"`
}

func InspectFirewall(_ context.Context, _ map[int]string) FirewallStatus {
	return FirewallStatus{
		Backend:        "none",
		Message:        "防火墙管理仅在 Linux 宿主机上支持",
		Rules:          []FirewallRule{},
		BlockedIPs:     []BlockedIP{},
		ListeningPorts: []ListeningPort{},
	}
}

func AddFirewallRule(_ context.Context, _, _, _, _ string, _ []int) error {
	return fmt.Errorf("防火墙管理仅在 Linux 宿主机上支持")
}

func DeleteFirewallRule(_ context.Context, _ string) error {
	return fmt.Errorf("防火墙管理仅在 Linux 宿主机上支持")
}

func SetFirewallEnabled(_ context.Context, _ bool, _ []int) error {
	return fmt.Errorf("防火墙管理仅在 Linux 宿主机上支持")
}

func BlockIP(ctx context.Context, rawIP, callerIP, comment string) error {
	return fmt.Errorf("当前系统不支持宿主机防火墙封禁 IP")
}

func UnblockIP(ctx context.Context, rawIP string) error {
	return fmt.Errorf("当前系统不支持宿主机防火墙解封 IP")
}
