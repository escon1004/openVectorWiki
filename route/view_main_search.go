package route

import (
	"database/sql"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"opennamu/route/tool"
)

const search_image_strip_position = 3
const search_image_similar_count = 24

func Search_tab_html(db *sql.DB, keyword string, search_type string) string {
	url_keyword := tool.Url_parser(keyword)
	tab_list := [][]string{
		{"", "/search/" + url_keyword, "all"},
		{"image", "/search_image_page/1/" + url_keyword, "image"},
		{"title", "/search_page/1/" + url_keyword, "title"},
		{"data", "/search_data_page/1/" + url_keyword, "content"},
		{"graph", tool.HTML_escape(Search_graph_url([]string{keyword}, "", false, "")), "graph"},
	}
	_, image_enabled := tool.Qdrant_config_load(db)

	data_html := `<nav class="opennamu_search_tab">`
	for _, tab := range tab_list {
		if (tab[0] == "image" || tab[0] == "graph") && !image_enabled {
			continue
		}
		current := ""
		if tab[0] == search_type {
			current = ` aria-current="page"`
		}
		data_html += `<a href="` + tab[1] + `"` + current + `>` + tool.Get_language(db, tab[2], true) + `</a>`
	}
	return data_html + `</nav>`
}

func Search_page_html(db *sql.DB, page int, last_page int, page_url string) string {
	if last_page <= 1 {
		return ""
	}
	link := func(number int, label string) string {
		return `<a href="` + tool.HTML_escape(strings.ReplaceAll(page_url, "{}", strconv.Itoa(number))) + `">` + label + `</a>`
	}

	data_html := `<nav class="opennamu_search_page">`
	if page > 1 {
		data_html += link(page-1, tool.Get_language(db, "previous", true))
	}
	for number := max(1, page-2); number <= min(last_page, page+2); number++ {
		if number == page {
			data_html += `<strong aria-current="page">` + strconv.Itoa(number) + `</strong>`
		} else {
			data_html += link(number, strconv.Itoa(number))
		}
	}
	if page < last_page {
		data_html += link(page+1, tool.Get_language(db, "next", true))
	}
	return data_html + `</nav>`
}

func Search_result_html(result Search_result) string {
	document_url := "/w/" + tool.Url_parser(result.Title)
	data_html := `<li><div><a class="opennamu_search_title" href="` + document_url + `">` + result.Title_html + `</a>`
	if len(result.Category_list) > 0 {
		data_html += `<div class="opennamu_search_category">` + tool.HTML_escape(strings.Join(result.Category_list, " · ")) + `</div>`
	}
	if result.Snippet_html != "" {
		data_html += `<div class="opennamu_search_snippet">` + result.Snippet_html + `</div>`
	}
	data_html += `</div>`
	if result.Image_url != "" {
		data_html += `<a href="` + document_url + `" tabindex="-1" aria-hidden="true"><img src="` + Search_thumbnail_url(result.Image_url, 512) + `" alt="" loading="lazy"></a>`
	}
	return data_html + `</li>`
}

func Search_image_ratio(item Search_image) float64 {
	return min(max(float64(item.Width)/float64(item.Height), 0.45), 2.4)
}

func Search_image_html(item Search_image, keyword string, class string, order int) string {
	name := tool.HTML_escape(item.Document)
	return fmt.Sprintf(
		`<a class="%s" style="--ratio:%.3f;order:%d" href="/search_image/%s?search=%s"><img src="%s" alt="%s" loading="lazy"><span>%s</span></a>`,
		class, Search_image_ratio(item), order, tool.Url_parser(item.File), url.QueryEscape(keyword), Search_thumbnail_url(item.Url, 512), name, name,
	)
}

func Search_image_strip_html(db *sql.DB, keyword string, image_list []Search_image) string {
	if len(image_list) == 0 {
		return ""
	}

	data_html := `<section class="opennamu_search_strip"><header><h2>` + tool.Get_language(db, "image", true) + `</h2><a href="/search_image_page/1/` + tool.Url_parser(keyword) + `">` + tool.Get_language(db, "category_list_more", true) + `</a></header>`
	index := 0
	for row := 0; row < 2 && index < len(image_list); row++ {
		wide_sum := 0.0
		narrow_sum := 0.0
		row_html := ""
		for ; index < len(image_list) && wide_sum < 5; index++ {
			class := ""
			ratio := Search_image_ratio(image_list[index])
			if narrow_sum < 2.6 {
				narrow_sum += ratio
			} else {
				class = "opennamu_search_wide"
			}
			wide_sum += ratio
			row_html += Search_image_html(image_list[index], keyword, class, 0)
		}
		data_html += fmt.Sprintf(`<div style="--wide:%.3f;--narrow:%.3f">%s</div>`, max(5-wide_sum, 0), max(2.6-narrow_sum, 0), row_html)
	}
	return data_html + `</section>`
}

func Search_image_grid_html(keyword string, image_list []Search_image) string {
	column_html := [2]string{}
	column_height := [2]float64{}
	for index, item := range image_list {
		column := 0
		if column_height[1] < column_height[0] {
			column = 1
		}
		column_html[column] += Search_image_html(item, keyword, "", index)
		column_height[column] += 1/Search_image_ratio(item) + 0.2
	}
	return `<div class="opennamu_search_grid"><div>` + column_html[0] + `</div><div>` + column_html[1] + `</div></div>`
}

