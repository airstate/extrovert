// Package ratelimit keeps token buckets per (bucket, key), forgetting idle keys.
package ratelimit

import (
	"time"

	"github.com/jellydator/ttlcache/v3"
	"golang.org/x/time/rate"
)

type Limits struct {
	cache *ttlcache.Cache[string, *rate.Limiter]
}

func New() *Limits {
	c := ttlcache.New(ttlcache.WithTTL[string, *rate.Limiter](2 * time.Hour))
	go c.Start()
	return &Limits{cache: c}
}

func (l *Limits) Close() { l.cache.Stop() }

// Allow spends a token from bucket/key (refill every `every`, capacity `burst`) and
// reports how long to wait when there is none.
func (l *Limits) Allow(bucket, key string, every time.Duration, burst int) (bool, time.Duration) {
	item, _ := l.cache.GetOrSet(bucket+"\x00"+key, rate.NewLimiter(rate.Every(every), burst))
	limiter := item.Value()
	r := limiter.Reserve()
	if delay := r.Delay(); delay > 0 {
		r.Cancel()
		return false, delay
	}
	return true, 0
}
