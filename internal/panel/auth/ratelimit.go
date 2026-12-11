package auth

import (
	"strings"
	"sync"
	"time"
)

// LoginLimiter throttles repeated failed logins per (client IP, username) key.
type LoginLimiter struct {
	mu          sync.Mutex
	maxFails    int
	window      time.Duration
	lockout     time.Duration
	entries     map[string]*loginEntry
	lastCleanup time.Time
}

type loginEntry struct {
	fails       int
	firstFail   time.Time
	lockedUntil time.Time
}

// NewLoginLimiter allows maxFails failures within window before locking the key for lockout.
func NewLoginLimiter(maxFails int, window, lockout time.Duration) *LoginLimiter {
	return &LoginLimiter{
		maxFails: maxFails,
		window:   window,
		lockout:  lockout,
		entries:  make(map[string]*loginEntry),
	}
}

func limiterKey(ip, username string) string {
	return ip + "|" + strings.ToLower(strings.TrimSpace(username))
}

// Allow reports whether a login attempt may proceed; if not, retryAfter is the remaining lock time.
func (l *LoginLimiter) Allow(ip, username string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.cleanupLocked(now)
	e := l.entries[limiterKey(ip, username)]
	if e != nil && now.Before(e.lockedUntil) {
		return false, e.lockedUntil.Sub(now)
	}
	return true, 0
}

// Fail records a failed attempt.
func (l *LoginLimiter) Fail(ip, username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	k := limiterKey(ip, username)
	e := l.entries[k]
	if e == nil || now.Sub(e.firstFail) > l.window {
		e = &loginEntry{firstFail: now}
		l.entries[k] = e
	}
	e.fails++
	if e.fails >= l.maxFails {
		e.lockedUntil = now.Add(l.lockout)
		e.fails = 0
		e.firstFail = now
	}
}

// Success clears the failure history for the key.
func (l *LoginLimiter) Success(ip, username string) {
	l.mu.Lock()
	delete(l.entries, limiterKey(ip, username))
	l.mu.Unlock()
}

func (l *LoginLimiter) cleanupLocked(now time.Time) {
	if now.Sub(l.lastCleanup) < time.Minute {
		return
	}
	l.lastCleanup = now
	for k, e := range l.entries {
		if now.After(e.lockedUntil) && now.Sub(e.firstFail) > l.window {
			delete(l.entries, k)
		}
	}
}
