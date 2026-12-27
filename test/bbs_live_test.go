package test

import (
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_bbs_live(t *testing.T) {
	db := Setup_db_pool_live(t)
	defer tool.DB_close(db)

	insert := func(name string, code string, id string, data string) {
		tool.Exec_DB(db, "insert into bbs_data (set_name, set_code, set_id, set_data) values (?, ?, ?, ?)", name, code, id, data)
	}
	tool.Exec_DB(db, "insert into alist (name, acl) values ('owner', 'owner')")
	tool.Exec_DB(db, "insert into user_set (name, id, data) values ('acl', 'admin_ip', 'owner')")
	tool.Exec_DB(db, "insert into bbs_set (set_name, set_code, set_id, set_data) values ('bbs_name', '', '41', '시험')")
	for _, post := range []struct{ code, view, comment, tabom string }{
		{"2", "100", "9", "10"},
		{"9", "9", "10", "9"},
		{"10", "20", "2", "100"},
	} {
		for name, data := range map[string]string{
			"title": "글 " + post.code, "data": "본문", "date": "2026-01-01 00:00:00", "user_id": "admin_ip",
			"view_count": post.view, "comment_count": post.comment, "tabom_count": post.tabom, "tabom_down_count": "1",
		} {
			insert(name, post.code, "41", data)
		}
	}

	config := tool.Config{IP: "admin_ip", Session: &emptySession{}}
	for sort_type, want := range map[string][]string{
		"date":      {"10", "9", "2"},
		"activity":  {"10", "9", "2"},
		"view":      {"2", "10", "9"},
		"comment":   {"9", "2", "10"},
		"tabom":     {"10", "2", "9"},
		"excellent": {"10", "2", "9"},
	} {
		result := route.Api_bbs(config, "41", "1", sort_type)
		if len(result.Data) != len(want) {
			t.Fatalf("%s: %+v", sort_type, result)
		}
		for index, code := range want {
			if result.Data[index]["set_code"] != code {
				t.Errorf("%s: post %d = %v, want %s", sort_type, index, result.Data[index]["set_code"], code)
			}
		}
	}

	for _, code := range []string{"1", "2", "10"} {
		insert("comment", code, "41-2", "댓글")
		insert("comment_date", code, "41-2", "2026-01-01 00:00:00")
		insert("comment_user_id", code, "41-2", "admin_ip")
	}
	insert("comment", "1", "41-2-2", "답글")
	if page, ok := route.Bbs_comment_page_for_code(db, "41", "2", "10"); !ok || page != "1" {
		t.Fatalf("comment page = %q, %v", page, ok)
	}
	if result, api_error := route.Api_record_bbs_comment(config, "admin_ip", "1"); api_error != nil || len(result.Data) != 1 || result.Data[0][0] != "41" {
		t.Fatalf("comment record = %v, %v", result, api_error)
	}

	tool.Exec_DB(db, "insert into back (title, link, type, data) values ('문서', 'category:분류', 'cat', '')")
	if result := route.Api_w_random_category(config, "category:분류"); result.Data != "문서" {
		t.Fatalf("random category = %v", result)
	}
	for _, date := range []string{"2026-01-01", "2026-01-02"} {
		tool.Exec_DB(db, "insert into ua_d (name, ip, ua, today, sub) values ('사용자', '127.0.0.1', '', ?, '')", date)
	}
	if list := tool.Get_ua_simple_rows(db, "사용자", false, 0, 50); len(list) != 1 || list[0] != "127.0.0.1" {
		t.Fatalf("addresses = %v", list)
	}
	tool.Send_alarm_as(db, "", "사용자", "알림")
	notice_id := ""
	if !tool.Query_row_DB(db, "select id from user_notice where name = '사용자'", []any{&notice_id}) || notice_id != "2" {
		t.Fatalf("alarm = %q", notice_id)
	}
}
