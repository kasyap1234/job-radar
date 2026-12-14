package httpx

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func ParseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	seconds, err := strconv.ParseUint(value, 10, 64)
	// if it can be parsed as a int
	if err == nil {
		const maxSeconds = math.MaxInt64 / int64(time.Second)
		if seconds > uint64(maxSeconds) {
			return 0, false
		}
		return time.Duration(seconds) * time.Second, true
	}
	// otherwise try interpreting it as an HTTP date.
	retryAt, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}

	delay := retryAt.Sub(now)
	if delay < 0 {
		return 0, true
	}
	return delay, true
}
