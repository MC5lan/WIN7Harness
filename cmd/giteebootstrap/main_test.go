package main

import "testing"

func TestArchFor(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"native x86", map[string]string{"PROCESSOR_ARCHITECTURE": "x86"}, "386"},
		{"native x64", map[string]string{"PROCESSOR_ARCHITECTURE": "AMD64"}, "amd64"},
		{"wow64", map[string]string{"PROCESSOR_ARCHITECTURE": "x86", "PROCESSOR_ARCHITEW6432": "AMD64"}, "amd64"},
		{"case insensitive", map[string]string{"PROCESSOR_ARCHITECTURE": " amd64 "}, "amd64"},
	}
	for _, tc := range cases {
		got := archFor(func(k string) string { return tc.env[k] })
		if got != tc.want {
			t.Fatalf("%s: archFor()=%q, want %q", tc.name, got, tc.want)
		}
	}
}
