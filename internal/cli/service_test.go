package cli

import "testing"

func TestRequireLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:7878": true, "localhost:7878": true, "[::1]:7878": true,
		"0.0.0.0:7878": false, "192.168.1.5:7878": false, ":7878": false, "nope": false,
	} {
		if err := requireLoopback(addr); (err == nil) != ok {
			t.Errorf("requireLoopback(%q) = %v, want ok=%v", addr, err, ok)
		}
	}
}
