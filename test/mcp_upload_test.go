package test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_mcp_upload_image(t *testing.T) {
	db, _ := Setup_file_replace_acl_db(t)
	defer tool.DB_close(db)
	if _, err := db.Exec("insert into other (name, data, coverage) values ('mcp_enable', 'on', '')"); err != nil {
		t.Fatal(err)
	}
	owner := Identifier_config("owner_ip")
	image := "\x89PNG\r\n\x1a\nimage"

	if text, failed := Mcp_test_call(t, owner, true, "upload_image", map[string]any{"file_name": "a.png"}); !failed || !strings.Contains(text, "read only") {
		t.Fatalf("read only key = %s", text)
	}
	if text, failed := Mcp_test_call(t, Identifier_config("user_ip"), false, "upload_image", map[string]any{"file_name": "a.png"}); !failed || !strings.Contains(text, "permission denied") {
		t.Fatalf("no permission = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "upload_image", map[string]any{"file_name": "이름"}); !failed {
		t.Fatalf("missing extension = %s", text)
	}

	data := base64.StdEncoding.EncodeToString([]byte(image))
	if text, failed := Mcp_test_call(t, owner, false, "upload_image", map[string]any{"file_name": "작은 그림.png", "data": data, "description": "직접 그림"}); failed || !strings.Contains(text, `"markup":"[[file:작은 그림.png]]"`) {
		t.Fatalf("data upload = %s", text)
	}
	if text, failed := Mcp_test_call(t, owner, false, "upload_image", map[string]any{"file_name": "작은 그림.png", "data": data}); !failed || !strings.Contains(text, "already exist") {
		t.Fatalf("duplicate upload = %s", text)
	}
	if content, exists := tool.Get_data_content(db, "file:작은 그림.png"); !exists || !strings.Contains(content, "직접 그림") {
		t.Fatalf("file document = %q", content)
	}

	text, failed := Mcp_test_call(t, owner, false, "upload_image", map[string]any{"file_name": "큰 그림.png"})
	result := map[string]any{}
	if failed || json.Unmarshal([]byte(text), &result) != nil {
		t.Fatalf("upload address = %s", text)
	}
	token, found := strings.CutPrefix(result["upload_url"].(string), "http://wiki.test"+tool.Mcp_upload_path)
	if !found || len(token) != 48 {
		t.Fatalf("upload address = %s", text)
	}
	visitor := Identifier_config("1.2.3.4")
	if _, err := route.Api_mcp_upload(visitor, "wrong", strings.NewReader(image)); err == nil {
		t.Fatal("an unknown address was accepted")
	}
	if _, err := route.Api_mcp_upload(visitor, token, strings.NewReader(image)); err != nil {
		t.Fatal(err)
	}
	user := ""
	if !tool.Query_row_DB(db, "select ip from history where title = ?", []any{&user}, "file:큰 그림.png") || user != "owner_ip" {
		t.Fatalf("uploader = %q", user)
	}
	if _, err := route.Api_mcp_upload(visitor, token, strings.NewReader(image)); err == nil {
		t.Fatal("an address was used twice")
	}

	now := time.Now()
	old_token := route.Mcp_upload_add("owner_ip", route.Mcp_arguments{}, now)
	if _, valid := route.Mcp_upload_take(old_token, now.Add(5*time.Minute)); valid {
		t.Fatal("an expired address was accepted")
	}
}
