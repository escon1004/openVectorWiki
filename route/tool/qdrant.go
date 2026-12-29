package tool

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const Qdrant_default_collection = "opennamu"
const Qdrant_default_index_minute = 5
const qdrant_index_version = "1"
const qdrant_index_timeout = 60 * time.Second
const qdrant_search_timeout = 5 * time.Second
const qdrant_batch_size = 32
const qdrant_scroll_size = 1000
const qdrant_candidate_size = 200
const qdrant_keyword_max_length = 1000
const qdrant_bm25_weight = 1.0
const qdrant_dense_weight = 2.0

var qdrant_collection_regex = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var err_qdrant_not_found = errors.New("qdrant resource not found")

type Qdrant_config struct {
	Url             string
	Api_key         string
	Collection      string
	Embedding_url   string
	Embedding_model string
	Embedding_key   string
}

type Qdrant_hit struct {
	Title string
	Chunk int
}

func Qdrant_collection_valid(name string) bool {
	return qdrant_collection_regex.MatchString(name)
}

func Qdrant_config_load(db *sql.DB) (Qdrant_config, bool) {
	value := func(name string) string {
		return strings.TrimSpace(Get_setting_value_exact(db, name, "", ""))
	}

	config := Qdrant_config{
		Url:             strings.TrimRight(value("qdrant_url"), "/"),
		Api_key:         value("qdrant_api_key"),
		Embedding_url:   strings.TrimRight(value("embedding_url"), "/"),
		Embedding_model: value("embedding_model"),
		Embedding_key:   value("embedding_api_key"),
	}
	collection := value("qdrant_collection")
	if collection == "" {
		collection = Qdrant_default_collection
	}
	if value("qdrant_enable") == "" || config.Url == "" || config.Embedding_url == "" || config.Embedding_model == "" || !Qdrant_collection_valid(collection) {
		return Qdrant_config{}, false
	}

	sum := sha256.Sum256([]byte(qdrant_index_version + "\n" + config.Embedding_url + "\n" + config.Embedding_model))
	config.Collection = collection + "_" + hex.EncodeToString(sum[:4])
	return config, true
}

func Qdrant_http_post(method string, target string, header map[string]string, body any, out any, timeout time.Duration) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, target, reader)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	for name, value := range header {
		request.Header.Set(name, value)
	}

	client := &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusNotFound {
		return err_qdrant_not_found
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 300))
		return fmt.Errorf("status %s: %s", response.Status, message)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(response.Body, 64<<20)).Decode(out)
}

func (config Qdrant_config) Request(method string, path string, body any, out any, timeout time.Duration) error {
	header := map[string]string{}
	if config.Api_key != "" {
		header["api-key"] = config.Api_key
	}
	target := config.Url + "/collections/" + url.PathEscape(config.Collection) + path
	if err := Qdrant_http_post(method, target, header, body, out, timeout); err != nil {
		return fmt.Errorf("qdrant: %w", err)
	}
	return nil
}

func (config Qdrant_config) Embed(text_list []string, timeout time.Duration) ([][]float32, error) {
	return config.Embed_input(text_list, len(text_list), timeout)
}

func (config Qdrant_config) Embed_input(input any, count int, timeout time.Duration) ([][]float32, error) {
	header := map[string]string{}
	if config.Embedding_key != "" {
		header["Authorization"] = "Bearer " + config.Embedding_key
	}
	response := struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}{}
	body := map[string]any{"model": config.Embedding_model, "input": input}
	if err := Qdrant_http_post(http.MethodPost, config.Embedding_url+"/embeddings", header, body, &response, timeout); err != nil {
		return nil, fmt.Errorf("embedding: %w", err)
	}

	vector_list := make([][]float32, count)
	for _, item := range response.Data {
		if item.Index < 0 || item.Index >= len(vector_list) || len(item.Embedding) == 0 {
			return nil, errors.New("embedding: invalid response")
		}
		vector_list[item.Index] = item.Embedding
	}
	for _, vector := range vector_list {
		if len(vector) == 0 {
			return nil, errors.New("embedding: incomplete response")
		}
	}
	return vector_list, nil
}

