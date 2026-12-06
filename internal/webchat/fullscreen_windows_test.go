//go:build windows

package webchat

import "testing"

func TestStartFullscreen(t *testing.T) {
	cases := []struct {
		name string
		val  string
		want bool
	}{
		{name: "unset", val: "", want: false},
		{name: "zero", val: "0", want: false},
		{name: "false", val: "false", want: false},
		{name: "off", val: "off", want: false},
		{name: "no", val: "no", want: false},
		{name: "invalid", val: "invalid", want: false},
		{name: "one", val: "1", want: true},
		{name: "true", val: "true", want: true},
		{name: "on", val: "on", want: true},
		{name: "yes", val: "yes", want: true},
		{name: "trimmed_upper_true", val: " TRUE ", want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WIN7H_FULLSCREEN", tc.val)
			if got := startFullscreen(); got != tc.want {
				t.Fatalf("startFullscreen(%q) = %v, want %v", tc.val, got, tc.want)
			}
		})
	}
}
