package status

import "testing"

func TestResidentMemory(t *testing.T) {
	rows := parseProcesses("123 12 /usr/bin/foo\n  45 80 /Applications/Test App\nbad\n")
	if len(rows) != 2 || rows[0].Command != "Test App" || rows[0].RSS != 80*1024 {
		t.Fatal(rows)
	}
}
