package route

import (
	"database/sql"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"opennamu/route/tool"
)

const (
	search_result_page_size  = 50
	search_result_fetch_size = 200
	search_result_max_count  = 1000
	search_all_page_size     = 10
	search_image_page_size   = 60
	search_image_min_size    = 100
	search_image_lead_count  = 10
	search_category_count    = 4
	search_snippet_size      = 200
)

var search_plain_block_regex = regexp.MustCompile(`(?s)\[[\p{L}_]+\(.*?\)\]|\[\[(?i:file|파일|category|분류):[^\]]*\]\]|\[\*[^\]]*\]|!\[[^\]]*\]\([^)]*\)|<!--.*?-->`)
var search_plain_skip_regex = regexp.MustCompile("^(?:\\||-{3,}|```|\\[[^\\]]*\\]\\([^)]*\\)$|\\{\\{\\{#!|\\*\\*(?:분류|Category):)")
var search_plain_link_regex = regexp.MustCompile(`\[\[(?:[^\]|]*\|)?([^\]]*)\]\]|\[([^\]]*)\]\([^)]*\)`)
var search_plain_mark_regex = regexp.MustCompile("^(?:[-*>]|\\d+\\.)\\s+|<[^>]*>|\\{\\{\\{(?:[#+-]\\S*\\s)?|\\}\\}\\}|'{2,}|\\*+|~~|`")

type Search_result struct {
	Title         string
	Title_html    string
	Snippet_html  string
	Category_list []string
	Image_url     string
}

type Search_image struct {
	File     string
	Document string
	Url      string
	Width    int
	Height   int
}

func Search_plain_text(data string) string {
	data = search_plain_block_regex.ReplaceAllString(strings.ReplaceAll(data, "\r", ""), "")
	line_list := []string{}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || search_plain_skip_regex.MatchString(line) {
			continue
		}
		if _, _, heading := tool.Qdrant_heading_parse(line); heading {
			continue
		}
		line = search_plain_link_regex.ReplaceAllString(line, "$1$2")
		line_list = append(line_list, strings.TrimSpace(search_plain_mark_regex.ReplaceAllString(line, "")))
	}
	return strings.Join(line_list, " ")
}

func Search_result_snippet(data string, keyword string) string {
	text := []rune(Search_plain_text(data))
	lower_text := strings.ToLower(string(text))
	start := 0
	for _, word := range strings.Fields(strings.ToLower(keyword)) {
		position := strings.Index(lower_text, word)
		if position < 0 {
			continue
		}
		position = min(tool.Get_len(lower_text[:position]), len(text))
		if position > search_snippet_size/4 {
			start = position
			for start > 0 && position-start < search_snippet_size/2 && !(text[start] == ' ' && strings.ContainsRune(".!?。", text[start-1])) {
				start--
			}
		}
		break
	}
	end := min(len(text), start+search_snippet_size)
	snippet := strings.TrimSpace(string(text[start:end]))
	if end < len(text) {
		snippet += "…"
	}
	return Search_highlight(snippet, keyword)
}

func Search_image_url(db *sql.DB, title string) string {
	storage_name, valid := File_storage_name(title)
	if !valid {
		return ""
	}
	revision := "1"
	tool.Query_row_DB(db, "select id from history where title = ? order by date desc limit 1", []any{&revision}, title)
	return "/image/" + tool.Url_parser(storage_name) + ".cache_v" + tool.Url_parser(revision)
}

func Search_thumbnail_url(image_url string, size int) string {
	return strings.Replace(image_url, "/image/", "/thumbnail/"+strconv.Itoa(size)+"/", 1)
}

func Search_data_map(db *sql.DB, title_list []string) map[string]string {
	data_map := map[string]string{}
	if len(title_list) == 0 {
		return data_map
	}
	values := []any{}
	for _, title := range title_list {
		values = append(values, title)
	}
	rows := tool.Query_DB(
		db,
		"select title, coalesce(data, '') from data where title in (?"+strings.Repeat(", ?", len(title_list)-1)+")",
		values...,
	)
	defer rows.Close()

	for rows.Next() {
		title := ""
		data := ""
		if err := rows.Scan(&title, &data); err != nil {
			panic(err)
		}
		data_map[title] = data
	}
	return data_map
}

