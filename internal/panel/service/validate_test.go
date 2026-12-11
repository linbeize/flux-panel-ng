package service

import "testing"

func TestValidateRemoteAddr(t *testing.T) {
	bad := []string{
		"127.0.0.1:22", "10.0.0.5:80", "192.168.1.1:80", "172.16.0.1:80",
		"169.254.169.254:80", "[::1]:80", "0.0.0.0:80", "localhost:80",
		"foo.internal:80", "example.com", "example.com:0", "example.com:70000",
		"1.1.1.1:443,10.0.0.1:80", ":80", "",
	}
	for _, a := range bad {
		if err := validateRemoteAddr(a, false); err == nil {
			t.Errorf("expected %q to be rejected for non-admin", a)
		}
	}
	good := []string{"1.1.1.1:443", "example.com:8080", "[2606:4700::1111]:443", "1.1.1.1:80, 8.8.8.8:53"}
	for _, a := range good {
		if err := validateRemoteAddr(a, false); err != nil {
			t.Errorf("expected %q to pass: %v", a, err)
		}
	}
	if err := validateRemoteAddr("127.0.0.1:22", true); err != nil {
		t.Errorf("admin should be exempt: %v", err)
	}
}

func TestFirstHost(t *testing.T) {
	cases := map[string]string{
		"1.2.3.4":                "1.2.3.4",
		"1.2.3.4, 2001:db8::1":   "1.2.3.4",
		" a.example.com ;1.1.1.1": "a.example.com",
		"1.1.1.1 2.2.2.2":        "1.1.1.1",
		"":                       "",
	}
	for in, want := range cases {
		if got := FirstHost(in); got != want {
			t.Errorf("FirstHost(%q) = %q, want %q", in, got, want)
		}
	}
}
