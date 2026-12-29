package test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opennamu/route"
	"opennamu/route/tool"
)

func Qdrant_test_overlap(document string, query string) bool {
	document_vector := tool.Qdrant_sparse_make(document, false)
	query_vector := tool.Qdrant_sparse_make(query, true)
	for _, query_index := range query_vector.Indices {
		found := false
		for _, document_index := range document_vector.Indices {
			if query_index == document_index {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return len(query_vector.Indices) > 0
}

func Test_qdrant_korean_tokens(t *testing.T) {
	document := "예루살렘에서 싸운 이집트의 술탄이다. Unity6 왕"
	for _, query := range []string{"예루살렘", "예루살렘에서", "이집트", "술탄", "왕", "UNITY6"} {
		if !Qdrant_test_overlap(document, query) {
			t.Errorf("query %q does not match", query)
		}
	}
	if Qdrant_test_overlap(document, "로마") {
		t.Error("unrelated query matches")
	}
}

func Test_qdrant_chunks_keep_source(t *testing.T) {
	lines := []string{"# 게임"}
	for index := 0; index < 60; index++ {
		lines = append(lines, fmt.Sprintf("문장 번호 %d 입니다. 십자군 전쟁을 다루는 전략 게임의 설명입니다.", index))
	}
	lines = append(lines, "## 등장인물", strings.Repeat("가", 2000))
	chunk_list := tool.Qdrant_chunk_list(strings.Join(lines, "\n"))
	joined := ""
	for _, chunk := range chunk_list {
		if tool.Get_len(chunk.Text) > 800 {
			t.Fatalf("chunk is too long: %d", tool.Get_len(chunk.Text))
		}
		joined += chunk.Text + "\n"
	}
	for _, line := range lines[:61] {
		if !strings.Contains(joined, line) {
			t.Fatalf("source line is missing: %q", line)
		}
	}
	if heading := chunk_list[len(chunk_list)-1].Heading; heading != "게임 > 등장인물" {
		t.Fatalf("heading = %q", heading)
	}
	if len(tool.Qdrant_chunk_list("")) != 1 {
		t.Fatal("an empty document must keep one chunk for its title")
	}
}

func Test_qdrant_hybrid_search_live(t *testing.T) {
	qdrant_url := os.Getenv("OPENNAMU_TEST_QDRANT_URL")
	if qdrant_url == "" {
		t.Skip("OPENNAMU_TEST_QDRANT_URL is not set")
	}

	embedding_fail := atomic.Bool{}
	embedding_count := atomic.Int32{}
	embedding_server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if embedding_fail.Load() {
			writer.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		embedding_count.Add(1)
		body := struct {
			Input []any `json:"input"`
		}{}
		_ = json.NewDecoder(request.Body).Decode(&body)
		data := []any{}
		for index, input := range body.Input {
			text, is_text := input.(string)
			if !is_text {
				text = "십자군 그림"
			}
			vector := make([]float32, 16)
			if !strings.Contains(text, "살라딘") && !strings.Contains(text, "예루살렘") && !strings.Contains(text, "술탄") && !strings.Contains(text, "이집트") && !strings.Contains(text, "비잔티움") {
				hash := fnv.New32a()
				_, _ = hash.Write([]byte(text))
				vector[2+hash.Sum32()%14] = 0.1
			}
			if strings.Contains(text, "십자군") || strings.Contains(text, "중세 전쟁") {
				vector[0] = 1
			} else {
				vector[1] = 1
			}
			data = append(data, map[string]any{"index": index, "embedding": vector})
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": data})
	}))
	defer embedding_server.Close()

	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range map[string]string{
		"qdrant_enable":     "on",
		"qdrant_url":        qdrant_url,
		"qdrant_collection": fmt.Sprintf("test_%d", time.Now().UnixNano()),
		"embedding_url":     embedding_server.URL,
		"embedding_model":   "test",
	} {
		exec("insert into other (name, data, coverage) values (?, ?, '')", name, value)
	}
	exec("insert into data (title, data) values ('살라딘', '예루살렘에서 이긴 이집트의 술탄이다.')")
	exec("insert into data (title, data) values ('성전', '십자군을 이끄는 전략 게임')")
	exec("insert into data (title, data) values ('농장', '작물을 키우는 게임')")
	exec("update data set data = '예루살렘 비밀' where title = 'RestrictedDoc'")

	config, enabled := tool.Qdrant_config_load(db)
	if !enabled {
		t.Fatal("configuration is not enabled")
	}
	defer func() { _ = config.Request(http.MethodDelete, "", nil, nil, 10*time.Second) }()

	if _, ok := tool.Qdrant_search(db, "예루살렘", false); ok {
		t.Fatal("search must not use an unfinished index")
	}
	if err := tool.Qdrant_reconcile(db, config); err != nil {
		t.Fatal(err)
	}
	changed, err := tool.Qdrant_changed_title_list(db, config)
	if err != nil || len(changed) != 0 {
		t.Fatalf("changed after reconcile = %v, %v", changed, err)
	}

	user := Identifier_config("regular_ip")
	search := func(query string) []string {
		return route.Api_func_search(user, query, "1", "data").Data
	}
	for _, query := range []string{"예루살렘", "술탄", "이집트"} {
		if result := search(query); len(result) == 0 || result[0] != "살라딘" {
			t.Fatalf("search %q = %v", query, result)
		}
	}
	if result := search("중세 전쟁"); len(result) == 0 || result[0] != "성전" {
		t.Fatalf("semantic search = %v", result)
	}
	if tool.Arr_in_str(search("예루살렘"), "RestrictedDoc") {
		t.Fatal("restricted document leaked")
	}

	exec("insert into data (title, data) values ('술탄 목록', '비어 있음')")
	page := route.View_main_search(user, "술탄", "1", "")
	title_position := strings.Index(page, "/w/"+tool.Url_parser("술탄 목록")+"\"")
	data_position := strings.Index(page, "/w/"+tool.Url_parser("살라딘")+"\"")
	if title_position < 0 || data_position < title_position || !strings.Contains(page, "예루살렘에서 이긴") {
		t.Fatalf("default search positions = %d, %d", title_position, data_position)
	}
	if strings.Contains(route.View_main_search(user, "예루살렘", "1", ""), "RestrictedDoc") {
		t.Fatal("restricted document leaked in the default search")
	}
	if page := route.View_main_search(user, "술탄", "1", "title"); strings.Contains(page, tool.Url_parser("살라딘")) {
		t.Fatal("title search shows body results")
	}
	exec("delete from data where title = '술탄 목록'")

	picture := bytes.Buffer{}
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 320, 180))); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"file:성.png", "file:비밀.png", "file:안 쓰는 그림.png"} {
		exec("insert into data (title, data) values (?, '')", title)
		if _, err := tool.File_blob_put(db, title, bytes.NewReader(picture.Bytes()), 0); err != nil {
			t.Fatal(err)
		}
	}
	exec("update data set data = '십자군을 이끄는 전략 게임 [file(file:성.png)]' where title = '성전'")
	exec("update data set data = '예루살렘 비밀 [file(file:비밀.png)]' where title = 'RestrictedDoc'")
	if err := tool.Qdrant_image_sync(db, config); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = config.Image_config().Request(http.MethodDelete, "", nil, nil, 10*time.Second) }()
	image_count := embedding_count.Load()
	if err := tool.Qdrant_image_sync(db, config); err != nil || embedding_count.Load() != image_count {
		t.Fatalf("unchanged images are embedded again: %v", err)
	}
	exec("insert into alist (name, acl) values ('regular_group', 'image_view')")
	image_href := "/search_image/" + tool.Url_parser("성.png")
	for _, search_type := range []string{"", "image"} {
		page := route.View_main_search(user, "중세 전쟁", "1", search_type)
		if strings.Count(page, image_href) != 1 {
			t.Fatalf("search type %q shows the image %d times", search_type, strings.Count(page, image_href))
		}
		if strings.Contains(page, tool.Url_parser("비밀.png")) || strings.Contains(page, "RestrictedDoc") || strings.Contains(page, tool.Url_parser("안 쓰는 그림.png")) {
			t.Fatalf("search type %q shows a hidden image", search_type)
		}
	}
	page = route.View_search_image(user, "성.png", "중세 전쟁")
	if !strings.Contains(page, "opennamu_search_view") || !strings.Contains(page, "opennamu_search_go") || !strings.Contains(page, "/w/"+tool.Url_parser("성전")) || !strings.Contains(page, "십자군을 이끄는 전략 게임") {
		t.Fatal("image view does not show its document")
	}
	if page := route.View_search_image(user, "비밀.png", ""); strings.Contains(page, "RestrictedDoc") || strings.Contains(page, "예루살렘") {
		t.Fatal("image view leaks a restricted document")
	}
	for _, title := range []string{"성전", "살라딘", "RestrictedDoc"} {
		exec("insert into back (title, link, type, data) values ('category:중세', ?, 'cat', '')", title)
	}
	for _, by_image := range []bool{false, true} {
		for _, word_list := range [][]string{{}, {"중세 전쟁", "<b>"}} {
			page := route.View_search_graph(user, word_list, "", by_image, "")
			if !strings.Contains(page, `<svg class="opennamu_graph_`) || !strings.Contains(page, "center="+url.QueryEscape("성전")) {
				t.Fatalf("graph %v, image %v does not show the document", word_list, by_image)
			}
			if strings.Contains(page, "RestrictedDoc") || strings.Contains(page, tool.Url_parser("비밀.png")) || strings.Contains(page, "<b>") {
				t.Fatalf("graph %v, image %v shows restricted or raw text", word_list, by_image)
			}
		}
	}
	for _, center := range []string{"성전", "category:중세"} {
		page := route.View_search_graph(user, nil, center, false, "")
		if !strings.Contains(page, `<a class="opennamu_search_go" href="/w/`+tool.Url_parser(center)+`"`) || !strings.Contains(page, "center="+url.QueryEscape("살라딘")) || strings.Contains(page, "RestrictedDoc") {
			t.Fatalf("graph around %s is wrong", center)
		}
	}
	if page := route.View_search_graph(user, nil, "RestrictedDoc", false, ""); strings.Contains(page, `<svg class="opennamu_graph_`) {
		t.Fatal("graph opens around a restricted document")
	}
	exec("delete from back where title = 'category:중세'")
	exec("update data set data = '십자군을 이끄는 전략 게임' where title = '성전'")
	exec("delete from data where title = 'file:비밀.png'")
	if err := tool.Qdrant_image_sync(db, config); err != nil {
		t.Fatal(err)
	}
	state, _, err := config.Image_config().Image_state()
	if err != nil || len(state) != 2 || len(state["file:성.png"].Document_list) != 0 {
		t.Fatalf("image state = %v, %v", state, err)
	}
	exec("update data set data = '예루살렘 비밀' where title = 'RestrictedDoc'")
	exec("delete from data where title like 'file:%'")

	for index := 0; index < 1000; index++ {
		if _, ok := tool.Qdrant_query_reserve(tool.Qdrant_default_search_rpm, time.Now()); !ok {
			break
		}
	}
	exec("insert into alist (name, acl) values ('manager_group', 'admin')")
	exec("insert into user_set (name, id, data) values ('acl', 'manager_ip', 'manager_group')")
	for ip, want := range map[string]int32{"regular_ip": 0, "admin_ip": 1, "manager_ip": 1} {
		embedding_count.Store(0)
		route.Api_func_search(Identifier_config(ip), "대기열 "+ip, "1", "data")
		if count := embedding_count.Load(); count != want {
			t.Fatalf("%s embedding requests in a full queue = %d", ip, count)
		}
	}

	embedding_fail.Store(true)
	if result := search("살라딘"); len(result) != 1 || result[0] != "살라딘" {
		t.Fatalf("keyword search without embedding = %v", result)
	}
	embedding_fail.Store(false)

	exec("update data set data = ? where title = '살라딘'", strings.Repeat("비잔티움 이야기\n", 300))
	if err := tool.Qdrant_document_list_sync(db, config, []string{"살라딘"}); err != nil {
		t.Fatal(err)
	}
	if result := search("비잔티움"); len(result) == 0 || result[0] != "살라딘" {
		t.Fatalf("updated search = %v", result)
	}
	exec("update data set data = '짧은 글' where title = '살라딘'")
	exec("delete from data where title = '농장'")
	changed, err = tool.Qdrant_changed_title_list(db, config)
	if err != nil || len(changed) != 2 {
		t.Fatalf("changed = %v, %v", changed, err)
	}
	if err := tool.Qdrant_document_list_sync(db, config, changed); err != nil {
		t.Fatal(err)
	}
	if changed, err = tool.Qdrant_changed_title_list(db, config); err != nil || len(changed) != 0 {
		t.Fatalf("stale points remain: %v, %v", changed, err)
	}

	title_list := []string{}
	for index := 0; index < 60; index++ {
		title := fmt.Sprintf("묶음 %d", index)
		title_list = append(title_list, title)
		exec("insert into data (title, data) values (?, '짧은 문서')", title)
	}
	embedding_count.Store(0)
	if err := tool.Qdrant_document_list_sync(db, config, title_list); err != nil {
		t.Fatal(err)
	}
	if count := embedding_count.Load(); count != 2 {
		t.Fatalf("embedding requests = %d", count)
	}
	if changed, err = tool.Qdrant_changed_title_list(db, config); err != nil || len(changed) != 0 {
		t.Fatalf("batched documents are not indexed: %v, %v", changed, err)
	}
}

func Test_qdrant_query_queue(t *testing.T) {
	now := time.Now().Add(time.Hour)
	immediate := 0
	waiting := 0
	last_wait := time.Duration(0)
	for {
		wait, ok := tool.Qdrant_query_reserve(60, now)
		if !ok {
			break
		}
		if wait < last_wait {
			t.Fatalf("queue order is broken: %s after %s", wait, last_wait)
		}
		last_wait = wait
		if wait == 0 {
			immediate++
		} else {
			waiting++
		}
	}
	if immediate != 10 || waiting != 10 {
		t.Fatalf("immediate = %d, waiting = %d", immediate, waiting)
	}
	if wait, ok := tool.Qdrant_query_reserve(60, now.Add(time.Minute)); !ok || wait != 0 {
		t.Fatalf("idle queue does not recover: %s, %v", wait, ok)
	}
}
