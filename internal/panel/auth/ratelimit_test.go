package auth

import (
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	l := NewLoginLimiter(3, time.Minute, time.Minute)
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("1.2.3.4", "admin"); !ok {
			t.Fatalf("attempt %d should be allowed", i)
		}
		l.Fail("1.2.3.4", "admin")
	}
	if ok, wait := l.Allow("1.2.3.4", "ADMIN"); ok || wait <= 0 {
		t.Fatal("expected lockout after 3 failures (case-insensitive username)")
	}
	if ok, _ := l.Allow("5.6.7.8", "admin"); !ok {
		t.Fatal("other IP must not be locked")
	}
	l.Success("1.2.3.4", "admin")
	if ok, _ := l.Allow("1.2.3.4", "admin"); !ok {
		t.Fatal("success should reset lockout")
	}
}