func Search_result_list(config tool.Config, db *sql.DB, title_list []string, keyword string) []Search_result {
	auth_info := tool.Get_auth_info(db, config.IP)
	image_view := tool.Check_permission_with_auth("image_view", auth_info)
	data_map := Search_data_map(db, title_list)
	category_map := tool.Get_document_category_map(db, title_list)

	category_count := map[string]int{}
	image_title_list := []string{}
	for _, title := range title_list {
		for category := range category_map[title] {
			category_count[category]++
		}
		image_list := tool.Document_image_title_list(data_map[title])
		image_title_list = append(image_title_list, image_list[:min(len(image_list), 3)]...)
	}
	image_map := map[string]string{}
	if image_view {
		image_map = Search_data_map(db, image_title_list)
	}

	result_list := []Search_result{}
	for _, title := range title_list {
		result := Search_result{Title: title, Title_html: Search_highlight(title, keyword)}
		if !tool.Check_acl_with_auth(db, title, "", "render", config.IP, auth_info) {
			result_list = append(result_list, result)
			continue
		}
		data := data_map[title]
		result.Snippet_html = Search_result_snippet(data, keyword)

		for category := range category_map[title] {
			if len(title_list) < 3 || category_count[category] < len(title_list) {
				result.Category_list = append(result.Category_list, strings.TrimPrefix(category, "category:"))
			}
		}
		sort.Slice(result.Category_list, func(left int, right int) bool {
			left_position := strings.Index(data, ":"+result.Category_list[left])
			right_position := strings.Index(data, ":"+result.Category_list[right])
			if left_position != right_position {
				return left_position < right_position
			}
			return result.Category_list[left] < result.Category_list[right]
		})
		result.Category_list = result.Category_list[:min(len(result.Category_list), search_category_count)]

		for _, image_title := range tool.Document_image_title_list(data) {
			if _, exists := image_map[image_title]; exists && tool.Check_acl_with_auth(db, image_title, "", "render", config.IP, auth_info) {
				result.Image_url = Search_image_url(db, image_title)
				break
			}
		}
		result_list = append(result_list, result)
	}
	return result_list
}

func Search_title_rank(title string, keyword string) int {
	title = strings.ToLower(tool.Do_remove_spaces(title))
	keyword = strings.ToLower(tool.Do_remove_spaces(keyword))
	if title == keyword {
		return 0
	}
	if strings.HasPrefix(title, keyword) {
		return 1
	}
	return 2
}

func Search_title_page(config tool.Config, db *sql.DB, keyword string, search_type string, page int) ([]string, bool) {
	end := min(page*search_result_page_size, search_result_max_count)
	title_list, has_next := Search_allowed_title_list(config, db, keyword, search_type, 0, end+1, Search_file_skip(keyword))
	return title_list[min((page-1)*search_result_page_size, len(title_list)):], has_next && end < search_result_max_count
}

func Search_file_skip(keyword string) bool {
	return !strings.HasPrefix(strings.ToLower(keyword), "file:")
}

func Search_all(config tool.Config, db *sql.DB, keyword string) ([]string, []string, []tool.Qdrant_image) {
	file_skip := Search_file_skip(keyword)
	title_list, _ := Search_allowed_title_list(config, db, keyword, "title", 0, search_result_fetch_size+1, file_skip)
	sort.SliceStable(title_list, func(left int, right int) bool {
		return Search_title_rank(title_list[left], keyword) < Search_title_rank(title_list[right], keyword)
	})
	title_match_list := slices.Clone(title_list)

	hit_list, image_list, ok := tool.Qdrant_search_run(db, keyword, true, tool.Check_permission(db, "admin", config.IP))
	if !ok {
		data_list, _ := Search_allowed_title_list(config, db, keyword, "data", 0, search_result_page_size+1, file_skip)
		for _, title := range data_list {
			hit_list = append(hit_list, tool.Qdrant_hit{Title: title})
		}
	}

	auth_info := tool.Get_auth_info(db, config.IP)
	for _, hit := range hit_list {
		if (file_skip && strings.HasPrefix(hit.Title, "file:")) || slices.Contains(title_list, hit.Title) {
			continue
		}
		if tool.Check_acl_with_auth(db, hit.Title, "", "render", config.IP, auth_info) {
			title_list = append(title_list, hit.Title)
		}
	}
	return title_list, title_match_list, image_list
}

func Search_image_list(config tool.Config, db *sql.DB, keyword string, title_match_list []string, image_list []tool.Qdrant_image, offset int, count int, document_once bool) ([]Search_image, bool) {
	result_list := []Search_image{}
	auth_info := tool.Get_auth_info(db, config.IP)
	if !tool.Check_permission_with_auth("image_view", auth_info) {
		return result_list, false
	}

	title_match_list = title_match_list[:min(len(title_match_list), search_image_lead_count)]
	data_map := Search_data_map(db, title_match_list)
	lead_list := []tool.Qdrant_image{}
	for index, title := range title_match_list {
		lead := tool.Qdrant_image_list(db, tool.Document_image_title_list(data_map[title]))
		if len(title_match_list) > 1 && (index > 0 || Search_title_rank(title, keyword) > 0) {
			lead = lead[:min(len(lead), 1)]
		}
		for _, item := range lead {
			item.Document_list = []string{title}
			lead_list = append(lead_list, item)
		}
	}

	shown := map[string]bool{}
	skip := offset
	for _, item := range append(lead_list, image_list...) {
		if shown[item.Title] || min(item.Width, item.Height) < search_image_min_size || !tool.Check_acl_with_auth(db, item.Title, "", "render", config.IP, auth_info) {
			continue
		}
		document := ""
		for _, title := range item.Document_list {
			if tool.Check_acl_with_auth(db, title, "", "render", config.IP, auth_info) {
				document = title
				break
			}
		}
		if document == "" || (document_once && shown[document]) {
			continue
		}
		shown[item.Title] = true
		shown[document] = true
		if skip > 0 {
			skip--
			continue
		}
		if len(result_list) >= count {
			return result_list, true
		}
		result_list = append(result_list, Search_image{File: strings.TrimPrefix(item.Title, "file:"), Document: document, Url: Search_image_url(db, item.Title), Width: item.Width, Height: item.Height})
	}
	return result_list, false
}

