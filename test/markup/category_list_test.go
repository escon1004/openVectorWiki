package test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"opennamu/route/tool"
	"opennamu/route/tool/markup"
)

func Test_category_list(t *testing.T) {
	db := Setup_namumark_db(t)
	defer tool.DB_close(db)

	tool.Exec_DB(db, "insert into alist (name, acl) values ('ip', 'ip')")
	add := func(title string, date string, category_list ...string) {
		tool.Exec_DB(db, "insert into data (title, data) values (?, '')", title)
		tool.Exec_DB(db, "insert into history (id, title, date) values ('1', ?, ?)", title, date)
		tool.Exec_DB(db, "insert into history (id, title, date) values ('2', ?, '2026-12-31 00:00:00')", title)
		for _, category := range category_list {
			tool.Exec_DB(db, "insert into back (link, title, type) values (?, ?, 'cat')", title, "category:"+category)
		}
	}
	add("첫째", "2026-01-01 00:00:00", "액션", "스팀", "웹게임", "RPG")
	add("둘째 <b>", "2026-01-02 00:00:00", "액션", "스팀")
	add("비공개", "2026-01-03 00:00:00", "액션")
	add("셋째", "2026-01-04 00:00:00", "액션")
	add("category:하위", "2026-01-05 00:00:00", "액션")
	tool.Exec_DB(db, "insert into acl (title, data, type) values ('비공개', 'owner', 'view')")
	tool.Exec_DB(db, "insert into back (link, title, type) values ('지운 문서', 'category:액션', 'cat')")

	link_regex := regexp.MustCompile(`<td><a href="[^"]*">([^<]*)</a></td>`)
	render := func(document_markup string, source string) (string, []string) {
		data := markup.Get_render_direct_with_requester(db, "대문", source, document_markup, "test", "view", nil, "203.0.113.1")["data"]
		title_list := []string{}
		for _, match := range link_regex.FindAllStringSubmatch(data, -1) {
			title_list = append(title_list, match[1])
		}
		return data, title_list
	}
	for _, document_markup := range []string{"markdown", "macromark", "namumark"} {
		data, title_list := render(document_markup, "[category_list(액션, limit=2, head=게임|플랫폼, columns=웹게임|스팀)]")
		if !slices.Equal(title_list, []string{"셋째", "둘째 &lt;b&gt;"}) {
			t.Fatalf("%s titles = %v\n%s", document_markup, title_list, data)
		}
		if !strings.Contains(data, "<th>게임</th><th>플랫폼</th>") || !strings.Contains(data, "<td>스팀</td>") || !strings.Contains(data, "/w/category%3A%EC%95%A1%EC%85%98") {
			t.Fatalf("%s table = %s", document_markup, data)
		}

		data, title_list = render(document_markup, "[category_list(액션, columns=웹게임|스팀)]")
		if len(title_list) != 3 || !strings.Contains(data, "<td>웹게임, 스팀</td>") || strings.Contains(data, "비공개") || strings.Contains(data, "지운") || strings.Contains(data, "category%3A") {
			t.Fatalf("%s full table = %s", document_markup, data)
		}
	}

	order_map := map[string]bool{}
	for index := 0; index < 100; index++ {
		_, title_list := render("markdown", "[category_list(액션, order=random)]")
		if len(title_list) != 3 {
			t.Fatalf("random titles = %v", title_list)
		}
		order_map[fmt.Sprint(title_list)] = true
	}
	if len(order_map) < 2 {
		t.Fatal("random order does not change")
	}
}
