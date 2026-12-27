package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_application_cannot_take_over_existing_user(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)

	if api_err := route.Api_add_user(tool.Config{}, "주인", "password123", "", ""); api_err != nil {
		t.Fatal(api_err)
	}
	application, err := json.Marshal(map[string]string{
		"id": "주인", "pw_hash": "attacker", "encode": "sha3", "question": "질문", "answer": "답",
		"oauth_provider": "google", "oauth_id": "attacker", "oauth_login": "attacker",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("insert into user_set (id, name, data) values ('주인', 'application', ?)", string(application)); err != nil {
		t.Fatal(err)
	}

	if route.App_submit_action(db, Identifier_config("admin_ip"), "주인", true) {
		t.Error("application for an existing user was approved")
	}
	if id, exists := tool.Get_user_set_id(db, "oauth_google_id", "attacker"); exists {
		t.Errorf("attacker account is linked to %q", id)
	}
	password_count := 0
	if err := db.QueryRow("select count(*) from user_set where id = '주인' and name = 'pw'").Scan(&password_count); err != nil {
		t.Fatal(err)
	}
	if password_count != 1 {
		t.Errorf("password rows = %d", password_count)
	}
	if api_err := route.Api_add_user(tool.Config{}, "주인", "other-password", "", ""); api_err == nil {
		t.Error("existing user was registered again")
	}
}

func Test_application_cannot_replace_pending_application(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)

	config := Identifier_config("1.2.3.4")
	if api_err := route.Api_register_submit_post(config, "신청자", "password123", "", "질문", "처음", "", route.Oauth_identity{}); api_err != nil {
		t.Fatal(api_err)
	}
	if api_err := route.Api_register_submit_post(config, "신청자", "password456", "", "질문", "바꿔치기", "", route.Oauth_identity{}); api_err == nil {
		t.Error("pending application was replaced")
	}
	data := ""
	if err := db.QueryRow("select data from user_set where id = '신청자' and name = 'application'").Scan(&data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data, "처음") {
		t.Errorf("application = %s", data)
	}
}

func Test_qdrant_request_does_not_follow_redirect(t *testing.T) {
	leaked := ""
	target := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		leaked = request.Header.Get("api-key")
	}))
	defer target.Close()
	source := httptest.NewServer(http.RedirectHandler(strings.Replace(target.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect))
	defer source.Close()

	config := tool.Qdrant_config{Url: source.URL, Collection: "test", Api_key: "secret"}
	if err := config.Request(http.MethodGet, "", nil, nil, 5*time.Second); err == nil {
		t.Error("redirect was accepted")
	}
	if leaked != "" {
		t.Error("API key was sent to the redirect target")
	}
}

func Test_mcp_edit_count_is_limited(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)

	config := Identifier_config("admin_ip")
	if text, failed := Mcp_test_call(t, config, false, "create_document", map[string]any{"title": "편집 수", "content": "내용"}); failed {
		t.Fatal(text)
	}
	edits := []any{}
	for range 101 {
		edits = append(edits, map[string]any{"old_text": "내용", "new_text": "내용"})
	}
	if text, failed := Mcp_test_call(t, config, false, "edit_document", map[string]any{"title": "편집 수", "base_revision": "1", "edits": edits}); !failed || !strings.Contains(text, "100") {
		t.Errorf("edit = %s", text)
	}
}
