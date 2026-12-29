package tool

import (
	"database/sql"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

const qdrant_graph_scroll_size = 256
const qdrant_graph_cache_time = 5 * time.Minute

var qdrant_graph_lock sync.Mutex
var qdrant_graph_time time.Time
var qdrant_graph_key = ""
var qdrant_graph_map = map[string]*Qdrant_graph_document{}

type Qdrant_graph_document struct {
	Title         string
	Image         string
	Category_list []string
	Text_vector   []float32
	Image_vector  []float32
}

func Qdrant_vector_mean(vector_list [][]float32) []float32 {
	if len(vector_list) == 0 {
		return nil
	}
	mean := make([]float32, len(vector_list[0]))
	for _, vector := range vector_list {
		if len(vector) != len(mean) {
			return nil
		}
		for index, value := range vector {
			mean[index] += value / float32(len(vector_list))
		}
	}
	return mean
}

func Qdrant_vector_similarity(left []float32, right []float32) float64 {
	if len(left) == 0 || len(left) != len(right) {
		return -1
	}
	dot, left_size, right_size := 0.0, 0.0, 0.0
	for index := range left {
		left_value, right_value := float64(left[index]), float64(right[index])
		dot += left_value * right_value
		left_size += left_value * left_value
		right_size += right_value * right_value
	}
	if left_size == 0 || right_size == 0 {
		return -1
	}
	return dot / math.Sqrt(left_size*right_size)
}

func Qdrant_vector_center(vector_list []*[]float32) {
	value_list := [][]float32{}
	for _, vector := range vector_list {
		if len(*vector) > 0 {
			value_list = append(value_list, *vector)
		}
	}
	mean := Qdrant_vector_mean(value_list)
	for _, vector := range value_list {
		for index := range mean {
			vector[index] -= mean[index]
		}
	}
}

func (config Qdrant_config) Graph_vector_map(vector_name string) (map[string][][]float32, error) {
	vector_map := map[string][][]float32{}
	var offset any
	for {
		body := map[string]any{"limit": qdrant_graph_scroll_size, "with_payload": []string{"title"}, "with_vector": true}
		if vector_name != "" {
			body["with_vector"] = []string{vector_name}
		}
		if offset != nil {
			body["offset"] = offset
		}
		response := struct {
			Result struct {
				Points []struct {
					Payload struct {
						Title string `json:"title"`
					} `json:"payload"`
					Vector any `json:"vector"`
				} `json:"points"`
				Next_page_offset any `json:"next_page_offset"`
			} `json:"result"`
		}{}
		if err := config.Request(http.MethodPost, "/points/scroll", body, &response, qdrant_index_timeout); err != nil {
			return nil, err
		}
		for _, point := range response.Result.Points {
			raw := point.Vector
			if named, ok := raw.(map[string]any); ok {
				raw = named[vector_name]
			}
			value_list, ok := raw.([]any)
			if !ok {
				continue
			}
			vector := make([]float32, len(value_list))
			for index, value := range value_list {
				number, _ := value.(float64)
				vector[index] = float32(number)
			}
			vector_map[point.Payload.Title] = append(vector_map[point.Payload.Title], vector)
		}
		offset = response.Result.Next_page_offset
		if offset == nil {
			return vector_map, nil
		}
	}
}

func Qdrant_graph_document_map(db *sql.DB) (map[string]*Qdrant_graph_document, bool) {
	config, enabled := Qdrant_config_load(db)
	if !enabled || !Qdrant_ready(config) {
		return nil, false
	}

	qdrant_graph_lock.Lock()
	defer qdrant_graph_lock.Unlock()
	if qdrant_graph_key == Qdrant_ready_key(config) && time.Since(qdrant_graph_time) < qdrant_graph_cache_time {
		return qdrant_graph_map, true
	}

	text_map, err := config.Graph_vector_map("dense")
	if err != nil {
		return nil, false
	}
	image_map, err := config.Image_config().Graph_vector_map("")
	if err != nil {
		image_map = map[string][][]float32{}
	}

	document_map := map[string]*Qdrant_graph_document{}
	category_rows := Query_DB(db, "select link, title from back where type in ('cat', 'cat_manual') order by title")
	defer category_rows.Close()
	for category_rows.Next() {
		title, category := "", ""
		if err := category_rows.Scan(&title, &category); err != nil {
			return nil, false
		}
		if strings.HasPrefix(title, "category:") || strings.HasPrefix(title, "file:") || len(text_map[title]) == 0 {
			continue
		}
		if document_map[title] == nil {
			document_map[title] = &Qdrant_graph_document{Title: title, Text_vector: Qdrant_vector_mean(text_map[title])}
		}
		document_map[title].Category_list = append(document_map[title].Category_list, strings.TrimPrefix(category, "category:"))
	}

	data_rows := Query_DB(db, "select title, coalesce(data, '') from data where title not like 'file:%'")
	defer data_rows.Close()
	for data_rows.Next() {
		title, data := "", ""
		if err := data_rows.Scan(&title, &data); err != nil {
			return nil, false
		}
		document := document_map[title]
		if document == nil {
			continue
		}
		vector_list := [][]float32{}
		for _, image_title := range Document_image_title_list(data) {
			if len(image_map[image_title]) == 0 {
				continue
			}
			if document.Image == "" {
				document.Image = image_title
			}
			vector_list = append(vector_list, image_map[image_title]...)
		}
		document.Image_vector = Qdrant_vector_mean(vector_list)
	}

	text_list := []*[]float32{}
	image_list := []*[]float32{}
	for _, document := range document_map {
		text_list = append(text_list, &document.Text_vector)
		image_list = append(image_list, &document.Image_vector)
	}
	Qdrant_vector_center(text_list)
	Qdrant_vector_center(image_list)

	qdrant_graph_map = document_map
	qdrant_graph_key = Qdrant_ready_key(config)
	qdrant_graph_time = time.Now()
	return qdrant_graph_map, true
}
