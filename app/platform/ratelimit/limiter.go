// Package ratelimit is an in-memory token bucket limiter keyed by a client (a user id or an IP
// address) (RF-023, SYSTEM_DESIGN.md 15.1). State is per process: with several instances each
// one allows its own budget, so the effective limit is the budget times the instance count.
package ratelimit

import (
	"hash/fnv"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// MaxKeys bounds the number of clients one limiter tracks across all shards.
const MaxKeys = 100000

const (
	// numShards partitions keys across independent mutexes so concurrent clients do not contend
	// on one global lock.
	numShards = 64
	// sweepSampleSize bounds how many entries a single shard inspects per eviction pass,
	// keeping sweep pauses O(1) even when the table is at MaxKeys.
	sweepSampleSize = 128
)

type bucket struct {
	tokens float64
	last   time.Time
}

type shard struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

// Limiter allows `perMinute` requests per minute per key on average, with bursts up to `burst`.
type Limiter struct {
	name string
	now  func() time.Time

	cfgMu     sync.RWMutex
	rate      float64 // tokens per second
	burst     float64
	shards    [numShards]shard
	totalKeys atomic.Int64

	sharedMu sync.Mutex
	shared   *bucket // one bucket for every client that finds the table full
	full     atomic.Uint64
}

// New returns a limiter. perMinute and burst below 1 are raised to 1.
func New(name string, perMinute, burst int) *Limiter {
	l := &Limiter{name: name, now: time.Now}
	for i := range l.shards {
		l.shards[i].buckets = map[string]*bucket{}
	}
	l.Configure(perMinute, burst)
	return l
}

// Name is the label of the limiter in metrics and logs.
func (l *Limiter) Name() string { return l.name }

func (l *Limiter) shardFor(key string) *shard {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return &l.shards[h.Sum32()&(numShards-1)]
}

// Len reports the total number of individually tracked clients across all shards.
func (l *Limiter) Len() int { return int(l.totalKeys.Load()) }

func (l *Limiter) hasKey(key string) bool {
	s := l.shardFor(key)
	s.mu.Lock()
	_, ok := s.buckets[key]
	s.mu.Unlock()
	return ok
}

// Configure changes the limits. Buckets already tracked keep their tokens, capped to the new burst.
func (l *Limiter) Configure(perMinute, burst int) {
	if perMinute < 1 {
		perMinute = 1
	}
	if burst < 1 {
		burst = 1
	}
	newRate := float64(perMinute) / 60
	newBurst := float64(burst)
	l.cfgMu.Lock()
	l.rate = newRate
	l.burst = newBurst
	l.cfgMu.Unlock()

	for i := range l.shards {
		s := &l.shards[i]
		s.mu.Lock()
		for _, b := range s.buckets {
			b.tokens = math.Min(b.tokens, newBurst)
		}
		s.mu.Unlock()
	}
	l.sharedMu.Lock()
	if l.shared != nil {
		l.shared.tokens = math.Min(l.shared.tokens, newBurst)
	}
	l.sharedMu.Unlock()
}

// Reset forgets every client, so each starts with a full burst.
func (l *Limiter) Reset() {
	for i := range l.shards {
		s := &l.shards[i]
		s.mu.Lock()
		s.buckets = map[string]*bucket{}
		s.lastSweep = time.Time{}
		s.mu.Unlock()
	}
	l.totalKeys.Store(0)
	l.sharedMu.Lock()
	l.shared = nil
	l.sharedMu.Unlock()
}

// FullCount is the number of requests that found the table full and were counted against the
// shared bucket instead of their own.
func (l *Limiter) FullCount() uint64 { return l.full.Load() }

// Allow takes one token for key. When none is left it returns false and how long until one is.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	ok, wait, _ := l.Take(key)
	return ok, wait
}

func (l *Limiter) config() (rate, burst float64) {
	l.cfgMu.RLock()
	rate, burst = l.rate, l.burst
	l.cfgMu.RUnlock()
	return rate, burst
}

func consume(b *bucket, now time.Time, rate, burst float64) (allowed bool, wait time.Duration) {
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(burst, b.tokens+elapsed*rate)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait = time.Duration(math.Ceil((1-b.tokens)/rate*1000)) * time.Millisecond
	return false, wait
}

// Take is Allow that also reports whether key was found untracked because the table was full.
// Such clients share one bucket: memory stays bounded, a flood of new keys (for example the
// addresses of an IPv6 network) is throttled together instead of passing, and real new clients
// are slowed down but not locked out, because the shared bucket refills like any other.
func (l *Limiter) Take(key string) (allowed bool, wait time.Duration, untracked bool) {
	now := l.now()
	rate, burst := l.config()
	s := l.shardFor(key)

	s.mu.Lock()
	b, ok := s.buckets[key]
	if ok {
		allowed, wait = consume(b, now, rate, burst)
		s.mu.Unlock()
		return allowed, wait, false
	}

	if l.totalKeys.Load() >= MaxKeys {
		evicted := s.sweepSample(now, rate, burst)
		if evicted > 0 {
			l.totalKeys.Add(-int64(evicted))
		}
	}
	if l.tryReserveKey() {
		b = &bucket{tokens: burst, last: now}
		s.buckets[key] = b
		allowed, wait = consume(b, now, rate, burst)
		s.mu.Unlock()
		return allowed, wait, false
	}
	s.mu.Unlock()

	l.sharedMu.Lock()
	if l.shared == nil {
		l.shared = &bucket{tokens: burst, last: now}
	}
	allowed, wait = consume(l.shared, now, rate, burst)
	l.sharedMu.Unlock()
	l.full.Add(1)
	return allowed, wait, true
}

func (l *Limiter) tryReserveKey() bool {
	for {
		cur := l.totalKeys.Load()
		if cur >= MaxKeys {
			return false
		}
		if l.totalKeys.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

// sweepSample drops refilled clients from one shard using a bounded sample (at most
// sweepSampleSize entries), running at most once per second per shard with only that shard's
// mutex held.
func (s *shard) sweepSample(now time.Time, rate, burst float64) int {
	if now.Sub(s.lastSweep) < time.Second {
		return 0
	}
	s.lastSweep = now
	checked, evicted := 0, 0
	for k, b := range s.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*rate >= burst {
			delete(s.buckets, k)
			evicted++
		}
		checked++
		if checked >= sweepSampleSize {
			break
		}
	}
	return evicted
}

var enabled atomic.Bool

func init() { enabled.Store(true) }

// SetEnabled turns every limiter on or off. The API sets it from RATE_LIMIT_ENABLED at start.
// Tests that are not about limiting turn it off.
func SetEnabled(v bool) { enabled.Store(v) }

// Enabled reports whether limiters are active.
func Enabled() bool { return enabled.Load() }
