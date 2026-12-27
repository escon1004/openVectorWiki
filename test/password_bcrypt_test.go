package test

import (
	"database/sql"
	"net/url"
	"strings"
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

func Password_test_setup(t *testing.T) (*sql.DB, func(string, ...any), func(string, string) string) {
	t.Helper()
	db := Setup_raw_test_db(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, group := range []string{"ip", "user"} {
		exec("insert into alist (name, acl) values (?, 'login_available')", group)
		exec("insert into alist (name, acl) values (?, 'captcha_pass')", group)
		exec("insert into alist (name, acl) values (?, 'site_view')", group)
	}
	value := func(id string, name string) string {
		data := ""
		tool.Query_row_DB(db, "select data from user_set where id = ? and name = ?", []any{&data}, id, name)
		return data
	}
	return db, exec, value
}

func Password_test_login(id string, password string) (tool.Config, route.Api_login_post_result, *tool.Api_error) {
	config := tool.Config{IP: "1.2.3.4", Session: New_oauth_test_session()}
	result, api_err := route.Api_login_post(config, id, password, "")
	return config, result, api_err
}

func Test_password_new_user_uses_bcrypt(t *testing.T) {
	db, exec, value := Password_test_setup(t)
	defer tool.DB_close(db)
	exec("insert into other (name, data, coverage) values ('encode', 'sha3', '')")

	password := strings.Repeat("가나다라마", 10)
	if api_err := route.Api_add_user(tool.Config{}, "새사람", password, "", ""); api_err != nil {
		t.Fatal(api_err)
	}
	if !tool.Password_is_bcrypt(value("새사람", "pw")) || value("새사람", "encode") != "bcrypt" {
		t.Fatalf("pw = %q, encode = %q", value("새사람", "pw"), value("새사람", "encode"))
	}
	if !tool.Password_check(db, "새사람", password) {
		t.Error("long password does not match")
	}
	if tool.Password_check(db, "새사람", password+"끝") || tool.Password_check(db, "새사람", "") || tool.Password_check(db, "없는사람", "") {
		t.Error("wrong password matches")
	}
	if tool.Password_encode(db, password, "bcrypt") == tool.Password_encode(db, password, "bcrypt") {
		t.Error("salt is not random")
	}
}

func Test_password_legacy_hash_is_upgraded_on_login(t *testing.T) {
	db, exec, value := Password_test_setup(t)
	defer tool.DB_close(db)
	exec("insert into other (name, data, coverage) values ('salt_key', 'salt', '')")

	for _, encode := range []string{"sha256", "sha3", "sha3-512", "sha3-salt", "sha3-512-salt", ""} {
		id := "옛사람" + encode
		legacy_hash := tool.Password_encode(db, "old-password", encode)
		exec("insert into user_set (id, name, data) values (?, 'pw', ?)", id, legacy_hash)
		if encode != "" {
			exec("insert into user_set (id, name, data) values (?, 'encode', ?)", id, encode)
		}

		if _, _, api_err := Password_test_login(id, "wrong"); api_err == nil {
			t.Fatalf("%q: wrong password accepted", encode)
		}
		if value(id, "pw") != legacy_hash {
			t.Fatalf("%q: failed login changed the password", encode)
		}
		for range 2 {
			config, _, api_err := Password_test_login(id, "old-password")
			if api_err != nil {
				t.Fatalf("%q: login = %v", encode, api_err)
			}
			if login_id, _ := config.Session.Get("id").(string); login_id != id {
				t.Fatalf("%q: session id = %q", encode, login_id)
			}
			if !tool.Password_is_bcrypt(value(id, "pw")) || value(id, "encode") != "bcrypt" {
				t.Fatalf("%q: password was not upgraded", encode)
			}
		}
	}
}

func Test_password_upgrade_keeps_newer_password(t *testing.T) {
	db, exec, value := Password_test_setup(t)
	defer tool.DB_close(db)
	exec("insert into user_set (id, name, data) values ('사람', 'pw', 'changed')")

	route.User_password_upgrade(db, "사람", "pw", "old-password", "old-hash")
	if value("사람", "pw") != "changed" || value("사람", "encode") != "" {
		t.Errorf("pw = %q, encode = %q", value("사람", "pw"), value("사람", "encode"))
	}
}

func Test_password_upgrade_keeps_legacy_2fa(t *testing.T) {
	db, exec, value := Password_test_setup(t)
	defer tool.DB_close(db)
	for name, data := range map[string]string{
		"pw":     tool.Password_encode(db, "first", "sha256"),
		"encode": "sha256",
		"2fa":    "on",
		"2fa_pw": tool.Password_encode(db, "second", "sha256"),
	} {
		exec("insert into user_set (id, name, data) values ('이중', ?, ?)", name, data)
	}

	config, result, api_err := Password_test_login("이중", "first")
	if api_err != nil || result.Next != "2fa" {
		t.Fatalf("login = %+v, %v", result, api_err)
	}
	if !tool.Password_is_bcrypt(value("이중", "pw")) || value("이중", "2fa_pw_encode") != "sha256" {
		t.Fatalf("2fa_pw_encode = %q", value("이중", "2fa_pw_encode"))
	}

	route.View_login_2fa(config, url.Values{"pw": {"wrong"}})
	if id, _ := config.Session.Get("id").(string); id != "" {
		t.Fatal("wrong 2FA password accepted")
	}
	route.View_login_2fa(config, url.Values{"pw": {"second"}})
	if id, _ := config.Session.Get("id").(string); id != "이중" {
		t.Fatal("legacy 2FA password rejected")
	}
	if !tool.Password_is_bcrypt(value("이중", "2fa_pw")) || value("이중", "2fa_pw_encode") != "bcrypt" {
		t.Error("2FA password was not upgraded")
	}
}

func Test_password_changes_use_bcrypt(t *testing.T) {
	db, exec, value := Password_test_setup(t)
	defer tool.DB_close(db)

	change_list := map[string]func(string) *tool.Api_error{
		"본인": func(id string) *tool.Api_error {
			return route.Api_user_password_post(tool.Config{IP: id}, "old-password", "new-password", "new-password")
		},
		"분실": func(id string) *tool.Api_error {
			return route.Api_login_find_key_post(tool.Config{}, id, "new-password")
		},
		"관리자": func(id string) *tool.Api_error {
			return route.Api_auth_fix_post(Identifier_config("admin_ip"), id, url.Values{"select": {"password_change"}, "new_password": {"new-password"}, "password_check": {"new-password"}})
		},
	}
	for id, change := range change_list {
		exec("insert into user_set (id, name, data) values (?, 'pw', ?)", id, tool.Password_encode(db, "old-password", "sha3"))
		exec("insert into user_set (id, name, data) values (?, 'encode', 'sha3')", id)
		if api_err := change(id); api_err != nil {
			t.Fatalf("%s: %v", id, api_err)
		}
		if !tool.Password_is_bcrypt(value(id, "pw")) || value(id, "encode") != "bcrypt" || !tool.Password_check(db, id, "new-password") || tool.Password_check(db, id, "old-password") {
			t.Errorf("%s: password was not changed to bcrypt", id)
		}
	}
}
