package test

import (
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"opennamu/route"
	"opennamu/route/tool"
)

func Concurrent_errors(count int, work func(int) error) []error {
	errors := make([]error, count)
	var wait sync.WaitGroup
	for index := range count {
		wait.Add(1)
		go func() {
			defer wait.Done()
			defer func() {
				if recovered := recover(); recovered != nil {
					errors[index] = fmt.Errorf("panic: %v", recovered)
				}
			}()
			errors[index] = work(index)
		}()
	}
	wait.Wait()

	failed := []error{}
	for _, err := range errors {
		if err != nil {
			failed = append(failed, err)
		}
	}
	return failed
}

func Test_sqlite_connection_open_waits_for_lock(t *testing.T) {
	_, db_file := Setup_busy_env(t)
	if err := tool.Stop_keeper(); err != nil {
		t.Fatal(err)
	}

	holder, err := sql.Open("sqlite", db_file)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	holder.SetMaxOpenConns(1)
	for _, query := range []string{"pragma journal_mode = delete", "begin exclusive"} {
		if _, err := holder.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	released := make(chan error, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		_, err := holder.Exec("rollback")
		released <- err
	}()

	db := tool.DB_connect()
	defer tool.DB_close(db)
	value := 0
	if err := db.QueryRow("select 1").Scan(&value); err != nil {
		t.Errorf("connection did not wait for the lock: %v", err)
	}
	if err := <-released; err != nil {
		t.Fatal(err)
	}
}

func Test_sqlite_concurrent_read_then_write_transactions(t *testing.T) {
	Setup_busy_env(t)
	if err := tool.Start_keeper(); err != nil {
		t.Fatal(err)
	}
	defer tool.Stop_keeper()

	db := tool.DB_connect()
	defer tool.DB_close(db)
	tool.Exec_DB(db, "insert into other (name, data, coverage) values ('counter', '0', '')")

	const count = 60
	failed := Concurrent_errors(count, func(int) error {
		worker_db := tool.DB_connect()
		defer tool.DB_close(worker_db)
		return tool.DB_transaction(worker_db, func(tx *sql.Tx) error {
			value := 0
			if err := tx.QueryRow("select data from other where name = 'counter'").Scan(&value); err != nil {
				return err
			}
			_, err := tx.Exec("update other set data = ? where name = 'counter'", value+1)
			return err
		})
	})
	if len(failed) > 0 {
		t.Errorf("%d of %d transactions failed: %v", len(failed), count, failed[0])
	}
	value := 0
	if err := db.QueryRow("select data from other where name = 'counter'").Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != count {
		t.Errorf("counter = %d, want %d", value, count)
	}
}

func Test_sqlite_concurrent_edits_and_views(t *testing.T) {
	Setup_busy_env(t)
	if err := tool.Start_keeper(); err != nil {
		t.Fatal(err)
	}
	defer tool.Stop_keeper()

	db := tool.DB_connect()
	defer tool.DB_close(db)
	Seed_auth(db, t)

	const count = 60
	failed := Concurrent_errors(count, func(index int) error {
		config := Identifier_config(fmt.Sprintf("10.0.0.%d", index+1))
		if index%2 == 1 {
			view_db := tool.DB_connect()
			defer tool.DB_close(view_db)
			route.Document_page_view_increment(view_db, "문서")
			return nil
		}
		if api_err := route.Api_edit_post(config, fmt.Sprintf("문서 %d", index), "본문", "", "yes", ""); api_err != nil {
			return fmt.Errorf("edit: %s", api_err.Code)
		}
		return nil
	})
	if len(failed) > 0 {
		t.Errorf("%d of %d requests failed: %v", len(failed), count, failed[0])
	}

	documents, views := 0, 0
	if err := db.QueryRow("select count(*) from data where title like '문서 %'").Scan(&documents); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("select set_data from data_set where doc_name = '문서' and set_name = 'view_count' and doc_rev = ''").Scan(&views); err != nil {
		t.Fatal(err)
	}
	if documents != count/2 || views != count/2 {
		t.Errorf("documents = %d, views = %d, want %d each", documents, views, count/2)
	}
}
