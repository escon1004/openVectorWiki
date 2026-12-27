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
	Qdrant_wake()
}

func Qdrant_pending_take() (string, bool) {
	qdrant_pending_lock.Lock()
	defer qdrant_pending_lock.Unlock()
	for title := range qdrant_pending {
		delete(qdrant_pending, title)
		return title, true
	}
	return "", false
}

func Qdrant_pending_return(title string) {
	qdrant_pending_lock.Lock()
	qdrant_pending[title] = struct{}{}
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
	for index, title := range title_list {
		if err := Qdrant_document_sync(db, config, title, index == len(title_list)-1); err != nil {
			return err
		}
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

func Qdrant_worker_run() error {
	db := DB_connect()
	defer DB_close(db)

	for {
		config, enabled := Qdrant_config_load(db)
		if !enabled {
			qdrant_ready_collection.Store("")
			Qdrant_pending_clear()
			return nil
		}
		if !Qdrant_ready(config) {
			if err := Qdrant_reconcile(db, config); err != nil {
				return err
			}
		}

		title, exists := Qdrant_pending_take()
		if !exists {
			return nil
		}
		if err := Qdrant_document_sync(db, config, title, true); err != nil {
			Qdrant_pending_return(title)
			return err
		}
	}
}

func Qdrant_start() {
	if !qdrant_worker_started.CompareAndSwap(false, true) {
		return
	}
	go func() {
		delay := qdrant_retry_initial
		for {
			if err := Search_index_attempt(Qdrant_worker_run); err != nil {
				log.Printf("[QDRANT] indexing failed: %v; retrying in %s", err, delay)
				time.Sleep(delay)
				delay = min(delay*2, qdrant_retry_max)
				continue
			}
			delay = qdrant_retry_initial
			<-qdrant_signal
		}
	}()
}
