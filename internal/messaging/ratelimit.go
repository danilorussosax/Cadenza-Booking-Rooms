package messaging

import (
	"strconv"
	"sync"
	"time"
)

// RateLimitConfig sono i limiti per chat di services/messaging/rateLimit.js
// (MESSAGING_RATE_* della 1.x). Il valore zero di un campo vale il default.
type RateLimitConfig struct {
	PerMinute int           // default 30
	PerDay    int           // default 200
	Cooldown  time.Duration // default 1 h
	EntryTTL  time.Duration // default 24 h: dopo, una chat inattiva si dimentica
}

func (c RateLimitConfig) withDefaults() RateLimitConfig {
	if c.PerMinute <= 0 {
		c.PerMinute = 30
	}
	if c.PerDay <= 0 {
		c.PerDay = 200
	}
	if c.Cooldown <= 0 {
		c.Cooldown = time.Hour
	}
	if c.EntryTTL <= 0 {
		c.EntryTTL = 24 * time.Hour
	}
	return c
}

// rateLimiter conta i messaggi per (istituto, canale, chat) in memoria, come
// la 1.x: con più istanze del core i contatori non sono condivisi. Le voci
// inattive si eliminano a ogni controllo (al massimo una volta al minuto).
type rateLimiter struct {
	cfg       RateLimitConfig
	now       func() time.Time
	mu        sync.Mutex
	entries   map[string]*rateEntry
	lastSweep time.Time
}

type rateEntry struct {
	minStart, dayStart time.Time
	minCount, dayCount int
	cooldownUntil      time.Time
}

func newRateLimiter(cfg RateLimitConfig, now func() time.Time) *rateLimiter {
	return &rateLimiter{cfg: cfg.withDefaults(), now: now, entries: map[string]*rateEntry{}}
}

// check è check della 1.x: conta il messaggio e dice se va elaborato;
// altrimenti restituisce la risposta da mandare.
func (l *rateLimiter) check(key string) (bool, string) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweepLocked(now)
	e, ok := l.entries[key]
	if !ok {
		e = &rateEntry{minStart: now, dayStart: now}
		l.entries[key] = e
	}
	if e.cooldownUntil.After(now) {
		left := int((e.cooldownUntil.Sub(now) + time.Minute - 1) / time.Minute)
		return false, "⛔ Hai inviato troppi messaggi. Riprova tra " + strconv.Itoa(left) + " minuti."
	}
	if now.Sub(e.minStart) >= time.Minute {
		e.minStart, e.minCount = now, 0
	}
	if now.Sub(e.dayStart) >= 24*time.Hour {
		e.dayStart, e.dayCount = now, 0
	}
	e.minCount++
	e.dayCount++
	if e.minCount > l.cfg.PerMinute || e.dayCount > l.cfg.PerDay {
		e.cooldownUntil = now.Add(l.cfg.Cooldown)
		return false, "⛔ Limite messaggi superato. Riprova tra 1 ora."
	}
	return true, ""
}

// reset dimentica una chat (revoca del collegamento).
func (l *rateLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}

func (l *rateLimiter) sweepLocked(now time.Time) {
	if now.Sub(l.lastSweep) < time.Minute {
		return
	}
	l.lastSweep = now
	for k, e := range l.entries {
		if now.Sub(e.dayStart) >= l.cfg.EntryTTL && !e.cooldownUntil.After(now) {
			delete(l.entries, k)
		}
	}
}

// keyedMutex serializza le elaborazioni della stessa chat nel processo,
// prima del lock su PostgreSQL che le serializza fra i processi.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyedLock
}

type keyedLock struct {
	ch   chan struct{}
	refs int
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = map[string]*keyedLock{}
	}
	l, ok := k.locks[key]
	if !ok {
		l = &keyedLock{ch: make(chan struct{}, 1)}
		k.locks[key] = l
	}
	l.refs++
	k.mu.Unlock()
	l.ch <- struct{}{}
	return func() {
		<-l.ch
		k.mu.Lock()
		l.refs--
		if l.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}
