package test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

type r2_move_server struct {
	r2_test_server
	hook_lock sync.Mutex
	hook      func(request *http.Request)
	damage    bool
}

func (server *r2_move_server) Set_hook(hook func(request *http.Request)) {
	server.hook_lock.Lock()
	defer server.hook_lock.Unlock()
	server.hook = hook
}

func (server *r2_move_server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.Method == http.MethodGet {
		server.hook_lock.Lock()
		hook := server.hook
		server.hook = nil
		server.hook_lock.Unlock()
		if hook != nil {
			hook(request)
		}
		if server.damage {
			_, _ = writer.Write([]byte("damaged"))
			return
		}
	}
	server.r2_test_server.ServeHTTP(writer, request)
}

func Setup_r2_move(t *testing.T) (*sql.DB, *r2_move_server) {
	t.Helper()
	var db *sql.DB
	if os.Getenv("OPENNAMU_TEST_DB_POOL_TYPE") == "" {
		db = File_db_storage_setup(t)
	} else {
		db = Setup_db_pool_live(t)
		t.Cleanup(func() { tool.DB_close(db) })
		tool.Exec_DB(db, "insert into user_set (name, id, data) values ('acl', 'owner_ip', 'owner')")
		tool.Exec_DB(db, "insert into alist (name, acl) values ('owner', 'owner')")
		tool.Exec_DB(db, "insert into html_filter (html, kind, plus, plus_t) values ('png', 'extension', '', '')")
		tool.Exec_DB(db, "insert into other (name, data, coverage) values ('file_storage', 'db', '')")
	}
	server := &r2_move_server{r2_test_server: r2_test_server{objects: map[string][]byte{}}}
	http_server := httptest.NewServer(server)
	t.Cleanup(http_server.Close)
	t.Setenv("NAMU_R2_ENDPOINT", http_server.URL)
	t.Setenv("NAMU_R2_BUCKET", "wiki-files")
	t.Setenv("NAMU_R2_ACCESS_KEY_ID", "access")
	t.Setenv("NAMU_R2_SECRET_ACCESS_KEY", "env-secret-value")
	return db, server
}

func R2_move_upload(t *testing.T, name string, data []byte, replace bool) {
	t.Helper()
	if _, api_err := File_db_storage_upload(t, "owner_ip", name, data, replace); api_err != nil {
		t.Errorf("upload %s: %v", name, api_err)
	}
}

func R2_move_check(t *testing.T, db *sql.DB, want ...int) {
	t.Helper()
	moved, failed, remaining, err := tool.File_blob_move_all_r2(db)
	if moved != want[0] || failed != want[1] || remaining != want[2] || (err == nil) != (failed == 0 && remaining == 0) {
		t.Fatalf("moved %d, failed %d, remaining %d, %v; want %v", moved, failed, remaining, err, want)
	}
}

func Test_r2_move(t *testing.T) {
	db, server := Setup_r2_move(t)
	large := bytes.Repeat([]byte("0123456789"), 150000)
	small := []byte("small file")
	small_hash := sha256.Sum256(small)
	R2_move_upload(t, "Large", large, false)
	R2_move_upload(t, "Small", small, false)

	if _, _, remaining, err := tool.File_blob_move_all_r2(db); err == nil || remaining != 2 || server.Count() != 0 {
		t.Fatalf("moved while the storage was not r2: %v", err)
	}
	t.Setenv("NAMU_FILE_STORAGE", "r2")

	server.Set_fail(true)
	R2_move_check(t, db, 0, 2, 2)
	server.Set_fail(false)
	server.damage = true
	R2_move_check(t, db, 0, 2, 2)
	server.damage = false
	if server.Count() != 0 || !bytes.Equal(File_db_storage_read(t, db, "file:Large.png"), large) {
		t.Fatal("a failed move changed the files")
	}

	tool.Exec_DB(db, "update file_blob set blob_etag = 'wrong' where doc_name = 'file:Small.png'")
	reader, err := tool.File_blob_open(db, "file:Large.png")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	head := make([]byte, 1000)
	if _, err := io.ReadFull(reader, head); err != nil {
		t.Fatal(err)
	}
	R2_move_check(t, db, 1, 1, 1)
	rest, err := io.ReadAll(reader)
	if err != nil || !bytes.Equal(append(head, rest...), large) {
		t.Fatalf("reading across the move = %d bytes, %v", len(rest), err)
	}
	row_count := 0
	tool.Query_row_DB(db, "select count(*) from file_blob where doc_name = ?", []any{&row_count}, "file:Large.png")
	if row_count != 1 || server.Count() != 1 {
		t.Fatalf("rows %d, objects %d", row_count, server.Count())
	}
	tool.Exec_DB(db, "update file_blob set blob_etag = ? where doc_name = 'file:Small.png'", hex.EncodeToString(small_hash[:]))
	R2_move_check(t, db, 1, 0, 0)
	R2_move_check(t, db, 0, 0, 0)
	if server.Count() != 2 || !bytes.Equal(File_db_storage_read(t, db, "file:Small.png"), small) || !bytes.Equal(File_db_storage_read(t, db, "file:Large.png"), large) {
		t.Fatal("moved files are not readable")
	}
}

