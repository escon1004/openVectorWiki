package test

import (
	"strings"
	"testing"

	"opennamu/route/tool"
	"opennamu/views"
)

func Test_gamewiki_skin_is_default(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)

	if !tool.Arr_in_str(views.BuiltinSkinList, "gamewiki") {
		t.Fatal("skin is not registered")
	}
	config := Identifier_config("1.2.3.4")
	render := func() string {
		return tool.Get_template(db, config, "문서", "본문", []any{"", "2026-12-27 15:40:00", 0, "", 7}, [][]any{{"edit/a", "편집", 1}}, map[string]string{})
	}
	page := render()
	for _, value := range []string{"/views/gamewiki/css/main.css", "2026-12-27 15:40<", `href="/edit/a"`, `id="gw_side"`, "본문"} {
		if !strings.Contains(page, value) {
			t.Errorf("page does not contain %q", value)
		}
	}

	if _, err := db.Exec("insert into other (name, data, coverage) values ('skin', 'ringo', '')"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(render(), "/views/ringo/css/main.css") {
		t.Fatal("ringo cannot be selected")
	}
}
