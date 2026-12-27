package tool

import (
	"hash/fnv"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const qdrant_chunk_size = 800
const qdrant_chunk_min_size = 200
const qdrant_chunk_overlap = 100
const qdrant_bm25_k1 = 1.2
const qdrant_bm25_b = 0.75
const qdrant_bm25_average_length = 600.0

var qdrant_markdown_heading = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*$`)
var qdrant_namumark_heading = regexp.MustCompile(`^(={1,6})#?\s+(.+?)\s+#?={1,6}$`)

type Qdrant_chunk struct {
	Heading string
	Text    string
}

type Qdrant_sparse_vector struct {
	Indices []uint32  `json:"indices"`
	Values  []float32 `json:"values"`
}

func Qdrant_heading_parse(line string) (int, string, bool) {
	line = strings.TrimSpace(line)
	for _, pattern := range []*regexp.Regexp{qdrant_markdown_heading, qdrant_namumark_heading} {
		if match := pattern.FindStringSubmatch(line); match != nil {
			return len(match[1]), match[2], true
		}
	}
	return 0, "", false
}

func Qdrant_chunk_list(data string) []Qdrant_chunk {
	chunk_list := []Qdrant_chunk{}
	heading_list := [6]string{}
	heading := ""
	buffer := []rune{}
	in_code := false

	flush := func() {
		text := strings.TrimSpace(string(buffer))
		if text != "" {
			chunk_list = append(chunk_list, Qdrant_chunk{Heading: heading, Text: text})
		}
		buffer = buffer[:0]
	}

	for _, line := range strings.Split(strings.ReplaceAll(data, "\r", ""), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			in_code = !in_code
		}
		if level, title, ok := Qdrant_heading_parse(line); ok && !in_code {
			if len(buffer) >= qdrant_chunk_min_size {
				flush()
			}
			heading_list[level-1] = title
			for index := level; index < len(heading_list); index++ {
				heading_list[index] = ""
			}
			if len(buffer) == 0 {
				path := []string{}
				for _, name := range heading_list {
					if name != "" {
						path = append(path, name)
					}
				}
				heading = strings.Join(path, " > ")
			}
		}

		letters := []rune(line + "\n")
		if len(buffer) > 0 && len(buffer)+len(letters) > qdrant_chunk_size {
			flush()
		}
		for len(letters) > qdrant_chunk_size {
			buffer = append(buffer, letters[:qdrant_chunk_size]...)
			flush()
			letters = letters[qdrant_chunk_size-qdrant_chunk_overlap:]
		}
		buffer = append(buffer, letters...)
	}
	flush()

	if len(chunk_list) == 0 {
		return []Qdrant_chunk{{}}
	}
	return chunk_list
}

func Qdrant_chunk_index_text(title string, chunk Qdrant_chunk) string {
	return strings.TrimSpace(title + "\n" + chunk.Heading + "\n" + chunk.Text)
}

func Qdrant_letter_cjk(letter rune) bool {
	return unicode.In(letter, unicode.Hangul, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

func Qdrant_token_list(text string, is_query bool) []string {
	token_list := []string{}
	word := []rune{}
	word_cjk := false

	flush := func() {
		if len(word) == 0 {
			return
		}
		if !word_cjk {
			token_list = append(token_list, string(word))
		} else {
			if !is_query || len(word) == 1 {
				for _, letter := range word {
					token_list = append(token_list, string(letter))
				}
			}
			for index := 0; index+1 < len(word); index++ {
				token_list = append(token_list, string(word[index:index+2]))
			}
		}
		word = word[:0]
	}

	for _, letter := range strings.ToLower(text) {
		if !unicode.IsLetter(letter) && !unicode.IsNumber(letter) && !unicode.IsMark(letter) {
			flush()
			continue
		}
		is_cjk := Qdrant_letter_cjk(letter)
		if len(word) > 0 && is_cjk != word_cjk {
			flush()
		}
		word_cjk = is_cjk
		word = append(word, letter)
	}
	flush()

	return token_list
}

func Qdrant_sparse_make(text string, is_query bool) Qdrant_sparse_vector {
	token_list := Qdrant_token_list(text, is_query)
	count_map := map[uint32]float64{}
	for _, token := range token_list {
		hash := fnv.New32a()
		_, _ = hash.Write([]byte(token))
		count_map[hash.Sum32()]++
	}

	index_list := make([]uint32, 0, len(count_map))
	for index := range count_map {
		index_list = append(index_list, index)
	}
	sort.Slice(index_list, func(left int, right int) bool { return index_list[left] < index_list[right] })

	value_list := make([]float32, 0, len(index_list))
	length_ratio := float64(len(token_list)) / qdrant_bm25_average_length
	for _, index := range index_list {
		value := 1.0
		if !is_query {
			count := count_map[index]
			value = count * (qdrant_bm25_k1 + 1) / (count + qdrant_bm25_k1*(1-qdrant_bm25_b+qdrant_bm25_b*length_ratio))
		}
		value_list = append(value_list, float32(math.Round(value*10000)/10000))
	}

	return Qdrant_sparse_vector{Indices: index_list, Values: value_list}
}