func Test_r2_move_while_changing(t *testing.T) {
	db, server := Setup_r2_move(t)
	old_data := bytes.Repeat([]byte("old"), 300000)
	for _, name := range []string{"Delete", "Rename", "Replace", "Twice"} {
		R2_move_upload(t, name, append([]byte(name), old_data...), false)
	}
	t.Setenv("NAMU_FILE_STORAGE", "r2")
	config, err := tool.R2_config_load(db)
	if err != nil {
		t.Fatal(err)
	}
	move := func(name string, want bool, hook func(request *http.Request)) {
		t.Helper()
		server.Set_hook(hook)
		if moved, err := tool.File_blob_move_r2(db, config, "file:"+name+".png"); err != nil || moved != want {
			t.Fatalf("%s moved = %v, %v", name, moved, err)
		}
	}

	move("Replace", false, func(*http.Request) { R2_move_upload(t, "Replace", []byte("new"), true) })
	if data := File_db_storage_read(t, db, "file:Replace.png"); string(data) != "new" || server.Count() != 1 {
		t.Fatalf("replaced file = %d bytes, objects %d", len(data), server.Count())
	}
	move("Delete", false, func(*http.Request) {
		if _, api_err := route.Api_edit_file_delete_post(tool.Config{IP: "owner_ip"}, "file:Delete.png", url.Values{}); api_err != nil {
			t.Error(api_err)
		}
	})
	if tool.File_blob_exists(db, "file:Delete.png") || server.Count() != 1 {
		t.Fatalf("the deleted file came back, objects %d", server.Count())
	}
	move("Rename", false, func(*http.Request) {
		if _, api_err := route.Api_edit_file_rename_post(tool.Config{IP: "owner_ip"}, "file:Rename.png", url.Values{"name": {"Renamed"}}); api_err != nil {
			t.Error(api_err)
		}
	})
	if tool.File_blob_exists(db, "file:Rename.png") || !bytes.HasPrefix(File_db_storage_read(t, db, "file:Renamed.png"), []byte("Rename")) || server.Count() != 1 {
		t.Fatal("the renamed file is wrong")
	}
	move("Twice", false, func(*http.Request) {
		if moved, err := tool.File_blob_move_r2(db, config, "file:Twice.png"); !moved || err != nil {
			t.Errorf("inner move = %v, %v", moved, err)
		}
	})
	if server.Count() != 2 || !bytes.HasPrefix(File_db_storage_read(t, db, "file:Twice.png"), []byte("Twice")) {
		t.Fatalf("moved twice, objects %d", server.Count())
	}
	R2_move_check(t, db, 1, 0, 0)
	if server.Count() != 3 {
		t.Fatalf("objects = %d", server.Count())
	}
}

func Test_r2_move_concurrent_replace(t *testing.T) {
	db, server := Setup_r2_move(t)
	R2_move_upload(t, "Busy", []byte("0"), false)
	for round := 1; round <= 15; round++ {
		t.Setenv("NAMU_FILE_STORAGE", "db")
		R2_move_upload(t, "Busy", bytes.Repeat([]byte{byte(round)}, 700000), true)
		t.Setenv("NAMU_FILE_STORAGE", "r2")
		config, err := tool.R2_config_load(db)
		if err != nil {
			t.Fatal(err)
		}
		last := bytes.Repeat([]byte{byte(round + 100)}, 600000)
		wait := sync.WaitGroup{}
		wait.Add(1)
		go func() {
			defer wait.Done()
			R2_move_upload(t, "Busy", last, true)
		}()
		if _, err := tool.File_blob_move_r2(db, config, "file:Busy.png"); err != nil && !strings.Contains(err.Error(), "size and hash") && !strings.Contains(err.Error(), "no rows") {
			t.Errorf("move: %v", err)
		}
		wait.Wait()
		if !bytes.Equal(File_db_storage_read(t, db, "file:Busy.png"), last) || server.Count() != 1 {
			t.Fatalf("round %d: objects %d", round, server.Count())
		}
	}
}

func Test_r2_environment_setting(t *testing.T) {
	db := File_db_storage_setup(t)
	config := tool.Config{IP: "owner_ip", Session: New_oauth_test_session()}
	tool.Exec_DB(db, "insert into other (name, data, coverage) values ('r2_bucket', 'db-bucket', '')")
	t.Setenv("NAMU_FILE_STORAGE", "r2")
	t.Setenv("NAMU_R2_ENDPOINT", "https://account.r2.cloudflarestorage.com")
	t.Setenv("NAMU_R2_ACCESS_KEY_ID", "env-access-value")
	t.Setenv("NAMU_R2_SECRET_ACCESS_KEY", "env-secret-value")
	r2_config, err := tool.R2_config_load(db)
	if err != nil || r2_config.Bucket != "db-bucket" || r2_config.Secret_key != "env-secret-value" || tool.Get_file_storage_type(db) != "r2" {
		t.Fatalf("environment = %v, %s", err, r2_config.Bucket)
	}
	t.Setenv("NAMU_R2_BUCKET", "env-bucket")
	page := route.View_setting_main(config)
	if strings.Contains(page, "env-access-value") || strings.Contains(page, "env-secret-value") || !strings.Contains(page, `name="file_storage" disabled`) {
		t.Fatal("the settings page is wrong")
	}
	if api_err := route.Api_setting_main_post(config, map[string]string{"r2_bucket": "posted"}); api_err != nil {
		t.Fatal(api_err)
	}
	count := 0
	if err := db.QueryRow("select count(*) from other where data like '%env-%' or data = 'posted'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("environment values in the database = %d, %v", count, err)
	}
	for _, name := range []string{"NAMU_FILE_STORAGE", "NAMU_R2_BUCKET"} {
		t.Setenv(name, "")
	}
	if r2_config, _ := tool.R2_config_load(db); r2_config.Bucket != "db-bucket" || tool.Get_file_storage_type(db) != "db" {
		t.Fatal("saving changed the database settings")
	}
	t.Setenv("NAMU_FILE_STORAGE", "wrong")
	if tool.Get_file_storage_type(db) != "db" {
		t.Fatal("an unknown storage name was used")
	}
}