func (config Qdrant_config) Ensure_collection() error {
	err := config.Request(http.MethodGet, "", nil, nil, qdrant_index_timeout)
	if errors.Is(err, err_qdrant_not_found) {
		vector_list, embed_err := config.Embed([]string{"openNAMU"}, qdrant_index_timeout)
		if embed_err != nil {
			return embed_err
		}
		err = config.Request(http.MethodPut, "", map[string]any{
			"vectors": map[string]any{
				"dense": map[string]any{"size": len(vector_list[0]), "distance": "Cosine"},
			},
			"sparse_vectors": map[string]any{
				"bm25": map[string]any{"modifier": "idf"},
			},
		}, nil, qdrant_index_timeout)
	}
	if err != nil {
		return err
	}
	return config.Request(http.MethodPut, "/index?wait=true", map[string]any{
		"field_name":   "title",
		"field_schema": "keyword",
	}, nil, qdrant_index_timeout)
}

func Qdrant_point_id(title string, chunk int) string {
	sum := sha256.Sum256([]byte(title + "\n" + strconv.Itoa(chunk)))
	sum[6] = (sum[6] & 0x0f) | 0x80
	sum[8] = (sum[8] & 0x3f) | 0x80
	id := hex.EncodeToString(sum[:16])
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
}

func Qdrant_data_hash(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

type qdrant_index_batch struct {
	config      Qdrant_config
	text_list   []string
	point_list  []map[string]any
	filter_list []any
}

func (batch *qdrant_index_batch) Send() error {
	if len(batch.text_list) > 0 {
		vector_list, err := batch.config.Embed(batch.text_list, qdrant_index_timeout)
		if err != nil {
			return err
		}
		for index, text := range batch.text_list {
			batch.point_list[index]["vector"] = map[string]any{
				"dense": vector_list[index],
				"bm25":  Qdrant_sparse_make(text, false),
			}
		}
		if err := batch.config.Request(http.MethodPut, "/points?wait=true", map[string]any{"points": batch.point_list}, nil, qdrant_index_timeout); err != nil {
			return err
		}
	}
	if len(batch.filter_list) > 0 {
		if err := batch.config.Request(http.MethodPost, "/points/delete?wait=true", map[string]any{
			"filter": map[string]any{"should": batch.filter_list},
		}, nil, qdrant_index_timeout); err != nil {
			return err
		}
	}
	*batch = qdrant_index_batch{config: batch.config}
	return nil
}

func Qdrant_document_list_sync(db *sql.DB, config Qdrant_config, title_list []string) error {
	batch := qdrant_index_batch{config: config}
	for _, title := range title_list {
		filter := map[string]any{"must": []any{map[string]any{"key": "title", "match": map[string]any{"value": title}}}}

		data := ""
		err := db.QueryRow(DB_change("select coalesce(data, '') from data where title = ?"), title).Scan(&data)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			hash := Qdrant_data_hash(data)
			filter["must_not"] = []any{map[string]any{"key": "hash", "match": map[string]any{"value": hash}}}
			chunk_list := Qdrant_chunk_list(data)
			for index, chunk := range chunk_list {
				if len(batch.text_list) >= qdrant_batch_size {
					if err := batch.Send(); err != nil {
						return err
					}
				}
				batch.text_list = append(batch.text_list, Qdrant_chunk_index_text(title, chunk))
				batch.point_list = append(batch.point_list, map[string]any{
					"id": Qdrant_point_id(title, index),
					"payload": map[string]any{
						"title": title,
						"chunk": index,
						"total": len(chunk_list),
						"hash":  hash,
					},
				})
			}
		}

		batch.filter_list = append(batch.filter_list, filter)
		if len(batch.filter_list) >= qdrant_batch_size {
			if err := batch.Send(); err != nil {
				return err
			}
		}
	}
	return batch.Send()
}

type qdrant_index_state struct {
	hash    string
	total   int
	count   int
	invalid bool
}

