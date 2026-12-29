package tool

import (
	"database/sql"
	"errors"
	"sync"
	"time"
)

const Qdrant_default_search_rpm = 120
const qdrant_query_burst_time = 10 * time.Second
const qdrant_query_wait_max = 10 * time.Second
const qdrant_query_cache_size = 1000

var qdrant_query_lock sync.Mutex
var qdrant_query_next time.Time
var qdrant_query_cache = map[string][]float32{}
var err_qdrant_query_busy = errors.New("too many searches are waiting")

func Qdrant_query_reserve(rpm int, now time.Time) (time.Duration, bool) {
	qdrant_query_lock.Lock()
	defer qdrant_query_lock.Unlock()

	interval := time.Minute / time.Duration(rpm)
	next := qdrant_query_next
	if earliest := now.Add(-qdrant_query_burst_time); next.Before(earliest) {
		next = earliest
	}
	next = next.Add(interval)
	wait := next.Sub(now)
	if wait > max(qdrant_query_wait_max, interval) {
		return 0, false
	}
	qdrant_query_next = next
	return max(wait, 0), true
}

func (config Qdrant_config) Embed_query(db *sql.DB, keyword string, unlimited bool) ([]float32, error) {
	key := config.Collection + "\n" + keyword
	qdrant_query_lock.Lock()
	vector, cached := qdrant_query_cache[key]
	qdrant_query_lock.Unlock()
	if cached {
		return vector, nil
	}

	if !unlimited {
		wait, ok := Qdrant_query_reserve(Mcp_rpm(db, "qdrant_search_rpm", Qdrant_default_search_rpm), time.Now())
		if !ok {
			return nil, err_qdrant_query_busy
		}
		time.Sleep(wait)
	}
	vector_list, err := config.Embed([]string{keyword}, qdrant_search_timeout)
	if err != nil {
		return nil, err
	}

	qdrant_query_lock.Lock()
	defer qdrant_query_lock.Unlock()
	if len(qdrant_query_cache) >= qdrant_query_cache_size {
		clear(qdrant_query_cache)
	}
	qdrant_query_cache[key] = vector_list[0]
	return vector_list[0], nil
}
