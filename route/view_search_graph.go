package route

import (
	"database/sql"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"opennamu/route/tool"
)

func Search_graph_url(word_list []string, center string, by_image bool, view string) string {
	query := url.Values{"node": word_list}
	if center != "" {
		query.Set("center", center)
	}
	if by_image {
		query.Set("by", "image")
	}
	if view != "" {
		query.Set("view", view)
	}
	if query.Encode() == "" {
		return "/search_graph"
	}
	return "/search_graph?" + query.Encode()
}

func Search_graph_name(name string) string {
	width := 0
	for index, letter := range []rune(name) {
		width += 7
		if letter >= 0x1100 {
			width += 6
		}
		if width > 98 {
			return strings.TrimSpace(string([]rune(name)[:index])) + "…"
		}
	}
	return name
}

func Search_graph_svg(graph Search_graph, name string, by_image bool, view string) string {
	var out strings.Builder
	fmt.Fprintf(&out, `<svg class="opennamu_graph_%s" viewBox="%.0f %.0f %.0f %.0f" style="--graph_width:%.0fpx" role="group">`, name, graph.Left, graph.Top, graph.Width, graph.Height, graph.Width)
	for _, edge := range graph.Edge_list {
		from, to := graph.Node_list[edge.From], graph.Node_list[edge.To]
		class := "opennamu_graph_line"
		width := 1 + 4*edge.Weight
		switch {
		case from.Center || from.Kind == "word":
			class = "opennamu_graph_word"
		case from.Kind == "category":
			class = fmt.Sprintf("opennamu_graph_color_%d", from.Color%8)
			width = 2
		}
		fmt.Fprintf(&out, `<line class="%s" data-from="%d" data-to="%d" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke-width="%.1f"/>`, class, edge.From, edge.To, from.X, from.Y, to.X, to.Y, width)
	}
	for index, node := range graph.Node_list {
		node_url := node.Url
		node_name := node.Name
		if node.Kind != "document" {
			node_name = node.Kind + ":" + node_name
		}
		if !node.Center && node.Kind != "word" {
			node_url = Search_graph_url(nil, node_name, by_image, view)
		}
		fmt.Fprintf(&out, `<a href="%s" data-name="%s" data-url="%s" data-x="%.1f" data-y="%.1f" data-radius="%.1f"><title>%s</title>`, tool.HTML_escape(node_url), tool.HTML_escape(node_name), tool.HTML_escape(node.Url), node.X, node.Y, node.Radius, tool.HTML_escape(node.Name))
		label := tool.HTML_escape(Search_graph_name(node.Name))
		if node.Kind == "document" {
			color := "opennamu_graph_color_none"
			if node.Color >= 0 {
				color = fmt.Sprintf("opennamu_graph_color_%d", node.Color%8)
			}
			if node.Center {
				color = "opennamu_graph_word"
			}
			fmt.Fprintf(&out, `<circle class="opennamu_graph_ring %s" cx="%.1f" cy="%.1f" r="%.1f"/>`, color, node.X, node.Y, node.Radius+2)
			if node.Image != "" {
				fmt.Fprintf(&out, `<clipPath id="opennamu_graph_%s_%d"><circle cx="%.1f" cy="%.1f" r="%.1f"/></clipPath>`, name, index, node.X, node.Y, node.Radius)
				fmt.Fprintf(&out, `<image href="%s" x="%.1f" y="%.1f" width="%.1f" height="%.1f" preserveAspectRatio="xMidYMid slice" clip-path="url(#opennamu_graph_%s_%d)"/>`, Search_thumbnail_url(node.Image, 256), node.X-node.Radius, node.Y-node.Radius, node.Radius*2, node.Radius*2, name, index)
			}
			fmt.Fprintf(&out, `<text class="opennamu_graph_name" x="%.1f" y="%.1f">%s</text>`, node.X, node.Y+node.Radius+18, label)
		} else {
			color := "opennamu_graph_word"
			height := 46.0
			if node.Kind == "category" && !node.Center {
				color = fmt.Sprintf("opennamu_graph_color_%d", node.Color%8)
				height = 36
			}
			width := 34.0
			for _, letter := range Search_graph_name(node.Name) {
				width += 9
				if letter >= 0x1100 {
					width += 7
				}
			}
			fmt.Fprintf(&out, `<rect class="opennamu_graph_label %s" x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="%.1f"/>`, color, node.X-width/2, node.Y-height/2, width, height, height/2)
			fmt.Fprintf(&out, `<text class="opennamu_graph_label_name" x="%.1f" y="%.1f">%s</text>`, node.X, node.Y+5.5, label)
		}
		out.WriteString(`</a>`)
	}
	out.WriteString(`</svg>`)
	return out.String()
}

