package route

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"slices"
	"strings"
	"sync"

	"opennamu/route/tool"
)

const (
	search_graph_cache_size      = 200
	search_graph_word_count      = 5
	search_graph_document_count  = 48
	search_graph_word_document   = 12
	search_graph_center_document = 16
	search_graph_width           = 1360.0
	search_graph_height          = 860.0
	search_graph_tall_width      = 470.0
)

var search_graph_cache_lock sync.Mutex
var search_graph_cache = map[string]Search_graph{}

type Search_graph_node struct {
	Kind   string
	Name   string
	Url    string
	Image  string
	Color  int
	Center bool
	Radius float64
	X      float64
	Y      float64
}

type Search_graph_edge struct {
	From   int
	To     int
	Weight float64
}

type Search_graph struct {
	Left      float64
	Top       float64
	Width     float64
	Height    float64
	Node_list []Search_graph_node
	Edge_list []Search_graph_edge
}

func Search_graph_category_map(document_list []*tool.Qdrant_graph_document, hidden_list []string) (map[string]string, []string) {
	count_map := map[string]int{}
	for _, document := range document_list {
		for _, category := range document.Category_list {
			if !slices.Contains(hidden_list, category) {
				count_map[category]++
			}
		}
	}

	option_map := map[string][]string{}
	for _, document := range document_list {
		for _, category := range document.Category_list {
			if count := count_map[category]; count > 1 && count < len(document_list) {
				option_map[document.Title] = append(option_map[document.Title], category)
			}
		}
	}
	order_list := slices.Clone(document_list)
	slices.SortStableFunc(order_list, func(left *tool.Qdrant_graph_document, right *tool.Qdrant_graph_document) int {
		return cmp.Compare(len(option_map[left.Title]), len(option_map[right.Title]))
	})

	category_map := map[string]string{}
	used_map := map[string]int{}
	for _, document := range order_list {
		best := ""
		for _, category := range option_map[document.Title] {
			if best == "" || used_map[category] < used_map[best] || (used_map[category] == used_map[best] && count_map[category] < count_map[best]) {
				best = category
			}
		}
		category_map[document.Title] = best
		used_map[best]++
	}

	category_list := []string{}
	for category := range used_map {
		if category != "" {
			category_list = append(category_list, category)
		}
	}
	slices.Sort(category_list)
	return category_map, category_list
}

func Search_graph_layout_cached(graph Search_graph, width float64, height float64) Search_graph {
	key := fmt.Sprintf("%#v %v %v %v", graph.Node_list, graph.Edge_list, width, height)

	search_graph_cache_lock.Lock()
	defer search_graph_cache_lock.Unlock()
	if result, exists := search_graph_cache[key]; exists {
		return result
	}
	result := Search_graph_layout(graph, width, height)
	if len(search_graph_cache) >= search_graph_cache_size {
		clear(search_graph_cache)
	}
	search_graph_cache[key] = result
	return result
}