type Api_func_search_result struct {
	Response tool.Api_status `json:"response"`
	Data     []string        `json:"data"`
	Has_next bool            `json:"has_next"`
}

func Api_func_search(config tool.Config, keyword string, num_str string, search_type string) Api_func_search_result {
	page := tool.Str_to_int(num_str)
	num := 0
	if page*search_result_page_size > 0 {
		num = page*search_result_page_size - search_result_page_size
	}

	db := tool.DB_connect()
	defer tool.DB_close(db)

	title_list, has_next := Search_allowed_title_list(config, db, keyword, search_type, num, search_result_page_size+1)

	return Api_func_search_result{Response: tool.Api_status_ok, Data: title_list, Has_next: has_next}
}

func Search_sql_title_list(db *sql.DB, query string, pattern string, offset int, limit int) []string {
	title_list := []string{}

	rows := tool.Query_DB(db, query, pattern, offset, limit)
	defer rows.Close()

	for rows.Next() {
		var title string

		err := rows.Scan(&title)
		if err != nil {
			panic(err)
		}

		title_list = append(title_list, title)
	}

	return title_list
}

func Search_qdrant_hit_list(config tool.Config, db *sql.DB, keyword string) ([]tool.Qdrant_hit, bool) {
	hit_list, ok := tool.Qdrant_search(db, keyword, tool.Check_permission(db, "admin", config.IP))
	if !ok {
		return nil, false
	}

	auth_info := tool.Get_auth_info(db, config.IP)
	allowed_list := []tool.Qdrant_hit{}
	for _, hit := range hit_list {
		if tool.Check_acl_with_auth(db, hit.Title, "", "render", config.IP, auth_info) {
			allowed_list = append(allowed_list, hit)
		}
	}
	return allowed_list, true
}

func Search_allowed_title_list(config tool.Config, db *sql.DB, keyword string, search_type string, offset int, want int, file_skip ...bool) ([]string, bool) {
	skip_file := len(file_skip) > 0 && file_skip[0]
	if search_type == "data" {
		if hit_list, ok := Search_qdrant_hit_list(config, db, keyword); ok {
			title_list := []string{}
			for index := offset; index < len(hit_list) && len(title_list) < want; index++ {
				if skip_file && strings.HasPrefix(hit_list[index].Title, "file:") {
					continue
				}
				title_list = append(title_list, hit_list[index].Title)
			}
			if len(title_list) >= want {
				return title_list[:want-1], true
			}
			return title_list, false
		}
	}

	name := keyword
	query := "select title from data where data collate nocase like ? escape '!' order by title limit ?, ?"
	if search_type == "title" {
		name = tool.Do_remove_spaces(name)
		query = "select title from data where replace(title, ' ', '') collate nocase like ? escape '!' order by title limit ?, ?"
	}

	pattern := "%" + Move_all_like_escape(name) + "%"

	allowed_list := []string{}
	scan_offset := offset
	use_index := false
	source_decided := false
	more := true

	auth_info := tool.Get_auth_info(db, config.IP)

	for more && len(allowed_list) < want {
		batch_list := []string{}

		if !source_decided {
			source_decided = true

			if keyword != "" {
				if index_list, ok := tool.Search_index_search(name, search_type, scan_offset, search_result_fetch_size); ok {
					use_index = true
					batch_list = index_list
				}
			}

			if !use_index {
				batch_list = Search_sql_title_list(db, query, pattern, scan_offset, search_result_fetch_size)
			}
		} else if use_index {
			index_list, ok := tool.Search_index_search(name, search_type, scan_offset, search_result_fetch_size)
			if ok {
				batch_list = index_list
			} else {

				use_index = false
				batch_list = Search_sql_title_list(db, query, pattern, scan_offset, search_result_fetch_size)
			}
		} else {
			batch_list = Search_sql_title_list(db, query, pattern, scan_offset, search_result_fetch_size)
		}

		if len(batch_list) < search_result_fetch_size {
			more = false
		}
		if len(batch_list) == 0 {
			break
		}

		scan_offset += len(batch_list)

		for _, title := range batch_list {
			if skip_file && strings.HasPrefix(title, "file:") {
				continue
			}
			if !tool.Check_acl_with_auth(db, title, "", "render", config.IP, auth_info) {
				continue
			}

			allowed_list = append(allowed_list, title)
			if len(allowed_list) >= want {
				break
			}
		}
	}

	has_next := len(allowed_list) >= want
	if has_next {
		allowed_list = allowed_list[:want-1]
	}

	return allowed_list, has_next
}
