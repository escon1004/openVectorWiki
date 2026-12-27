package test

import (
	"net/url"
	"slices"
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_auth_default_keeps_changed_group(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	const version = "20261221"
	auth_list := func(name string) []string {
		list := tool.Get_auth_permission_list(db, name)
		slices.Sort(list)
		return list
	}

	tool.Always_init(db, version)
	if got := auth_list("ip"); !slices.Equal(got, []string{"image_view", "ip"}) {
		t.Fatalf("default guest permissions = %v", got)
	}

	owner := tool.Config{IP: "admin_ip", Session: &emptySession{}}
	if api_error := route.Api_auth_group_post(owner, "ip", url.Values{"view": {"on"}}); api_error != nil {
		t.Fatal(api_error)
	}
	if api_error := route.Api_auth_group_post(owner, "ban", url.Values{}); api_error != nil {
		t.Fatal(api_error)
	}
	tool.Exec_DB(db, "delete from alist where name in ('user', 'ban_without_login')")
	tool.Exec_DB(db, "insert into alist (name, acl) values ('user', 'view')")
	tool.Always_init(db, version)
	for name, want := range map[string][]string{
		"ip":                {"nothing", "view"},
		"ban":               {"nothing"},
		"user":              {"view"},
		"ban_without_login": {"image_view", "view"},
	} {
		if got := auth_list(name); !slices.Equal(got, want) {
			t.Errorf("%s after a restart = %v, want %v", name, got, want)
		}
	}

	tool.Exec_DB(db, "update other set data = '20250501' where name = 'ver'")
	tool.Always_init(db, version)
	if got := auth_list("ban"); !slices.Contains(got, "image_view") {
		t.Fatalf("permissions after an upgrade = %v", got)
	}
}
