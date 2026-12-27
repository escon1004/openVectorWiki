package test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"opennamu/route/tool"
)

func Test_db_pool_table_list(t *testing.T) {
	for query, want := range map[string][]string{
		"select data from acl where title = ?":                                      {"acl", "data"},
		"SELECT title FROM data WHERE title in (select title from rc)":              {"data", "rc"},
		"select title from data order by random() limit 1":                          nil,
		"select data from other where name = 'ver' for update":                      nil,
		"select table_name from information_schema.tables":                          nil,
		"update other set data = ? where name = ?":                                  nil,
		"select block from rb where band = 'regex' and ongoing = '1' and end > '1'": {"rb"},
	} {
		got := tool.DB_pool_read_table_list(query)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("read tables of %q = %v, want %v", query, got, want)
		}
	}
	for query, want := range map[string][]string{
		"insert into acl (title, data, type) values (?, ?, ?)": {"acl"},
		"delete from user_set where id = ?":                    {"user_set"},
		"UPDATE rb SET ongoing = ''":                           {"rb"},
		"vacuum":                                               {""},
	} {
		if got := tool.DB_pool_write_table_list(query); !slices.Equal(got, want) {
			t.Errorf("written tables of %q = %v, want %v", query, got, want)
		}
	}
}

func Setup_db_pool_live(t *testing.T) *sql.DB {
	t.Helper()
	db_type := os.Getenv("OPENNAMU_TEST_DB_POOL_TYPE")
	if db_type == "" {
		t.Skip("OPENNAMU_TEST_DB_POOL_TYPE is not set")
	}
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("data", db_type+".json"), []byte(os.Getenv("OPENNAMU_TEST_DB_POOL_JSON")), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NAMU_DB_TYPE", db_type)
	t.Setenv("NAMU_DB", fmt.Sprintf("pool_%d", time.Now().UnixNano()))
	tool.DB_init()
	return tool.DB_connect()
}

func Test_db_pool_live(t *testing.T) {
	db := Setup_db_pool_live(t)
	db_type := os.Getenv("OPENNAMU_TEST_DB_POOL_TYPE")
	defer tool.DB_close(db)
	read := func() string {
		data := ""
		tool.Query_row_DB(db, "select data from acl where title = ? and type = 'view'", []any{&data}, "문서")
		return data
	}
	if read() != "" || read() != "" {
		t.Fatal("unexpected acl")
	}
	other_db := tool.DB_connect()
	defer tool.DB_close(other_db)
	tool.Exec_DB(other_db, "insert into acl (title, data, type) values (?, 'admin', 'view')", "문서")
	if got := read(); got != "admin" {
		t.Fatalf("acl after a change from another handle = %q", got)
	}
	_ = tool.DB_transaction(other_db, func(tx *sql.Tx) error {
		tool.Exec_DB(tx, "update acl set data = 'user' where title = ?", "문서")
		inside := ""
		tool.Query_row_DB(tx, "select data from acl where title = ? and type = 'view'", []any{&inside}, "문서")
		if inside != "user" || read() != "admin" {
			t.Errorf("inside = %q, outside = %q", inside, read())
		}
		return fmt.Errorf("roll back")
	})
	if got := read(); got != "admin" {
		t.Fatalf("acl after a rollback = %q", got)
	}

	var empty sql.NullString
	var number int
	if !tool.Query_row_DB(db, "select max(data), count(*) from vote", []any{&empty, &number}) || empty.Valid || number != 0 {
		t.Fatalf("null row = %v, %d", empty, number)
	}

	large := strings.Repeat("가", 100000)
	for index := 0; index < 20; index++ {
		tool.Exec_DB(db, "insert into data (title, data, type) values (?, ?, '')", fmt.Sprintf("큰 문서 %02d", index), large)
	}

	for _, link := range []string{"큰 문서 01", "없는 문서"} {
		tool.Exec_DB(db, "insert into back (title, link, type, data) values ('목록', ?, '', '')", link)
	}
	tool.DB_link_preload(db, "목록")
	if _, exists := tool.Get_data_title(db, "큰 문서 01"); !exists {
		t.Fatal("an existing link is reported as missing")
	}
	if _, exists := tool.Get_data_title(db, "없는 문서"); exists {
		t.Fatal("a missing link is reported as existing")
	}
	tool.Exec_DB(other_db, "insert into data (title, data, type) values ('없는 문서', 'x', '')")
	if _, exists := tool.Get_data_title(db, "없는 문서"); !exists {
		t.Fatal("a new document is not visible")
	}
	tool.Exec_DB(other_db, "delete from data where title = '없는 문서'")

	wait_group := sync.WaitGroup{}
	done := make(chan struct{})
	for worker := 0; worker < 60; worker++ {
		wait_group.Add(1)
		go func() {
			defer wait_group.Done()
			db := tool.DB_connect()
			defer tool.DB_close(db)
			rows := tool.Query_DB(db, "select title, data from data order by title")
			defer rows.Close()
			count := 0
			for rows.Next() {
				title, data, found := "", "", ""
				if err := rows.Scan(&title, &data); err != nil {
					t.Error(err)
					return
				}
				tool.Query_row_DB(db, "select title from data where title = ?", []any{&found}, title)
				if data != large || found != title {
					t.Errorf("wrong row %q %q", title, found)
				}
				count++
			}
			if count != 20 || rows.Err() != nil {
				t.Errorf("rows = %d, %v", count, rows.Err())
			}
			if err := tool.DB_transaction(db, func(tx *sql.Tx) error {
				tool.Exec_DB(tx, "insert into other (name, data, coverage) values (?, 'x', '')", fmt.Sprintf("worker_%d", worker))
				nested_db := tool.DB_connect()
				defer tool.DB_close(nested_db)
				found := ""
				tool.Query_row_DB(nested_db, "select title from data where title = ?", []any{&found}, "큰 문서 01")
				return nil
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	for worker := 0; db_type == "mysql" && worker < 12; worker++ {
		wait_group.Add(1)
		go func() {
			defer wait_group.Done()
			db := tool.DB_connect()
			defer tool.DB_close(db)
			conn, err := db.Conn(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			acquired := 0
			if err := conn.QueryRowContext(context.Background(), tool.DB_change("select get_lock(?, ?)"), "pool_test", 30).Scan(&acquired); err != nil || acquired != 1 {
				t.Errorf("lock = %d, %v", acquired, err)
				return
			}
			if err := tool.DB_transaction_retry_conn(conn, func(tx *sql.Tx) error {
				count := 0
				tool.Query_row_DB(tx, "select count(*) from other where name like 'locked!_%' escape '!'", []any{&count})
				tool.Exec_DB(tx, "insert into other (name, data, coverage) values (?, 'x', '')", fmt.Sprintf("locked_%d", count))
				return nil
			}); err != nil {
				t.Error(err)
			}
			released := 0
			if err := conn.QueryRowContext(context.Background(), tool.DB_change("select release_lock(?)"), "pool_test").Scan(&released); err != nil || released != 1 {
				t.Errorf("unlock = %d, %v", released, err)
			}
		}()
	}
	go func() {
		wait_group.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("the pool is stuck")
	}
	count := 0
	tool.Query_row_DB(db, "select count(*) from other where name like 'worker!_%' escape '!'", []any{&count})
	if count != 60 {
		t.Fatalf("written rows = %d", count)
	}
	tool.Query_row_DB(db, "select count(distinct name) from other where name like 'locked!_%' escape '!'", []any{&count})
	if db_type == "mysql" && count != 12 {
		t.Fatalf("rows written under the lock = %d", count)
	}
}
