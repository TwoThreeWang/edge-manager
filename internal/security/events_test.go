package security

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCrowdSecLogPrivacyAndLimits(t *testing.T) {
	raw := `{"when":"10:05","host":"a.example","remote":"203.0.113.4","method":"GET","uri":"/mg/collect?id=private","status":200,"referer":"private","user_agent":"private"}`
	lines := LogLines(raw+"\nmalformed private\n", "access")
	if len(lines) != 2 || strings.Contains(strings.Join(lines, ""), "private") || !strings.Contains(lines[1], "/mg/collect  200") {
		t.Fatal(lines)
	}
	lines = LogLines(strings.Repeat("x\n", 201)+"Authorization: Bearer private\nmsg=/x?id=private\napi_key: private", "engine")
	if len(lines) != 200 || strings.Contains(strings.Join(lines, ""), "private") {
		t.Fatal(lines)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "access.log")
	if e := os.WriteFile(file, []byte(strings.Repeat("x", 600<<10)+"\n"+raw), 0600); e != nil {
		t.Fatal(e)
	}
	if s, e := ReadLogTail(file); e != nil || s != raw {
		t.Fatalf("bad tail %v %d", e, len(s))
	}
	if e := os.Symlink(file, file+"link"); e != nil {
		t.Fatal(e)
	}
	if _, e := ReadLogTail(file + "link"); e == nil {
		t.Fatal("symlink accepted")
	}
}