func Search_graph_layout(graph Search_graph, width float64, height float64) Search_graph {
	node_list := slices.Clone(graph.Node_list)
	edge_list := graph.Edge_list
	count := len(node_list)
	best_cross := -1
	best_x := make([]float64, count)
	best_y := make([]float64, count)
	for seed := int64(1); seed <= 4; seed++ {
		random := rand.New(rand.NewSource(seed))
		x := make([]float64, count)
		y := make([]float64, count)
		for index := range x {
			x[index] = (random.Float64() - 0.5) * width * 0.7
			y[index] = (random.Float64() - 0.5) * height * 0.7
		}
		move_x := make([]float64, count)
		move_y := make([]float64, count)
		const step_count = 700
		for step := 0; step < step_count; step++ {
			for index := range x {
				move_x[index] = -x[index] * 0.008
				move_y[index] = -y[index] * 0.03
			}
			for left := 0; left < count; left++ {
				for right := left + 1; right < count; right++ {
					gap_x, gap_y := x[left]-x[right], y[left]-y[right]
					distance := math.Hypot(gap_x, gap_y) + 0.01
					if distance < 420 {
						force := min(260000/(distance*distance), 60) * 0.35 / distance
						move_x[left] += gap_x * force
						move_y[left] += gap_y * force
						move_x[right] -= gap_x * force
						move_y[right] -= gap_y * force
					}
				}
			}
			for _, edge := range edge_list {
				gap_x, gap_y := x[edge.From]-x[edge.To], y[edge.From]-y[edge.To]
				distance := math.Hypot(gap_x, gap_y) + 0.01
				force := (distance - 175 + 60*edge.Weight) * (0.1 + 0.6*edge.Weight) / distance
				move_x[edge.From] -= gap_x * force
				move_y[edge.From] -= gap_y * force
				move_x[edge.To] += gap_x * force
				move_y[edge.To] += gap_y * force
			}
			limit := 14*(1-float64(step)/step_count) + 0.4
			for index := range x {
				size := math.Hypot(move_x[index], move_y[index]) + 0.01
				scale := min(size, limit) / size
				x[index] = min(max(x[index]+move_x[index]*scale, -width/2+60), width/2-60)
				y[index] = min(max(y[index]+move_y[index]*scale, -height/2+48), height/2-62)
				if node_list[index].Center {
					x[index], y[index] = 0, 0
				}
			}
			if step < step_count/2 {
				continue
			}
			for left := 0; left < count; left++ {
				for right := left + 1; right < count; right++ {
					extra := max(node_list[left].Radius+node_list[right].Radius-52, 0)
					gap_x, gap_y := x[left]-x[right], y[left]-y[right]
					over_x, over_y := 116+extra-math.Abs(gap_x), 96+extra-math.Abs(gap_y)
					if over_x <= 0 || over_y <= 0 {
						continue
					}
					if over_x < over_y {
						shift := math.Copysign(over_x*0.3, gap_x)
						x[left] += shift
						x[right] -= shift
					} else {
						shift := math.Copysign(over_y*0.3, gap_y)
						y[left] += shift
						y[right] -= shift
					}
				}
			}
		}

		side := func(from int, to int, point int) bool {
			return (x[to]-x[from])*(y[point]-y[from])-(y[to]-y[from])*(x[point]-x[from]) > 0
		}
		cross := 0
		for left, first := range edge_list {
			for _, second := range edge_list[:left] {
				if first.From == second.From || first.From == second.To || first.To == second.From || first.To == second.To {
					continue
				}
				if side(first.From, first.To, second.From) != side(first.From, first.To, second.To) && side(second.From, second.To, first.From) != side(second.From, second.To, first.To) {
					cross++
				}
			}
		}
		if best_cross < 0 || cross < best_cross {
			best_cross = cross
			copy(best_x, x)
			copy(best_y, y)
		}
	}
	for index := range node_list {
		node_list[index].X = min(max(best_x[index], -width/2+60), width/2-60) + width/2
		node_list[index].Y = min(max(best_y[index], -height/2+48), height/2-62) + height/2
	}

	graph.Node_list = node_list
	graph.Left, graph.Top = width, height
	right, bottom := 0.0, 0.0
	for _, node := range node_list {
		graph.Left = min(graph.Left, node.X-node.Radius-50)
		graph.Top = min(graph.Top, node.Y-node.Radius-20)
		right = max(right, node.X+node.Radius+50)
		bottom = max(bottom, node.Y+node.Radius+40)
	}
	graph.Width = max(right-graph.Left, 1)
	graph.Height = max(bottom-graph.Top, 1)
	return graph
}

