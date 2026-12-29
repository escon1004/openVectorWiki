package tool

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

const qdrant_retry_initial = 5 * time.Second
const qdrant_retry_max = 5 * time.Minute

var qdrant_worker_started atomic.Bool
var qdrant_ready_collection atomic.Value
var qdrant_signal = make(chan struct{}, 1)
var qdrant_pending_lock sync.Mutex
var qdrant_pending = map[string]struct{}{}

func Qdrant_ready_key(config Qdrant_config) string {
	return config.Url + "\n" + config.Collection
}

func Qdrant_ready(config Qdrant_config) bool {
	ready, _ := qdrant_ready_collection.Load().(string)
	return ready == Qdrant_ready_key(config)
}

func Qdrant_wake() {
	select {
	case qdrant_signal <- struct{}{}:
	default:
	}
}

func Qdrant_enqueue(title string) {
	if title == "" || !qdrant_worker_started.Load() {
		return
	}
	qdrant_pending_lock.Lock()
	qdrant_pending[title] = struct{}{}
	qdrant_pending_lock.Unlock()
}

func Qdrant_pending_take(single bool) []string {
	qdrant_pending_lock.Lock()
	defer qdrant_pending_lock.Unlock()
	title_list := []string{}
	for title := range qdrant_pending {
		delete(qdrant_pending, title)
		title_list = append(title_list, title)
		if single {
			break
		}
	}
	return title_list
}

func Qdrant_pending_return(title_list []string) {
	qdrant_pending_lock.Lock()
	for _, title := range title_list {
		qdrant_pending[title] = struct{}{}
	}
	qdrant_pending_lock.Unlock()
}

func Qdrant_pending_clear() {
	qdrant_pending_lock.Lock()
	qdrant_pending = map[string]struct{}{}
	qdrant_pending_lock.Unlock()
}

func Qdrant_reconcile(db *sql.DB, config Qdrant_config) error {
	if err := config.Ensure_collection(); err != nil {
		return err
	}
	title_list, err := Qdrant_changed_title_list(db, config)
	if err != nil {
		return err
	}
	if err := Qdrant_document_list_sync(db, config, title_list); err != nil {
		return err
	}
	if len(title_list) > 0 {
		remaining, err := Qdrant_changed_title_list(db, config)
		if err != nil {
			return err
		}
		if len(remaining) > 0 {
			return fmt.Errorf("%d document(s) are not indexed yet", len(remaining))
		}
	}
	qdrant_ready_collection.Store(Qdrant_ready_key(config))
	log.Printf("[QDRANT] index ready: %d document(s) updated", len(title_list))
	return nil
}

func Qdrant_worker_run(single bool) (time.Duration, error) {
	db := DB_connect()
	defer DB_close(db)
	interval := time.Duration(Mcp_rpm(db, "qdrant_index_minute", Qdrant_default_index_minute)) * time.Minute

	for {
		config, enabled := Qdrant_config_load(db)
		if !enabled {
			qdrant_ready_collection.Store("")
			Qdrant_pending_clear()
			return interval, nil
		}
		if !Qdrant_ready(config) {
			if err := Qdrant_reconcile(db, config); err != nil {
				return interval, err
			}
		}

		title_list := Qdrant_pending_take(single)
		if len(title_list) == 0 {
			return interval, nil
		}
		if err := Qdrant_document_list_sync(db, config, title_list); err != nil {
			Qdrant_pending_return(title_list)
			return interval, err
		}
	}
}

func Qdrant_start() {
	if !qdrant_worker_started.CompareAndSwap(false, true) {
		return
	}
	go Qdrant_image_worker()
	go func() {
		delay := qdrant_retry_initial
		retry := false
		interval := time.Duration(0)
		run := func() (err error) {
			interval, err = Qdrant_worker_run(retry)
			return err
		}
		for {
			if err := Search_index_attempt(run); err != nil {
				log.Printf("[QDRANT] indexing failed: %v; retrying in %s", err, delay)
				time.Sleep(delay)
				delay = min(delay*2, qdrant_retry_max)
				retry = true
				continue
			}
			delay = qdrant_retry_initial
			retry = false
			select {
			case <-qdrant_signal:
			case <-time.After(interval):
			}
		}
	}()
}
