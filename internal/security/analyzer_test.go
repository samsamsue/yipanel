package security

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSSHAndBreachDetection(t *testing.T) {
	lines := []string{
		"Dec 15 03:12:01 vps sshd[101]: Failed password for root from 203.0.113.10 port 51234 ssh2",
		"Dec 15 03:12:03 vps sshd[102]: Failed password for invalid user admin from 203.0.113.10 port 51235 ssh2",
		"Dec 15 03:12:05 vps sshd[103]: Invalid user oracle from 203.0.113.10 port 51236",
		"Dec 15 03:12:09 vps sshd[104]: Accepted password for root from 203.0.113.10 port 51237 ssh2",
		"Dec 15 04:01:00 vps sshd[105]: Accepted publickey for root from 198.51.100.2 port 40000 ssh2",
	}
	rep := ThreatReport{}
	parseSSHLines(lines, &rep)
	finalizeReport(&rep)

	if rep.SSHFailedTotal != 3 {
		t.Fatalf("expected 3 SSH failures, got %d", rep.SSHFailedTotal)
	}
	if rep.ThreatLevel != "critical" || len(rep.SSHBreachSuspects) != 1 || rep.SSHBreachSuspects[0] != "203.0.113.10" {
		t.Fatalf("expected critical breach for 203.0.113.10, got level=%s suspects=%v", rep.ThreatLevel, rep.SSHBreachSuspects)
	}
	for _, mode := range []string{"normal", "humorous", "tense"} {
		nar, ok := rep.Narratives[mode]
		if !ok || nar.Headline == "" || len(nar.Paragraphs) == 0 {
			t.Fatalf("missing narrative for mode %s: %+v", mode, nar)
		}
		if !strings.Contains(nar.Headline+strings.Join(nar.Paragraphs, " "), "203.0.113.10") {
			t.Fatalf("narrative %s did not mention attacker IP", mode)
		}
	}
}

func TestParseCaddyLogsAndThreeModes(t *testing.T) {
	dir := t.TempDir()
	logContent := strings.Join([]string{
		`{"ts":1797320000,"status":404,"request":{"remote_ip":"172.22.0.1","uri":"/.env","method":"GET","headers":{"Cf-Connecting-Ip":["198.51.100.77"],"User-Agent":["python-requests/2.31"]}}}`,
		`{"ts":1797320005,"status":403,"request":{"remote_ip":"172.22.0.1","uri":"/wp-login.php","method":"POST","headers":{"Cf-Connecting-Ip":["198.51.100.77"],"User-Agent":["Scrapy/2.11"]}}}`,
		`{"ts":1797320010,"status":200,"request":{"remote_ip":"172.22.0.1","uri":"/","method":"GET","headers":{"Cf-Connecting-Ip":["198.51.100.99"],"User-Agent":["Mozilla/5.0"]}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "site-1.log"), []byte(logContent), 0o644); err != nil {
		t.Fatal(err)
	}

	rep := ThreatReport{}
	scanned := parseCaddyLogs(dir, &rep)
	finalizeReport(&rep)

	if len(scanned) != 1 || rep.WebProbeTotal != 2 || rep.WebBlocked403 != 1 {
		t.Fatalf("unexpected web stats: scanned=%v total=%d blocked=%d", scanned, rep.WebProbeTotal, rep.WebBlocked403)
	}
	if len(rep.TopWebScanners) != 1 || rep.TopWebScanners[0].IP != "198.51.100.77" {
		t.Fatalf("expected Cf-Connecting-Ip extraction 198.51.100.77, got %+v", rep.TopWebScanners)
	}
}

func TestDemoReportGeneratesDistinctTones(t *testing.T) {
	rep := BuildDemoReport(Posture{FirewallActive: true, TOTPEnabled: true})
	if rep.Narratives["normal"].Headline == rep.Narratives["humorous"].Headline ||
		rep.Narratives["humorous"].Headline == rep.Narratives["tense"].Headline {
		t.Fatalf("expected 3 distinct narrative headlines")
	}
}