func Search_graph_panel_html(db *sql.DB, graph Search_graph) string {
	index := slices.IndexFunc(graph.Node_list, func(node Search_graph_node) bool { return node.Center })
	if index < 0 {
		return ""
	}
	node := graph.Node_list[index]
	data_html := `<div class="opennamu_graph_panel"><div><button type="button" aria-label="` + tool.Get_language(db, "close", true) + `">×</button>`
	if node.Image != "" {
		data_html += `<img src="` + Search_thumbnail_url(node.Image, 512) + `" alt="">`
	}
	data_html += `<strong>` + tool.HTML_escape(node.Name) + `</strong>`
	if node.Kind == "document" {
		data_html += `<p>` + Search_result_snippet(Search_data_map(db, []string{node.Name})[node.Name], "") + `</p>`
	}
	return data_html + `<a class="opennamu_search_go" href="` + tool.HTML_escape(node.Url) + `">` + tool.Get_language(db, "go_document", true) + `</a></div></div>`
}

func View_search_graph(config tool.Config, node_list []string, center string, by_image bool, view string) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if view != "wide" && view != "tall" {
		view = ""
	}
	word_list := []string{}
	for _, word := range node_list {
		word = strings.TrimSpace(word)
		if word != "" && !tool.Arr_in_str(word_list, word) && len(word_list) < search_graph_word_count {
			word_list = append(word_list, word)
		}
	}
	if len(word_list) > 0 {
		center = ""
	}
	graph, ok := Api_search_graph(config, word_list, center, by_image)

	data_html := `<div class="opennamu_search opennamu_search_type_image opennamu_graph">`
	keyword := strings.TrimPrefix(center, "category:")
	if len(word_list) > 0 {
		keyword = word_list[0]
	}
	if keyword != "" {
		data_html += Search_tab_html(db, keyword, "graph")
	}

	data_html += `<div class="opennamu_graph_tool"><form method="get" action="/search_graph">`
	for _, word := range word_list {
		data_html += `<input type="hidden" name="node" value="` + tool.HTML_escape(word) + `">`
	}
	if by_image {
		data_html += `<input type="hidden" name="by" value="image">`
	}
	if view != "" {
		data_html += `<input type="hidden" name="view" value="` + view + `">`
	}
	label := tool.Get_language(db, "graph_node", true)
	data_html += `<input type="search" name="node" maxlength="100" placeholder="` + label + `" aria-label="` + label + `"><button type="submit">` + tool.Get_language(db, "add", true) + `</button></form>`
	for index, word := range word_list {
		rest_list := append(append([]string{}, word_list[:index]...), word_list[index+1:]...)
		data_html += `<a class="opennamu_graph_chip" href="` + tool.HTML_escape(Search_graph_url(rest_list, "", by_image, view)) + `">` + tool.HTML_escape(word) + ` <span aria-label="` + tool.Get_language(db, "delete", true) + `">×</span></a>`
	}
	if center != "" {
		data_html += `<a class="opennamu_graph_chip" href="` + tool.HTML_escape(Search_graph_url(nil, "", by_image, view)) + `">` + tool.HTML_escape(keyword) + ` <span aria-label="` + tool.Get_language(db, "delete", true) + `">×</span></a>`
	}
	data_html += `<div class="opennamu_graph_option"><nav>`
	for _, item := range []struct {
		name     string
		by_image bool
	}{{"content", false}, {"image", true}} {
		current := ""
		if item.by_image == by_image {
			current = ` aria-current="page"`
		}
		data_html += `<a href="` + tool.HTML_escape(Search_graph_url(word_list, center, item.by_image, view)) + `"` + current + `>` + tool.Get_language(db, item.name, true) + `</a>`
	}
	data_html += `</nav><nav`
	if view == "" {
		data_html += ` class="opennamu_graph_auto"`
	}
	data_html += `>`
	for _, name := range []string{"wide", "tall"} {
		current := ""
		if name == view {
			current = ` aria-current="page"`
		}
		data_html += `<a href="` + tool.HTML_escape(Search_graph_url(word_list, center, by_image, name)) + `"` + current + `>` + tool.Get_language(db, "graph_"+name, true) + `</a>`
	}
	data_html += `</nav></div></div>`

	if ok && len(graph.Node_list) > len(word_list) {
		data_html += `<div class="opennamu_graph_view">` + Search_graph_panel_html(db, graph)
		if view != "tall" {
			data_html += Search_graph_svg(Search_graph_layout_cached(graph, search_graph_width, search_graph_height), "wide", by_image, view)
		}
		if view != "wide" {
			data_html += Search_graph_svg(Search_graph_layout_cached(graph, search_graph_tall_width, 240+36*float64(len(graph.Node_list))), "tall", by_image, view)
		}
		data_html += `<div class="opennamu_graph_button"><button type="button" value="1.4" aria-label="` + tool.Get_language(db, "graph_zoom_in", true) + `">+</button><button type="button" value="0.7143" aria-label="` + tool.Get_language(db, "graph_zoom_out", true) + `">−</button></div>`
		data_html += `</div><script defer src="/views/main_css/js/func/graph.js` + tool.Cache_v() + `"></script>`
	} else {
		data_html += `<p>` + tool.Get_language(db, "search_no_result", true) + `</p>`
	}
	data_html += `</div>`

	return tool.Get_template(
		db,
		config,
		tool.Get_language(db, "graph", true),
		data_html,
		[]any{0},
		[][]any{},
		map[string]string{"search": keyword, "search_type": "image"},
	)
}
