package tool

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const qdrant_image_max_bytes = 20 << 20
const qdrant_image_max_pixels = 50_000_000
const qdrant_image_document_limit = 10
const qdrant_image_failure_limit = 5
const qdrant_image_retry_max = time.Hour

var qdrant_image_name_regex = regexp.MustCompile("(?i)(?:file|파일):([^\\n|\\[\\](){},&<>\"]+\\.(?:jpe?g|png|gif|webp))|([^\\s=:/|\\[\\](){},&<>\"'\\\\]+\\.(?:jpe?g|png|gif|webp))")
var err_qdrant_image_unusable = errors.New("image cannot be indexed")

type Qdrant_image struct {
	Title         string   `json:"title"`
	Hash          string   `json:"hash"`
	Width         int      `json:"width"`
	Height        int      `json:"height"`
	Document_list []string `json:"document"`
}

func Document_image_title_list(data string) []string {
	title_list := []string{}
	for _, match := range qdrant_image_name_regex.FindAllStringSubmatch(data, -1) {
		title := "file:" + strings.TrimSpace(match[1]+match[2])
		if !slices.Contains(title_list, title) {
			title_list = append(title_list, title)
		}
	}
	return title_list
}

func (config Qdrant_config) Image_config() Qdrant_config {
	config.Collection += "_image"
	return config
}

func Qdrant_image_mime(title string) string {
	switch strings.ToLower(filepath.Ext(title)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	}
	return ""
}

func Qdrant_image_local_path(db *sql.DB, title string) string {
	extension := filepath.Ext(title)
	name := strings.TrimSuffix(strings.TrimPrefix(title, "file:"), extension)
	return filepath.Join(Get_file_main_dir(db), File_name_to_dir(name, strings.TrimPrefix(strings.ToLower(extension), ".")))
}

func Qdrant_image_source_map(db *sql.DB) (map[string]*Qdrant_image, error) {
	image_map := map[string]*Qdrant_image{}
	scan := func(query string, use func(string, string)) error {
		rows, err := db.Query(DB_change(query))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			title := ""
			value := ""
			if err := rows.Scan(&title, &value); err != nil {
				return err
			}
			use(title, value)
		}
		return rows.Err()
	}

	document_map := map[string][]string{}
	title_list := []string{}
	if err := scan("select title, coalesce(data, '') from data order by title", func(title string, data string) {
		if strings.HasPrefix(title, "file:") {
			if Qdrant_image_mime(title) != "" {
				title_list = append(title_list, title)
			}
			return
		}
		for _, image_title := range Document_image_title_list(data) {
			if len(document_map[image_title]) < qdrant_image_document_limit {
				document_map[image_title] = append(document_map[image_title], title)
			}
		}
	}); err != nil {
		return nil, err
	}

	etag_map := map[string]string{}
	if err := scan("select doc_name, blob_etag from file_blob where blob_etag != ''", func(title string, etag string) {
		etag_map[title] = etag
	}); err != nil {
		return nil, err
	}

	blob_first := File_blob_available(db)
	for _, title := range title_list {
		hash := etag_map[title]
		if hash == "" || !blob_first {
			if info, err := os.Stat(Qdrant_image_local_path(db, title)); err == nil && !info.IsDir() {
				hash = "local:" + strconv.FormatInt(info.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(info.Size(), 10)
			}
		}
		if hash != "" {
			image_map[title] = &Qdrant_image{Title: title, Hash: hash, Document_list: append([]string{}, document_map[title]...)}
		}
	}
	return image_map, nil
}