func View_search_image(config tool.Config, file_name string, keyword string) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	title := "file:" + file_name
	image_list, _ := Search_image_list(config, db, "", nil, tool.Qdrant_image_list(db, []string{title}), 0, 1, false)
	if len(image_list) == 0 {
		return tool.Get_redirect("/w/" + tool.Url_parser(title))
	}
	item := image_list[0]
	document_url := "/w/" + tool.Url_parser(item.Document)
	name := tool.HTML_escape(item.Document)

	data_html := `<div class="opennamu_search opennamu_search_type_image">`
	if keyword != "" {
		data_html += Search_tab_html(db, keyword, "image")
	}
	data_html += `<div class="opennamu_search_view"><a href="` + item.Url + `"><img src="` + item.Url + `" alt="` + name + `"></a><div><a class="opennamu_search_title" href="` + document_url + `">` + name + `</a>`
	data_html += `<p>` + Search_result_snippet(Search_data_map(db, []string{item.Document})[item.Document], "") + `</p><a class="opennamu_search_go" href="` + document_url + `">` + tool.Get_language(db, "go_document", true) + `</a></div></div>`

	similar_list, _ := Search_image_list(config, db, "", nil, tool.Qdrant_image_similar_list(db, title), 0, search_image_similar_count, true)
	if len(similar_list) > 0 {
		data_html += `<h2>` + tool.Get_language(db, "similar_image", true) + `</h2>` + Search_image_grid_html(keyword, similar_list)
	}
	data_html += `</div>`

	return tool.Get_template(
		db,
		config,
		item.Document,
		data_html,
		[]any{"(" + tool.Get_language(db, "image", true) + ")"},
		[][]any{},
		map[string]string{"search": keyword, "search_type": "image"},
	)
}

func View_main_search(config tool.Config, keyword string, num string, search_type string) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if keyword == "" {
		return tool.Get_redirect("/")
	}

	page := min(max(tool.Str_to_int(num), 1), search_result_max_count)
	url_keyword := tool.Url_parser(keyword)
	title_list := []string{}
	last_page := page
	page_url := ""
	strip_html := ""
	data_html := `<div class="opennamu_search opennamu_search_type_` + search_type + `">` + Search_tab_html(db, keyword, search_type)

	for _, prefix := range [][]string{{"분류:", "category:"}, {"사용자:", "user:"}, {"파일:", "file:"}} {
		if name, found := strings.CutPrefix(keyword, prefix[0]); found {
			name = prefix[1] + name
			data_html += `<p><a href="/search_page/1/` + tool.Url_parser(name) + `">` + tool.HTML_escape(name) + `</a></p>`
		}
	}

	result_exist := false
	switch search_type {
	case "image":
		page_url = "/search_image_page/{}/" + url_keyword
		_, title_match_list, hit_list := Search_all(config, db, keyword)
		image_list, has_next := Search_image_list(config, db, keyword, title_match_list, hit_list, (page-1)*search_image_page_size, search_image_page_size, false)
		if len(image_list) > 0 {
			result_exist = true
			data_html += Search_image_grid_html(keyword, image_list)
		}
		if has_next {
			last_page++
		}
	case "title", "data":
		page_url = "/search_page/{}/" + url_keyword
		if search_type == "data" {
			page_url = "/search_data_page/{}/" + url_keyword
		}
		has_next := false
		title_list, has_next = Search_title_page(config, db, keyword, search_type, page)
		if has_next {
			last_page++
		}
	default:
		page_url = "/search_all_page/{}/" + url_keyword
		all_list, title_match_list, hit_list := Search_all(config, db, keyword)
		last_page = (len(all_list) + search_all_page_size - 1) / search_all_page_size
		start := min((page-1)*search_all_page_size, len(all_list))
		title_list = all_list[start:min(start+search_all_page_size, len(all_list))]
		if page == 1 {
			image_list, _ := Search_image_list(config, db, keyword, title_match_list, hit_list, 0, 24, true)
			strip_html = Search_image_strip_html(db, keyword, image_list)
			result_exist = strip_html != ""
		}
	}

	if len(title_list) > 0 {
		result_exist = true
		result_list := Search_result_list(config, db, title_list, keyword)
		data_html += `<ul class="opennamu_search_list">`
		for index, result := range result_list {
			if index == search_image_strip_position && strip_html != "" {
				data_html += "</ul>" + strip_html + `<ul class="opennamu_search_list">`
				strip_html = ""
			}
			data_html += Search_result_html(result)
		}
		data_html += "</ul>"
	}
	data_html += strip_html

	if !result_exist {
		data_html += `<p>` + tool.Get_language(db, "search_no_result", true) + `</p>`
		if search_type != "image" {
			data_html += `<p><a class="opennamu_not_exist_link" href="/w/` + url_keyword + `">` + tool.HTML_escape(keyword) + `</a></p>`
		}
	}
	data_html += Search_page_html(db, page, last_page, page_url)

	if search_type == "title" && len(title_list) > 0 {
		related_api, related_err := Api_func_search_related(config, title_list[0])
		if related_err == nil {
			shown_titles := map[string]bool{}
			for _, title := range title_list {
				shown_titles[title] = true
			}

			filtered_names := make([]string, 0, len(related_api.Data))
			for _, name := range related_api.Data {
				if !shown_titles[name] {
					filtered_names = append(filtered_names, name)
				}
			}
			data_html += View_related_documents_html(db, config, title_list[0], filtered_names)
		}
	}
	data_html += `</div>`

	return tool.Get_template(
		db,
		config,
		keyword,
		data_html,
		[]any{"(" + tool.Get_language(db, "search", true) + ")"},
		[][]any{},
		map[string]string{"search": keyword, "search_type": search_type},
	)
}