func (config Qdrant_config) Index_state() (map[string]qdrant_index_state, error) {
	state_map := map[string]qdrant_index_state{}
	var offset any
	for {
		body := map[string]any{"limit": qdrant_scroll_size, "with_payload": true, "with_vector": false}
		if offset != nil {
			body["offset"] = offset
		}
		response := struct {
			Result struct {
				Points []struct {
					Payload struct {
						Title string `json:"title"`
						Total int    `json:"total"`
						Hash  string `json:"hash"`
					} `json:"payload"`
				} `json:"points"`
				Next_page_offset any `json:"next_page_offset"`
			} `json:"result"`
		}{}
		if err := config.Request(http.MethodPost, "/points/scroll", body, &response, qdrant_index_timeout); err != nil {
			return nil, err
		}
		for _, point := range response.Result.Points {
			state, exists := state_map[point.Payload.Title]
			if !exists {
				state.hash = point.Payload.Hash
				state.total = point.Payload.Total
			} else if state.hash != point.Payload.Hash {
				state.invalid = true
			}
			state.count++
			state_map[point.Payload.Title] = state
		}
		offset = response.Result.Next_page_offset
		if offset == nil {
			return state_map, nil
		}
	}
}

func Qdrant_changed_title_list(db *sql.DB, config Qdrant_config) ([]string, error) {
	state_map, err := config.Index_state()
	if err != nil {
		return nil, err
	}

	rows, err := db.Query(DB_change("select title, coalesce(data, '') from data"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	title_list := []string{}
	for rows.Next() {
		title := ""
		data := ""
		if err := rows.Scan(&title, &data); err != nil {
			return nil, err
		}
		state, exists := state_map[title]
		if !exists || state.invalid || state.count != state.total || state.hash != Qdrant_data_hash(data) {
			title_list = append(title_list, title)
		}
		delete(state_map, title)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for title := range state_map {
		title_list = append(title_list, title)
	}
	return title_list, nil
}

func Qdrant_search(db *sql.DB, keyword string, unlimited bool) ([]Qdrant_hit, bool) {
	hit_list, _, ok := Qdrant_search_run(db, keyword, false, unlimited)
	return hit_list, ok
}

func Qdrant_search_run(db *sql.DB, keyword string, with_image bool, unlimited bool) ([]Qdrant_hit, []Qdrant_image, bool) {
	keyword = strings.TrimSpace(keyword)
	config, enabled := Qdrant_config_load(db)
	if !enabled || keyword == "" || !Qdrant_ready(config) {
		return nil, nil, false
	}

	keyword = Get_slice(keyword, 0, min(Get_len(keyword), qdrant_keyword_max_length))
	image_list := []Qdrant_image{}

	prefetch_list := []any{}
	weight_list := []float64{}
	if sparse := Qdrant_sparse_make(keyword, true); len(sparse.Indices) > 0 {
		prefetch_list = append(prefetch_list, map[string]any{"query": sparse, "using": "bm25", "limit": qdrant_candidate_size})
		weight_list = append(weight_list, qdrant_bm25_weight)
	}
	vector, err := config.Embed_query(db, keyword, unlimited)
	if err != nil {
		log.Printf("[QDRANT] query embedding failed: %v", err)
	} else {
		prefetch_list = append(prefetch_list, map[string]any{"query": vector, "using": "dense", "limit": qdrant_candidate_size})
		weight_list = append(weight_list, qdrant_dense_weight)
		if with_image {
			image_list = config.Image_config().Search_image(vector)
		}
	}
	if len(prefetch_list) == 0 {
		return nil, nil, false
	}

	response := struct {
		Result struct {
			Groups []struct {
				Hits []struct {
					Payload struct {
						Title string `json:"title"`
						Chunk int    `json:"chunk"`
					} `json:"payload"`
				} `json:"hits"`
			} `json:"groups"`
		} `json:"result"`
	}{}
	if err := config.Request(http.MethodPost, "/points/query/groups", map[string]any{
		"prefetch":     prefetch_list,
		"query":        map[string]any{"rrf": map[string]any{"weights": weight_list}},
		"group_by":     "title",
		"group_size":   1,
		"limit":        qdrant_candidate_size,
		"with_payload": true,
	}, &response, qdrant_search_timeout); err != nil {
		log.Printf("[QDRANT] search failed: %v", err)
		return nil, nil, false
	}

	hit_list := []Qdrant_hit{}
	for _, group := range response.Result.Groups {
		if len(group.Hits) > 0 {
			hit_list = append(hit_list, Qdrant_hit{Title: group.Hits[0].Payload.Title, Chunk: group.Hits[0].Payload.Chunk})
		}
	}
	return hit_list, image_list, true
}
