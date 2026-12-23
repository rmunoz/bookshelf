package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSchedule(t *testing.T) {
	dir := t.TempDir()
	var calls []string
	m := &Manager{AgentsDir: dir, UID: 501, Name: BackupLabel, Run: func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		return nil, nil
	}}
	err := m.InstallSchedule(t.Context(), Schedule{Args: []string{"/bin/bookshelf", "backup", "--remote"}, Hour: 13, Minute: 5, LogFile: filepath.Join(dir, "log", "b.log")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, BackupLabel+".plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{BackupLabel, "<string>--remote</string>", "<integer>13</integer>", "<integer>5</integer>"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("plist lacks %q:\n%s", want, b)
		}
	}
	if last := calls[len(calls)-1]; !strings.HasPrefix(last, "bootstrap gui/501 ") {
		t.Errorf("last launchctl call = %q", last)
	}
}
