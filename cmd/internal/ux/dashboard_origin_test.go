package ux

import (
	"strings"
	"testing"
)

func TestDashboardOrigin(t *testing.T) {
	prev := g
	t.Cleanup(func() { g = prev })

	for in, want := range map[string]string{
		"https://app.ownkube.io":              "https://app.ownkube.io",
		"https://app.ownkube.io/":             "https://app.ownkube.io",
		"https://user:p%40ss@app.example.com": "https://app.example.com",
		"http://user:pass@localhost:3000":     "http://localhost:3000",
	} {
		g = Globals{APIURL: in}
		got, err := DashboardOrigin()
		if err != nil || got != want {
			t.Errorf("DashboardOrigin(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	g = Globals{APIURL: "user:hunter2@app.example.com"}
	if _, err := DashboardOrigin(); err == nil {
		t.Error("an API URL without a scheme was accepted")
	} else if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the error repeats the password: %v", err)
	}
}
