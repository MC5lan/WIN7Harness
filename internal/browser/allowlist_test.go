package browser

import "testing"

func TestParseAllowedHosts(t *testing.T) {
	got := ParseAllowedHosts("oa.corp.local, *.corp.local；10.20.*\nOA.CORP.LOCAL  ")
	if len(got) != 3 || got[0] != "oa.corp.local" || got[1] != "*.corp.local" || got[2] != "10.20.*" {
		t.Fatalf("got=%v", got)
	}
}

func TestCheckURL(t *testing.T) {
	allowed := []string{
		"oa.corp.local",
		"*.dev.local",
		"10.20.*",
		"192.168.10.0/24",
		"http://git.internal:8080/explore",
	}

	okCases := []string{
		"http://oa.corp.local/daily",
		"https://OA.CORP.LOCAL:8443/report",
		"http://bug.dev.local/list",
		"http://a.b.dev.local/",
		"http://10.20.3.4:9000/api",
		"http://192.168.10.55/login",
		"http://git.internal:8080/projects",
	}
	for _, u := range okCases {
		if _, err := CheckURL(u, allowed); err != nil {
			t.Errorf("expected %q to pass, got err: %v", u, err)
		}
	}

	badCases := []string{
		"",
		"file:///C:/Windows/win.ini",
		"javascript:alert(1)",
		"chrome://settings",
		"http://evildev.local/",
		"http://10.21.0.1/",
		"http://192.168.11.1/",
		"http://git.internal:9999/",
		"https://www.baidu.com/",
	}
	for _, u := range badCases {
		if _, err := CheckURL(u, allowed); err == nil {
			t.Errorf("expected %q to be blocked", u)
		}
	}

	if _, err := CheckURL("http://oa.corp.local", nil); err == nil {
		t.Fatal("empty allowlist must reject")
	}
}

func TestCheckCDPURL(t *testing.T) {
	if _, err := CheckCDPURL("http://127.0.0.1:9222"); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if _, err := CheckCDPURL("localhost:9222"); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if _, err := CheckCDPURL("http://10.0.0.5:9222"); err == nil {
		t.Fatal("remote CDP host must be rejected")
	}
}