func Api_search_graph(config tool.Config, word_list []string, center string, by_image bool) (Search_graph, bool) {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	graph := Search_graph{}
	document_map, ok := tool.Qdrant_graph_document_map(db)
	if !ok {
		return graph, false
	}
	auth_info := tool.Get_auth_info(db, config.IP)
	image_view := tool.Check_permission_with_auth("image_view", auth_info)
	if by_image && !image_view {
		return graph, false
	}
	usable := func(title string) *tool.Qdrant_graph_document {
		document := document_map[title]
		if document == nil || (by_image && document.Image_vector == nil) || !tool.Check_acl_with_auth(db, title, "", "render", config.IP, auth_info) {
			return nil
		}
		return document
	}

	title_list := []string{}
	for title, document := range document_map {
		title_list = append(title_list, title, document.Image)
	}
	tool.DB_view_acl_preload(db, title_list)

	hidden_list := []string{}
	for _, name := range strings.Split(tool.Get_setting_value_exact(db, "graph_category_hide", "", ""), ",") {
		hidden_list = append(hidden_list, strings.TrimSpace(name))
	}

	document_list := []*tool.Qdrant_graph_document{}
	index_map := map[string]int{}
	radius_map := map[string]float64{}
	word_link_list := []map[string]float64{}
	add := func(document *tool.Qdrant_graph_document) {
		if _, exists := index_map[document.Title]; !exists {
			index_map[document.Title] = len(document_list)
			document_list = append(document_list, document)
			radius_map[document.Title] = 25
		}
	}
	for _, word := range word_list {
		title_list, _, image_list := Search_all(config, db, word)
		if by_image {
			title_list = []string{}
			for _, item := range image_list {
				for _, title := range item.Document_list {
					if !slices.Contains(title_list, title) {
						title_list = append(title_list, title)
					}
				}
			}
		}
		link_map := map[string]float64{}
		for _, title := range title_list {
			if len(link_map) >= search_graph_word_document {
				break
			}
			if document := usable(title); document != nil {
				weight := 1 - float64(len(link_map))/search_graph_word_document
				link_map[title] = weight
				add(document)
				radius_map[title] = max(radius_map[title], 24+22*weight)
			}
		}
		word_link_list = append(word_link_list, link_map)
	}

	center_category, by_category := strings.CutPrefix(center, "category:")
	center_link_map := map[string]float64{}
	if center != "" {
		similarity_map := map[string]float64{}
		center_document := usable(center)
		if center_document != nil {
			add(center_document)
			radius_map[center] = 46
		}
		for title, document := range document_map {
			if by_category && slices.Contains(document.Category_list, center_category) {
				similarity_map[title] = 0
			} else if center_document != nil && title != center {
				similarity_map[title] = tool.Qdrant_vector_similarity(center_document.Text_vector, document.Text_vector)
				if by_image {
					similarity_map[title] = tool.Qdrant_vector_similarity(center_document.Image_vector, document.Image_vector)
				}
			}
		}
		near_list := slices.SortedFunc(maps.Keys(similarity_map), func(left string, right string) int {
			return cmp.Or(cmp.Compare(similarity_map[right], similarity_map[left]), cmp.Compare(left, right))
		})
		for _, title := range near_list {
			if len(center_link_map) >= search_graph_center_document {
				break
			}
			if document := usable(title); document != nil {
				weight := 0.5
				if !by_category {
					weight = 1 - float64(len(center_link_map))/search_graph_center_document
				}
				center_link_map[title] = weight
				add(document)
				radius_map[title] = 24 + 14*weight
			}
		}
	}

	if len(word_list) == 0 && center == "" {
		all_list := []*tool.Qdrant_graph_document{}
		for _, document := range document_map {
			all_list = append(all_list, document)
		}
		slices.SortFunc(all_list, func(left *tool.Qdrant_graph_document, right *tool.Qdrant_graph_document) int {
			return cmp.Compare(left.Title, right.Title)
		})
		category_map, category_list := Search_graph_category_map(all_list, hidden_list)
		if len(category_list) == 0 {
			category_list = []string{""}
		}
		checked_map := map[string]bool{}
		for added := true; added && len(document_list) < search_graph_document_count; {
			added = false
			for _, category := range category_list {
				for _, document := range all_list {
					if checked_map[document.Title] || category_map[document.Title] != category || len(document_list) >= search_graph_document_count {
						continue
					}
					checked_map[document.Title] = true
					if usable(document.Title) != nil {
						add(document)
						added = true
						break
					}
				}
			}
		}
	}

	category_map, category_list := Search_graph_category_map(document_list, hidden_list)
	for _, document := range document_list {
		image_url := ""
		if image_view && document.Image != "" && tool.Check_acl_with_auth(db, document.Image, "", "render", config.IP, auth_info) {
			image_url = Search_image_url(db, document.Image)
		}
		graph.Node_list = append(graph.Node_list, Search_graph_node{
			Kind:   "document",
			Name:   document.Title,
			Url:    "/w/" + tool.Url_parser(document.Title),
			Image:  image_url,
			Color:  slices.Index(category_list, category_map[document.Title]),
			Center: document.Title == center,
			Radius: radius_map[document.Title],
		})
	}
	for index, category := range category_list {
		position := len(graph.Node_list)
		graph.Node_list = append(graph.Node_list, Search_graph_node{Kind: "category", Name: category, Url: "/w/" + tool.Url_parser("category:"+category), Color: index, Radius: 28})
		for document_index, document := range document_list {
			if category_map[document.Title] == category {
				graph.Edge_list = append(graph.Edge_list, Search_graph_edge{From: position, To: document_index, Weight: 0.5})
			}
		}
	}
	for index, word := range word_list {
		position := len(graph.Node_list)
		graph.Node_list = append(graph.Node_list, Search_graph_node{Kind: "word", Name: word, Url: "/search/" + tool.Url_parser(word), Radius: 40})
		for title, weight := range word_link_list[index] {
			graph.Edge_list = append(graph.Edge_list, Search_graph_edge{From: position, To: index_map[title], Weight: 0.4 + 0.6*weight})
		}
	}

	pair_map := map[[2]int]bool{}
	center_position := 0
	if by_category && len(center_link_map) > 0 {
		center_position = len(graph.Node_list)
		graph.Node_list = append(graph.Node_list, Search_graph_node{Kind: "category", Name: center_category, Url: "/w/" + tool.Url_parser(center), Color: len(category_list), Center: true, Radius: 40})
	}
	for title, weight := range center_link_map {
		pair_map[[2]int{center_position, index_map[title]}] = true
		graph.Edge_list = append(graph.Edge_list, Search_graph_edge{From: center_position, To: index_map[title], Weight: 0.4 + 0.6*weight})
	}
	for left, document := range document_list {
		best := -1
		best_similarity := 0.0
		for right, other := range document_list {
			if left == right {
				continue
			}
			similarity := tool.Qdrant_vector_similarity(document.Text_vector, other.Text_vector)
			if by_image {
				similarity = tool.Qdrant_vector_similarity(document.Image_vector, other.Image_vector)
			}
			if similarity > best_similarity {
				best = right
				best_similarity = similarity
			}
		}
		pair := [2]int{min(left, best), max(left, best)}
		if best >= 0 && !pair_map[pair] {
			pair_map[pair] = true
			graph.Edge_list = append(graph.Edge_list, Search_graph_edge{From: pair[0], To: pair[1], Weight: math.Round(min(best_similarity, 1)*600) / 1000})
		}
	}
	slices.SortFunc(graph.Edge_list, func(left Search_graph_edge, right Search_graph_edge) int {
		return cmp.Or(cmp.Compare(left.From, right.From), cmp.Compare(left.To, right.To))
	})
	return graph, true
}
