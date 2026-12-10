package model

import "testing"

func TestIsProtectedUserPathForHome(t *testing.T) {
	home := "/Users/tester"
	cases := []struct {
		name string
		path string
		want bool
	}{
		{name: "home root", path: "/Users/tester", want: true},
		{name: "downloads dir", path: "/Users/tester/Downloads", want: true},
		{name: "downloads file", path: "/Users/tester/Downloads/report.html", want: true},
		{name: "downloads file uri", path: "file:///Users/tester/Downloads/screenshot.png", want: true},
		{name: "documents dir", path: "/Users/tester/Documents/local", want: true},
		{name: "desktop file", path: "/Users/tester/Desktop/note.txt", want: true},
		{name: "library dir", path: "/Users/tester/Library/Application Support", want: true},
		{name: "workspace repo", path: "/Users/tester/www/workspace/governance", want: false},
		{name: "governance dotdir", path: "/Users/tester/.governance/logs/daemon.log", want: false},
		{name: "codex dotdir", path: "/Users/tester/.codex/sessions/foo.jsonl", want: false},
		{name: "tmp dir", path: "/tmp/example.png", want: false},
		{name: "empty path", path: "", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsProtectedUserPathForHome(home, tc.path); got != tc.want {
				t.Fatalf("IsProtectedUserPathForHome(%q, %q) = %v, want %v", home, tc.path, got, tc.want)
			}
		})
	}
}
