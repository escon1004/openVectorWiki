package test

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_search_engine_output(t *testing.T) {
	t.Chdir(t.TempDir())
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("insert into other (name, data, coverage) values ('domain', 'wiki.test', '')")
	exec("insert into data (title, data) values (?, ?)", "Rift Horizon", "[include(틀:게임 정보, 이름=Rift)]\n== 개요 ==\n| 표 | 값 |\n'''리프트'''는 전략 게임이다. [[파일:rift.png]] [[파일:rift.png|alt=대표 그림]]")
	exec("insert into data (title, data) values ('en/Rift Horizon', 'Rift is a strategy game.')")
	exec("insert into data (title, data) values ('en/Alone', 'No pair.')")
	exec("insert into data (title, data) values ('file:rift.png', '')")
	exec("insert into data_set (doc_name, doc_rev, set_name, set_data) values ('Rift Horizon', '', 'last_edit', '2026-12-30 01:02:03')")

	gin.SetMode(gin.TestMode)
	view := func(title string) string {
		context, _ := gin.CreateTestContext(httptest.NewRecorder())
		context.Request = httptest.NewRequest("GET", "/w/"+tool.Url_parser(title), nil)
		page, _ := route.View_w(context, Identifier_config("regular_ip"), title, "")
		return page
	}
	page := view("Rift Horizon")
	for _, want := range []string{
		`content="리프트는 전략 게임이다.`,
		`rel="canonical" href="http://wiki.test/w/` + tool.Url_parser("Rift Horizon") + `"`,
		`hreflang="en" href="http://wiki.test/w/` + tool.Url_parser("en/Rift Horizon") + `"`,
		`alt="Rift Horizon"`,
		`alt="대표 그림"`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("page does not have %q", want)
		}
	}
	exec("insert into data (title, data) values ('틀:정보', '[[파일:rift.png]][[파일:rift.png|alt=]]')")
	for title, data := range map[string]string{"나무 게임": "[include(틀:정보)]", "마크 게임": "[include(틀:정보)]"} {
		exec("insert into data (title, data) values (?, ?)", title, data)
	}
	exec("insert into data_set (doc_name, doc_rev, set_name, set_data) values ('마크 게임', '', 'document_markup', 'markdown')")
	for _, title := range []string{"나무 게임", "마크 게임"} {
		page := view(title)
		if !strings.Contains(page, `<img style="" alt="`+title+`"`) || !strings.Contains(page, `<img loading="lazy" style="" alt=""`) {
			t.Fatalf("%s does not name its template image: %s", title, page[strings.Index(page, "opennamu_main"):])
		}
	}
	if page := view("en/Rift Horizon"); !strings.Contains(page, `<html lang="en">`) {
		t.Fatal("an English document does not have its language")
	}
	if page := view("RestrictedDoc"); strings.Contains(page, "hreflang") || !strings.Contains(page, `<html lang="ko-KR">`) {
		t.Fatal("a restricted document shows document metadata")
	}
	if page := view("en/Alone"); strings.Contains(page, "hreflang") {
		t.Fatal("a document without a pair has hreflang")
	}

	if robots := route.View_robots_txt(tool.Config{}, "wiki.test"); !strings.Contains(robots, "Allow: /image/\n") || !strings.Contains(robots, "Allow: /views/\n") {
		t.Fatalf("robots.txt = %s", robots)
	}
	exec("insert into other (name, data, coverage) values ('robot_add', 'Allow: /ko/', '')")
	if robots := route.View_robots_txt(tool.Config{}, "wiki.test"); !strings.Contains(robots, "Allow: /w/\n") || !strings.Contains(robots, "\nAllow: /ko/") {
		t.Fatalf("robots.txt with added lines = %s", robots)
	}
	exec("insert into other (name, data, coverage) values ('robot', 'User-agent: none', '')")
	if robots := route.View_robots_txt(tool.Config{}, "wiki.test"); robots != "User-agent: none" {
		t.Fatalf("custom robots.txt = %s", robots)
	}
	if _, _, err := tool.Make_sitemap(db); err != nil {
		t.Fatal(err)
	}
	sitemap, err := os.ReadFile("sitemap_0.xml")
	if err != nil || strings.Count(string(sitemap), "<lastmod>2026-12-30</lastmod>") != 1 {
		t.Fatalf("sitemap = %s, %v", sitemap, err)
	}
}
