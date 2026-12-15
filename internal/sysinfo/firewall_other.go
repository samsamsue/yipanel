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

type FirewallStatus struct {
	Backend        string          `json:"backend"`
	Active         bool            `json:"active"`
	DefaultIn      string          `json:"default_in,omitempty"`
	Message        string          `json:"message,omitempty"`
	Rules          []FirewallRule  `json:"rules"`
	ListeningPorts []ListeningPort `json:"listening_ports"`
}

func InspectFirewall(_ context.Context, _ map[int]string) FirewallStatus {
	return FirewallStatus{
		Backend:        "none",
		Message:        "防火墙管理仅在 Linux 宿主机上支持",
		Rules:          []FirewallRule{},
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
