package test

import (
	"fmt"
	"math"
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_search_graph_category(t *testing.T) {
	document_list := []*tool.Qdrant_graph_document{
		{Title: "가", Category_list: []string{"게임", "RPG", "스팀"}},
		{Title: "나", Category_list: []string{"게임", "RPG"}},
		{Title: "다", Category_list: []string{"게임", "퍼즐", "스팀"}},
		{Title: "라", Category_list: []string{"게임", "퍼즐"}},
		{Title: "마", Category_list: []string{"게임", "외톨이"}},
	}
	category_map, category_list := route.Search_graph_category_map(document_list, []string{"스팀"})
	if fmt.Sprint(category_list) != "[RPG 퍼즐]" {
		t.Fatalf("categories = %v", category_list)
	}
	if category_map["가"] != "RPG" || category_map["다"] != "퍼즐" || category_map["마"] != "" {
		t.Fatalf("category map = %v", category_map)
	}
}

func Test_search_graph_layout(t *testing.T) {
	graph := route.Search_graph{}
	for index := 0; index < 30; index++ {
		graph.Node_list = append(graph.Node_list, route.Search_graph_node{Radius: 25})
		if index > 0 {
			graph.Edge_list = append(graph.Edge_list, route.Search_graph_edge{From: index % 3, To: index, Weight: 0.5})
		}
	}
	result := route.Search_graph_layout(graph, 1360, 860)
	for left, first := range result.Node_list {
		if first.X < 0 || first.X > 1360 || first.Y < 0 || first.Y > 860 {
			t.Fatalf("node %d is outside: %v", left, first)
		}
		for right, second := range result.Node_list[:left] {
			if math.Hypot(first.X-second.X, first.Y-second.Y) < 50 {
				t.Fatalf("nodes %d and %d overlap", left, right)
			}
		}
	}
	if graph.Node_list[0].X != 0 {
		t.Fatal("layout changes its input")
	}
}
