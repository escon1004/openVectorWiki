package test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"opennamu/route"
	"opennamu/route/tool"
)

func Mcp_test_call(t *testing.T, config tool.Config, read_only bool, name string, arguments map[string]any) (string, bool) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": arguments}})
	if err != nil {
		t.Fatal(err)
	}
	response := route.Api_mcp(config, "http://wiki.test", body, read_only)
	if response == nil || response.Error != nil {
		t.Fatalf("%s response = %+v", name, response)
	}
	result := response.Result.(map[string]any)
	content := result["content"].([]any)[0].(map[string]any)
	return content["text"].(string), result["isError"].(bool)
}

func Test_mcp_document_tools(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	if _, err := db.Exec("insert into other (name, data, coverage) values ('mcp_write_rpm', '1', '')"); err != nil {
		t.Fatal(err)
	}
	owner := Identifier_config("admin_ip")
	user := Identifier_config("regular_ip")

	if text, failed := Mcp_test_call(t, owner, false, "create_document", map[string]any{"title": "새 문서", "content": "첫 줄\n둘째 줄", "summary": "작성"}); failed {
		t.Fatalf("create = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "create_document", map[string]any{"title": "새 문서", "content": "덮어쓰기"}); !failed || !strings.Contains(text, "already exists") {
		t.Fatalf("duplicate create = %s", text)
	}
	text, failed := Mcp_test_call(t, owner, false, "read_document", map[string]any{"title": "새 문서"})
	if failed || !strings.Contains(text, `"revision":"1"`) || !strings.Contains(text, "둘째 줄") {
		t.Fatalf("read = %s", text)
	}
	edits := []any{map[string]any{"old_text": "둘째", "new_text": "바뀐"}}
	if text, failed := Mcp_test_call(t, owner, false, "edit_document", map[string]any{"title": "새 문서", "base_revision": "1", "edits": edits}); failed || !strings.Contains(text, `"revision":"2"`) {
		t.Fatalf("edit = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "edit_document", map[string]any{"title": "새 문서", "base_revision": "1", "content": "충돌"}); !failed || !strings.Contains(text, "edit conflict") {
		t.Fatalf("conflict = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "edit_document", map[string]any{"title": "새 문서", "base_revision": "2", "edits": []any{map[string]any{"old_text": "줄", "new_text": "행"}}}); !failed || !strings.Contains(text, "2 times") {
		t.Fatalf("ambiguous edit = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "edit_document", map[string]any{"title": "새 문서", "base_revision": "2", "content": "  "}); !failed || !strings.Contains(text, "emptied") {
		t.Fatalf("empty edit = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "edit_document", map[string]any{"title": "새 문서", "base_revision": "2", "content": "제한"}); failed || !strings.Contains(text, `"revision":"3"`) {
		t.Fatalf("owner over the write limit = %s", text)
	}
	history, failed := Mcp_test_call(t, owner, false, "document_history", map[string]any{"title": "새 문서"})
	if failed || strings.Count(history, `"revision"`) != 3 {
		t.Fatalf("history = %s", history)
	}

	if _, failed := Mcp_test_call(t, user, false, "read_document", map[string]any{"title": "RestrictedDoc"}); !failed {
		t.Fatal("restricted document is readable")
	}
	if text, failed := Mcp_test_call(t, user, false, "create_document", map[string]any{"title": "거부", "content": "내용"}); !failed || !strings.Contains(text, "api_edit") {
		t.Fatalf("create without permission = %s", text)
	}
	for _, permission := range []string{"api_edit", "admin_default_feature"} {
		if _, err := db.Exec("insert into alist (name, acl) values ('regular_group', ?)", permission); err != nil {
			t.Fatal(err)
		}
	}
	if text, failed := Mcp_test_call(t, user, false, "create_document", map[string]any{"title": "사용자 문서", "content": "내용"}); failed {
		t.Fatalf("user create = %s", text)
	}
	for index := 1; index < tool.Mcp_member_multiple; index++ {
		route.Mcp_rate_check(user, true)
	}
	if text, failed := Mcp_test_call(t, user, false, "create_document", map[string]any{"title": "사용자 문서 2", "content": "내용"}); !failed || !strings.Contains(text, "rate limit") {
		t.Fatalf("user write limit = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, true, "create_document", map[string]any{"title": "거부", "content": "내용"}); !failed || !strings.Contains(text, "read only") {
		t.Fatalf("read only create = %s", text)
	}
	if text, failed := Mcp_test_call(t, user, false, "search_documents", map[string]any{"query": "document"}); failed || strings.Contains(text, "RestrictedDoc") {
		t.Fatalf("search = %s", text)
	}
}

func Test_mcp_delete_document(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	owner := Identifier_config("admin_ip")
	user := Identifier_config("regular_ip")
	if _, err := db.Exec("insert into alist (name, acl) values ('regular_group', 'api_edit')"); err != nil {
		t.Fatal(err)
	}
	if text, failed := Mcp_test_call(t, owner, false, "create_document", map[string]any{"title": "지울 문서", "content": "내용"}); failed {
		t.Fatalf("create = %s", text)
	}
	target := map[string]any{"title": "지울 문서", "base_revision": "1", "summary": "오타 제목"}

	if text, failed := Mcp_test_call(t, owner, true, "delete_document", target); !failed || !strings.Contains(text, "read only") {
		t.Fatalf("read only delete = %s", text)
	}
	if text, failed := Mcp_test_call(t, user, false, "delete_document", target); !failed || !strings.Contains(text, "permission denied") {
		t.Fatalf("delete without permission = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "delete_document", map[string]any{"title": "지울 문서", "base_revision": "0"}); !failed || !strings.Contains(text, "edit conflict") {
		t.Fatalf("old revision delete = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "read_document", map[string]any{"title": "지울 문서"}); failed {
		t.Fatalf("document is gone after refused deletes = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "delete_document", target); failed {
		t.Fatalf("delete = %s", text)
	}
	for _, name := range []string{"read_document", "delete_document"} {
		if text, failed := Mcp_test_call(t, owner, false, name, map[string]any{"title": "지울 문서", "base_revision": "2"}); !failed || !strings.Contains(text, "does not exist") {
			t.Fatalf("%s after delete = %s", name, text)
		}
	}
	if text, failed := Mcp_test_call(t, owner, false, "document_history", map[string]any{"title": "지울 문서"}); failed || strings.Count(text, `"revision"`) != 2 || !strings.Contains(text, "오타 제목") {
		t.Fatalf("history after delete = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "read_document", map[string]any{"title": "지울 문서", "revision": "1"}); failed || !strings.Contains(text, "내용") {
		t.Fatalf("old revision after delete = %s", text)
	}

	if _, err := db.Exec("insert into alist (name, acl) values ('regular_group', 'delete')"); err != nil {
		t.Fatal(err)
	}
	if text, failed := Mcp_test_call(t, user, false, "delete_document", map[string]any{"title": "RestrictedDoc", "base_revision": "1"}); !failed || !strings.Contains(text, "permission denied") {
		t.Fatalf("restricted delete = %s", text)
	}
}

func Test_mcp_guest(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	guest := Identifier_config("192.0.2.20")
	if text, failed := Mcp_test_call(t, guest, false, "create_document", map[string]any{"title": "손님 문서", "content": "내용"}); !failed || !strings.Contains(text, "api_edit") {
		t.Fatalf("guest create without permission = %s", text)
	}
	for _, permission := range []string{"api_edit", "delete", "admin_default_feature"} {
		if _, err := db.Exec("insert into alist (name, acl) values ('ip', ?)", permission); err != nil {
			t.Fatal(err)
		}
	}
	if text, failed := Mcp_test_call(t, guest, false, "create_document", map[string]any{"title": "손님 문서", "content": "내용"}); failed {
		t.Fatalf("guest create = %s", text)
	}
	if text, failed := Mcp_test_call(t, guest, false, "delete_document", map[string]any{"title": "손님 문서", "base_revision": "1"}); !failed || !strings.Contains(text, "guests cannot delete") {
		t.Fatalf("guest delete = %s", text)
	}
	if text, failed := Mcp_test_call(t, guest, false, "read_document", map[string]any{"title": "손님 문서"}); failed || !strings.Contains(text, "내용") {
		t.Fatalf("guest read = %s", text)
	}
	if _, failed := Mcp_test_call(t, guest, false, "read_document", map[string]any{"title": "RestrictedDoc"}); !failed {
		t.Fatal("guest read a restricted document")
	}
}

func Test_mcp_protocol(t *testing.T) {
	config := Identifier_config("1.2.3.4")
	if response := route.Api_mcp(config, "http://wiki.test", []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), false); response != nil {
		t.Fatalf("notification response = %+v", response)
	}
	for body, code := range map[string]int{
		`{`:  -32700,
		`[]`: -32600,
		`{"jsonrpc":"2.0","id":1,"method":"none"}`:                                   -32601,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"unknown"}}`: -32602,
	} {
		response := route.Api_mcp(config, "http://wiki.test", []byte(body), false)
		if response == nil || response.Error == nil || response.Error.Code != code {
			t.Errorf("%s response = %+v, want %d", body, response, code)
		}
	}
	if len(route.Mcp_tool_list(true, false)) != 4 || len(route.Mcp_tool_list(false, false)) != 8 || len(route.Mcp_tool_list(false, true)) != 7 {
		t.Fatal("unexpected tool list")
	}
}

func Test_mcp_rate_limit_admin(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	for _, query := range []string{
		"insert into other (name, data, coverage) values ('mcp_rpm', '1', '')",
		"insert into other (name, data, coverage) values ('mcp_write_rpm', '1', '')",
		"insert into alist (name, acl) values ('mcp_admin_group', 'admin')",
		"insert into user_set (id, name, data) values ('mcp_admin', 'acl', 'mcp_admin_group')",
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	for name, limit := range map[string]int{"admin_ip": 50, "mcp_admin": 50, "mcp_member": tool.Mcp_member_multiple, "192.0.2.10": 1, "2001:db8::10": 1} {
		for _, is_write := range []bool{false, true} {
			count := 0
			for count < 50 {
				if allowed, _ := route.Mcp_rate_check(Identifier_config(name), is_write); !allowed {
					break
				}
				count++
			}
			if count != limit {
				t.Errorf("%s (write %v) requests = %d, want %d", name, is_write, count, limit)
			}
		}
	}
}

func Test_mcp_rate_limit(t *testing.T) {
	now := time.Now()
	for index := 0; index < 3; index++ {
		if allowed, _ := tool.Mcp_rate_take("rate-test", 3, now.Add(time.Duration(index)*time.Second)); !allowed {
			t.Fatalf("request %d was rejected", index)
		}
	}
	if allowed, retry_after := tool.Mcp_rate_take("rate-test", 3, now.Add(10*time.Second)); allowed || retry_after != 50 {
		t.Fatalf("limit = %v, %d", allowed, retry_after)
	}
	if allowed, _ := tool.Mcp_rate_take("rate-other", 3, now); !allowed {
		t.Fatal("another user was limited")
	}
	if allowed, _ := tool.Mcp_rate_take("rate-test", 3, now.Add(60*time.Second)); !allowed {
		t.Fatal("the window did not reopen")
	}
}
