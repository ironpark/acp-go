package acpconn

import "testing"

func TestIsAbsolutePath(t *testing.T) {
	for path, want := range map[string]bool{
		"/": true, "/tmp": true, `C:\work`: true, "c:/work": true, `\\host\share`: true,
		"": false, "tmp": false, "./tmp": false, "../tmp": false, "C:": false, "C:work": false, `\work`: false, "1:/x": false,
	} {
		if got := IsAbsolutePath(path); got != want {
			t.Errorf("IsAbsolutePath(%q) = %v, want %v", path, got, want)
		}
	}
}
