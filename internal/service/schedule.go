package service

import (
	"bytes"
	"context"
	"text/template"
)

// BackupLabel identifies the daily backup LaunchAgent.
const BackupLabel = Label + ".backup"

// Schedule describes a command launchd runs once a day. A run missed while the
// Mac sleeps happens on wake; one missed while it is off does not.
type Schedule struct {
	Args         []string // executable and arguments
	Hour, Minute int
	LogFile      string
}

var scheduleTmpl = template.Must(template.New("schedule").Funcs(template.FuncMap{"x": escape}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{x .Label}}</string>
	<key>ProgramArguments</key>
	<array>
{{- range .Args}}
		<string>{{x .}}</string>
{{- end}}
	</array>
	<key>StartCalendarInterval</key>
	<dict>
		<key>Hour</key>
		<integer>{{.Hour}}</integer>
		<key>Minute</key>
		<integer>{{.Minute}}</integer>
	</dict>
	<key>StandardOutPath</key>
	<string>{{x .Log}}</string>
	<key>StandardErrorPath</key>
	<string>{{x .Log}}</string>
</dict>
</plist>
`))

// SchedulePlist renders the LaunchAgent definition of a daily command.
func SchedulePlist(label string, s Schedule) ([]byte, error) {
	var b bytes.Buffer
	err := scheduleTmpl.Execute(&b, map[string]any{"Label": label, "Args": s.Args, "Hour": s.Hour, "Minute": s.Minute, "Log": s.LogFile})
	return b.Bytes(), err
}

// InstallSchedule installs or replaces the manager's agent with a daily one.
func (m *Manager) InstallSchedule(ctx context.Context, s Schedule) error {
	plist, err := SchedulePlist(m.label(), s)
	if err != nil {
		return err
	}
	return m.load(ctx, plist, s.LogFile)
}
