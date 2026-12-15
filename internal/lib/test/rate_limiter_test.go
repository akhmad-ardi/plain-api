package lib_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"plain/api/internal/lib"
)

func TestRateLimiter_SlidingWindowAndReset(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
	}

	limiter := lib.NewRateLimiterWithClock(3, time.Minute, clock)

	for i := 0; i < 3; i++ {
		require.True(t, limiter.Allow("192.0.2.10"))
	}
	require.False(t, limiter.Allow("192.0.2.10"))
	require.True(t, limiter.Allow("192.0.2.20"))

	advance(61 * time.Second)
	require.True(t, limiter.Allow("192.0.2.10"))
}

func TestRateLimiter_NonPositiveAllowsAllAndNilClockDefaults(t *testing.T) {
	limiter := lib.NewRateLimiterWithClock(0, time.Minute, nil)
	require.True(t, limiter.Allow("key"))
	require.True(t, limiter.Allow("key"))
}

func TestRateLimiter_ConcurrentSafety(t *testing.T) {
	limiter := lib.NewRateLimiter(10, time.Minute)
	var allowed atomic.Int32
	var wg sync.WaitGroup

	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if limiter.Allow("198.51.100.1") {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()

	require.Equal(t, int32(10), allowed.Load())
}
