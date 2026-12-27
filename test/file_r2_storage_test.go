package test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"opennamu/route"
	"opennamu/route/tool"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

type r2_test_server struct {
	lock    sync.Mutex
	objects map[string][]byte
	fail    bool
}

func (server *r2_test_server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	server.lock.Lock()
	defer server.lock.Unlock()
	body, _ := io.ReadAll(request.Body)
	hash := sha256.Sum256(body)
	if server.fail || !strings.HasPrefix(request.URL.Path, "/wiki-files/files/") || !strings.HasPrefix(request.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=access/") || request.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(hash[:]) {
		writer.WriteHeader(http.StatusForbidden)
		return
	}
	data, exists := server.objects[request.URL.Path]
	switch request.Method {
	case http.MethodPut:
		server.objects[request.URL.Path] = body
	case http.MethodDelete:
		delete(server.objects, request.URL.Path)
		writer.WriteHeader(http.StatusNoContent)
	default:
		if !exists {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(data))
	}
}

func (server *r2_test_server) Set_fail(fail bool) {
	server.lock.Lock()
	defer server.lock.Unlock()
	server.fail = fail
}

func (server *r2_test_server) Count() int {
	server.lock.Lock()
	defer server.lock.Unlock()
	return len(server.objects)
}

func Test_r2_file_storage(t *testing.T) {
	db := File_db_storage_setup(t)
	server := &r2_test_server{objects: map[string][]byte{}}
	http_server := httptest.NewServer(server)
	defer http_server.Close()

	if _, api_err := File_db_storage_upload(t, "owner_ip", "Before", []byte("database file"), false); api_err != nil {
		t.Fatal(api_err)
	}
	for name, value := range map[string]string{"r2_endpoint": http_server.URL + "/wiki-files", "r2_bucket": "wiki-files", "r2_access_key_id": "access", "r2_secret_access_key": "secret"} {
		if _, err := db.Exec("insert into other (name, data, coverage) values (?, ?, '')", name, value); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("update other set data = 'r2' where name = 'file_storage'"); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("test"))))
	router.GET("/image/*name", route.View_view_image_file)
	get := func(name string, header map[string]string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/image/"+tool.File_name_to_dir(name, "png"), nil)
		for key, value := range header {
			request.Header.Set(key, value)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	first := bytes.Repeat([]byte("0123456789"), 200000)
	if _, api_err := File_db_storage_upload(t, "owner_ip", "Photo", first, false); api_err != nil {
		t.Fatal(api_err)
	}
	stored := ""
	if err := db.QueryRow("select data from file_blob where doc_name = 'file:Photo.png'").Scan(&stored); err != nil || !strings.HasPrefix(stored, "r2:files/") || server.Count() != 1 {
		t.Fatalf("stored = %q, %v, objects %d", stored, err, server.Count())
	}
	response := get("Photo", nil)
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), first) {
		t.Fatalf("read = %d, %d bytes", response.Code, response.Body.Len())
	}
	if ranged := get("Photo", map[string]string{"Range": "bytes=1999995-"}); ranged.Code != http.StatusPartialContent || ranged.Body.String() != "56789" {
		t.Fatalf("range = %d %q", ranged.Code, ranged.Body.String())
	}
	server.Set_fail(true)
	if cached := get("Photo", map[string]string{"If-None-Match": response.Header().Get("ETag")}); cached.Code != http.StatusNotModified {
		t.Fatalf("not modified = %d", cached.Code)
	}
	if _, api_err := File_db_storage_upload(t, "owner_ip", "Photo", []byte("new"), true); api_err == nil {
		t.Fatal("upload succeeded while R2 was failing")
	}
	if _, api_err := route.Api_edit_file_delete_post(tool.Config{IP: "owner_ip"}, "file:Photo.png", url.Values{}); api_err == nil || !tool.File_blob_exists(db, "file:Photo.png") {
		t.Fatalf("failed delete = %v", api_err)
	}
	server.Set_fail(false)
	if response := get("Photo", nil); !bytes.Equal(response.Body.Bytes(), first) {
		t.Fatal("the file changed after a failed upload")
	}
	if response := get("Before", nil); response.Body.String() != "database file" {
		t.Fatalf("database file = %q", response.Body.String())
	}

	if _, api_err := File_db_storage_upload(t, "owner_ip", "Photo", []byte("second"), true); api_err != nil {
		t.Fatal(api_err)
	}
	if response := get("Photo", nil); response.Body.String() != "second" || server.Count() != 1 {
		t.Fatalf("replace = %q, objects %d", response.Body.String(), server.Count())
	}
	if _, api_err := File_db_storage_upload(t, "owner_ip", "Large", make([]byte, 2000001), false); api_err == nil || api_err.Code != "file too large" || server.Count() != 1 {
		t.Fatalf("large file = %v, objects %d", api_err, server.Count())
	}
	if _, api_err := route.Api_edit_file_rename_post(tool.Config{IP: "owner_ip"}, "file:Photo.png", url.Values{"name": {"Renamed"}}); api_err != nil {
		t.Fatal(api_err)
	}
	if response := get("Renamed", nil); response.Body.String() != "second" {
		t.Fatalf("renamed = %q", response.Body.String())
	}
	if _, api_err := route.Api_edit_file_delete_post(tool.Config{IP: "owner_ip"}, "file:Renamed.png", url.Values{}); api_err != nil || server.Count() != 0 || tool.File_blob_exists(db, "file:Renamed.png") {
		t.Fatalf("delete = %v, objects %d", api_err, server.Count())
	}
}

func Test_r2_setting(t *testing.T) {
	db := File_db_storage_setup(t)
	config := tool.Config{IP: "owner_ip", Session: New_oauth_test_session()}
	form := func(secret string) map[string]string {
		return map[string]string{"file_storage": "r2", "r2_endpoint": "https://account.r2.cloudflarestorage.com/wiki", "r2_bucket": "wiki", "r2_access_key_id": "access", "r2_secret_access_key": secret}
	}
	if api_err := route.Api_setting_main_post(config, form("")); api_err == nil || tool.Get_file_storage_type(db) != "db" {
		t.Fatalf("saved without a secret = %v", api_err)
	}
	for _, secret := range []string{"secret-value", ""} {
		if api_err := route.Api_setting_main_post(config, form(secret)); api_err != nil {
			t.Fatal(api_err)
		}
	}
	r2_config, err := tool.R2_config_load(db)
	if err != nil || r2_config.Endpoint != "https://account.r2.cloudflarestorage.com" || r2_config.Secret_key != "secret-value" || tool.Get_file_storage_type(db) != "r2" {
		t.Fatalf("saved setting = %v", err)
	}
	if strings.Contains(route.View_setting_main(config), "secret-value") {
		t.Fatal("the secret is shown on the settings page")
	}
}