func Qdrant_image_read(db *sql.DB, item *Qdrant_image) ([]byte, error) {
	var reader io.ReadCloser
	var err error
	if strings.HasPrefix(item.Hash, "local:") {
		reader, err = os.Open(Qdrant_image_local_path(db, item.Title))
	} else {
		reader, err = File_blob_open(db, item.Title)
	}
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	data, err := io.ReadAll(io.LimitReader(reader, qdrant_image_max_bytes+1))
	if err != nil {
		return nil, err
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > qdrant_image_max_bytes || int64(size.Width)*int64(size.Height) > qdrant_image_max_pixels {
		return nil, err_qdrant_image_unusable
	}
	item.Width = size.Width
	item.Height = size.Height
	return data, nil
}

func (config Qdrant_config) Image_state() (map[string]Qdrant_image, bool, error) {
	state_map := map[string]Qdrant_image{}
	var offset any
	for {
		body := map[string]any{"limit": qdrant_scroll_size, "with_payload": true, "with_vector": false}
		if offset != nil {
			body["offset"] = offset
		}
		response := struct {
			Result struct {
				Points []struct {
					Payload Qdrant_image `json:"payload"`
				} `json:"points"`
				Next_page_offset any `json:"next_page_offset"`
			} `json:"result"`
		}{}
		err := config.Request(http.MethodPost, "/points/scroll", body, &response, qdrant_index_timeout)
		if errors.Is(err, err_qdrant_not_found) {
			return state_map, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		for _, point := range response.Result.Points {
			state_map[point.Payload.Title] = point.Payload
		}
		offset = response.Result.Next_page_offset
		if offset == nil {
			return state_map, true, nil
		}
	}
}

func (config Qdrant_config) Index_image(db *sql.DB, item *Qdrant_image, exists *bool) error {
	data, err := Qdrant_image_read(db, item)
	if err != nil {
		return err
	}
	vector_list, err := config.Embed_input([]any{map[string]any{"content": []any{map[string]any{
		"type":      "image_url",
		"image_url": map[string]any{"url": "data:" + Qdrant_image_mime(item.Title) + ";base64," + base64.StdEncoding.EncodeToString(data)},
	}}}}, 1, qdrant_index_timeout)
	if err != nil {
		return err
	}
	if !*exists {
		if err := config.Request(http.MethodPut, "", map[string]any{
			"vectors": map[string]any{"size": len(vector_list[0]), "distance": "Cosine"},
		}, nil, qdrant_index_timeout); err != nil {
			return err
		}
		*exists = true
	}
	return config.Request(http.MethodPut, "/points?wait=true", map[string]any{"points": []any{map[string]any{
		"id":      Qdrant_point_id(item.Title, 0),
		"vector":  vector_list[0],
		"payload": item,
	}}}, nil, qdrant_index_timeout)
}

func Qdrant_image_sync(db *sql.DB, config Qdrant_config) error {
	source_map, err := Qdrant_image_source_map(db)
	if err != nil {
		return err
	}
	image_config := config.Image_config()
	state_map, exists, err := image_config.Image_state()
	if err != nil {
		return err
	}

	delete_list := []string{}
	for title := range state_map {
		if source_map[title] == nil {
			delete_list = append(delete_list, Qdrant_point_id(title, 0))
		}
	}
	if len(delete_list) > 0 {
		if err := image_config.Request(http.MethodPost, "/points/delete?wait=true", map[string]any{"points": delete_list}, nil, qdrant_index_timeout); err != nil {
			return err
		}
	}

	count := 0
	fail_count := 0
	fail_streak := 0
	var last_err error
	for title, item := range source_map {
		state, indexed := state_map[title]
		if indexed && state.Hash == item.Hash {
			if !slices.Equal(state.Document_list, item.Document_list) {
				if err := image_config.Request(http.MethodPost, "/points/payload?wait=true", map[string]any{
					"payload": map[string]any{"document": item.Document_list},
					"points":  []string{Qdrant_point_id(title, 0)},
				}, nil, qdrant_index_timeout); err != nil {
					return err
				}
			}
			continue
		}
		if current, enabled := Qdrant_config_load(db); !enabled || current != config {
			return errors.New("settings changed while indexing images")
		}
		if err := image_config.Index_image(db, item, &exists); errors.Is(err, err_qdrant_image_unusable) {
			continue
		} else if err != nil {
			last_err = fmt.Errorf("%s: %w", title, err)
			fail_count++
			fail_streak++
			if fail_streak >= qdrant_image_failure_limit {
				return last_err
			}
			continue
		}
		fail_streak = 0
		count++
	}
	if count > 0 {
		log.Printf("[QDRANT] image index updated: %d image(s)", count)
	}
	if fail_count > 0 {
		return fmt.Errorf("%d image(s) are not indexed yet: %w", fail_count, last_err)
	}
	return nil
}

func Qdrant_image_worker() {
	done := ""
	failure_count := 0
	for {
		interval := Qdrant_default_index_minute * time.Minute
		if err := Search_index_attempt(func() error {
			db := DB_connect()
			defer DB_close(db)
			interval = time.Duration(Mcp_rpm(db, "qdrant_index_minute", Qdrant_default_index_minute)) * time.Minute
			config, enabled := Qdrant_config_load(db)
			if !enabled {
				done = ""
				return nil
			}
			id, title, date := "", "", ""
			Query_row_DB(db, "select id, title, date from rc where type = 'normal' order by date desc limit 1", []any{&id, &title, &date})
			state := strings.Join([]string{Qdrant_ready_key(config), id, title, date}, "\n")
			if state == done {
				return nil
			}
			if err := Qdrant_image_sync(db, config); err != nil {
				return err
			}
			done = state
			return nil
		}); err != nil {
			failure_count++
			interval = min(interval*time.Duration(1<<min(failure_count-1, 10)), max(interval, qdrant_image_retry_max))
			log.Printf("[QDRANT] image indexing failed: %v; retrying in %s", err, interval)
		} else {
			failure_count = 0
		}
		time.Sleep(interval)
	}
}

func (config Qdrant_config) Search_image(query any) []Qdrant_image {
	response := struct {
		Result struct {
			Points []struct {
				Payload Qdrant_image `json:"payload"`
			} `json:"points"`
		} `json:"result"`
	}{}
	if err := config.Request(http.MethodPost, "/points/query", map[string]any{
		"query":        query,
		"limit":        qdrant_candidate_size,
		"with_payload": true,
	}, &response, qdrant_search_timeout); err != nil {
		if !errors.Is(err, err_qdrant_not_found) {
			log.Printf("[QDRANT] image search failed: %v", err)
		}
		return nil
	}

	image_list := []Qdrant_image{}
	for _, point := range response.Result.Points {
		image_list = append(image_list, point.Payload)
	}
	return image_list
}

func Qdrant_image_similar_list(db *sql.DB, title string) []Qdrant_image {
	config, enabled := Qdrant_config_load(db)
	if !enabled {
		return nil
	}
	return config.Image_config().Search_image(Qdrant_point_id(title, 0))
}

func Qdrant_image_list(db *sql.DB, title_list []string) []Qdrant_image {
	config, enabled := Qdrant_config_load(db)
	if !enabled || len(title_list) == 0 {
		return nil
	}
	id_list := []string{}
	for _, title := range title_list {
		id_list = append(id_list, Qdrant_point_id(title, 0))
	}
	response := struct {
		Result []struct {
			Payload Qdrant_image `json:"payload"`
		} `json:"result"`
	}{}
	if err := config.Image_config().Request(http.MethodPost, "/points", map[string]any{"ids": id_list, "with_payload": true}, &response, qdrant_search_timeout); err != nil {
		return nil
	}

	image_map := map[string]Qdrant_image{}
	for _, point := range response.Result {
		image_map[point.Payload.Title] = point.Payload
	}
	image_list := []Qdrant_image{}
	for _, title := range title_list {
		if item, exists := image_map[title]; exists {
			image_list = append(image_list, item)
		}
	}
	return image_list
}
