package test

import (
	"slices"
	"strings"
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_view_main_search_search_type_highlight(t *testing.T) {
	db := Setup_rss_db(t, false)
	defer tool.DB_close(db)

	config := tool.Config{IP: "192.168.0.1", Session: &emptySession{}}

	keyword := "검색어"
	encoded := tool.Url_parser(keyword)
	title_href := "/search_page/1/" + encoded
	data_href := "/search_data_page/1/" + encoded

	link := func(href string, label string, current bool) string {
		if current {
			return `<a href="` + href + `" aria-current="page">` + label + `</a>`
		}
		return `<a href="` + href + `">` + label + `</a>`
	}

	for _, search_type := range []string{"", "title", "data"} {
		out := route.View_main_search(config, keyword, "1", search_type)
		for _, tab := range []string{
			link("/search/"+encoded, "전체", search_type == ""),
			link(title_href, "제목", search_type == "title"),
			link(data_href, "내용", search_type == "data"),
		} {
			if !strings.Contains(out, tab) {
				t.Fatalf("search type %q: missing %q", search_type, tab)
			}
		}
		if strings.Contains(out, "/search_image_page/") {
			t.Fatal("image tab is shown without Qdrant")
		}
	}
}

func Test_search_order_and_file_skip(t *testing.T) {
	db := Setup_rss_db(t, false)
	defer tool.DB_close(db)

	config := tool.Config{IP: "192.168.0.1", Session: &emptySession{}}
	for title, data := range map[string]string{
		"가 던전":          "첫째",
		"던전 키우기":        "둘째",
		"던전":            "[include(틀:정보,\n이름=던전)]\n\n## 개요\n\n**던전**은 [게임](https://example.com)입니다.\n\n[file(file:cave.jpg)]",
		"동굴":            "깊은 던전 이야기",
		"file:던전.jpg":   "",
		"file:cave.jpg": "",
	} {
		if _, err := db.Exec("insert into data (title, data) values (?, ?)", title, data); err != nil {
			t.Fatal(err)
		}
	}

	out := route.View_main_search(config, "던전", "1", "")
	last := -1
	for _, title := range []string{"던전", "던전 키우기", "가 던전", "동굴"} {
		position := strings.Index(out, `class="opennamu_search_title" href="/w/`+tool.Url_parser(title)+`"`)
		if position <= last {
			t.Fatalf("%q is out of order: %d after %d", title, position, last)
		}
		last = position
	}
	if strings.Contains(out, tool.Url_parser("file:던전.jpg")) {
		t.Fatal("file document is shown as a document result")
	}
	if !strings.Contains(out, "<mark>던전</mark>은 게임입니다.") {
		t.Fatal("snippet is not plain text")
	}
	if !strings.Contains(out, `<img src="/thumbnail/512/`) {
		t.Fatal("document image is missing")
	}
	if out := route.View_main_search(config, "file:던전", "1", "title"); !strings.Contains(out, tool.Url_parser("file:던전.jpg")) {
		t.Fatal("explicit file search finds no file")
	}
}

func Test_document_image_title_list(t *testing.T) {
	got := tool.Document_image_title_list("이미지=header.jpg,\n[file(file:shot-1.png)] [[파일:큰 그림.JPG|width=1]] [file(shot-1.png)]")
	want := []string{"file:header.jpg", "file:shot-1.png", "file:큰 그림.JPG"}
	if !slices.Equal(got, want) {
		t.Fatalf("image titles = %q, want %q", got, want)
	}
}
