package main

import (
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	h := hashPass("secret-123")
	if !checkPass("secret-123", h) || checkPass("secret-124", h) || checkPass("x", "bad") {
		t.Fatal("password check is wrong")
	}
}

func TestNewer(t *testing.T) {
	if !newerVersion("1.2.1", "1.2.0") || newerVersion("1.2.0", "1.2.0") || newerVersion("1.1.9", "1.2") || !newerVersion("v2.0.0", "1.9.9") {
		t.Fatal("version compare is wrong")
	}
}

func TestNewsSoon(t *testing.T) {
	d := func(h, m int) time.Time { return time.Date(2026, 12, 13, h, m, 0, 0, time.Local) }
	cases := map[time.Time]bool{d(14, 50): true, d(15, 1): true, d(15, 10): false, d(6, 50): true, d(6, 10): false, d(22, 2): true, d(22, 50): false, d(23, 1): false}
	for tm, want := range cases {
		if got := newsSoon(tm); got != want {
			t.Errorf("%s: got %v want %v", tm.Format("15:04"), got, want)
		}
	}
}

func TestExpand(t *testing.T) {
	t.Setenv("LOCALAPPDATA", "/x")
	if p := expandWin(`%LOCALAPPDATA%\Programs`); p != `${LOCALAPPDATA}\Programs` {
		t.Fatal(p)
	}
}
