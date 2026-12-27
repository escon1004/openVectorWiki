package test

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/http/httptest"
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
			Input []string `json:"input"`
		}{}
		_ = json.NewDecoder(request.Body).Decode(&body)
		data := []any{}
		for index, text := range body.Input {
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

	if _, ok := tool.Qdrant_search(db, "예루살렘"); ok {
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

	embedding_fail.Store(true)
	if result := search("술탄"); len(result) != 1 || result[0] != "살라딘" {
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
