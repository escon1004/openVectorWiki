package test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"opennamu/route"
	"opennamu/route/tool"
)

type Addon_call struct {
	Path string
	Body map[string]any
}

func Addon_fake_runner(t *testing.T) *[]Addon_call {
	t.Helper()

	lock := sync.Mutex{}
	call_list := []Addon_call{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get(tool.Addon_key_header) != "runner_test_key" {
			writer.WriteHeader(http.StatusForbidden)
			return
		}
		if request.URL.Path == "/list" {
			_, _ = writer.Write([]byte(`{"addons":[{"name":"steam","title":"<b>Steam","url":"https://example.com/steam","commit":"1234567","status":"running","menu":"Steam","vector":true,"shared":true,"fields":[{"key":"GOAL","label":"Goal","type":"number","value":"10"},{"key":"COLLECT","label":"Collect","type":"checkbox","value":"0"}]}],"installs":[{"url":"https://example.com/broken.git","status":"failed","error":"git"}]}`))
			return
		}
		data, _ := io.ReadAll(request.Body)
		call := Addon_call{Path: request.URL.Path}
		_ = json.Unmarshal(data, &call.Body)
		lock.Lock()
		call_list = append(call_list, call)
		lock.Unlock()
		_, _ = writer.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv("NAMU_ADDON_URL", server.URL)
	t.Setenv("NAMU_ADDON_KEY", "runner_test_key")
	return &call_list
}

func Test_addon_owner_only(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	call_list := Addon_fake_runner(t)

	config := tool.Config{IP: "regular_ip"}
	if _, api_err := route.Api_setting_addon(config); api_err == nil || api_err.Status != tool.Api_status_require_auth {
		t.Fatalf("list error = %v", api_err)
	}
	for name, api_err := range map[string]*tool.Api_error{
		"install": route.Api_setting_addon_install(config, "https://example.com/steam"),
		"dismiss": route.Api_setting_addon_dismiss(config, "https://example.com/steam"),
		"action":  route.Api_setting_addon_action(config, "steam", "delete", nil),
	} {
		if api_err == nil || api_err.Status != tool.Api_status_require_auth {
			t.Fatalf("%s error = %v", name, api_err)
		}
	}
	if len(*call_list) != 0 {
		t.Fatalf("runner calls = %v", *call_list)
	}
}

func Test_addon_action(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	call_list := Addon_fake_runner(t)

	config := tool.Config{IP: "admin_ip", Session: &emptySession{}}
	if api_err := route.Api_setting_addon_install(config, " https://example.com/steam "); api_err != nil {
		t.Fatal(api_err)
	}
	if api_err := route.Api_setting_addon_action(config, "steam", "setting", map[string]string{"addon_menu": "Games", "shared": "on", "field_GOAL": "20", "other": "x"}); api_err != nil {
		t.Fatal(api_err)
	}
	for _, addon_url := range []string{"", "no url", "https://user:pass@example.com/steam"} {
		if api_err := route.Api_setting_addon_install(config, addon_url); api_err == nil {
			t.Fatalf("install accepted %q", addon_url)
		}
	}
	if api_err := route.Api_setting_addon_action(config, "../steam", "restart", nil); api_err == nil {
		t.Fatal("bad name accepted")
	}
	if api_err := route.Api_setting_addon_action(config, "steam", "other", nil); api_err == nil {
		t.Fatal("bad action accepted")
	}

	if len(*call_list) != 2 || (*call_list)[0].Path != "/install" || (*call_list)[0].Body["url"] != "https://example.com/steam" {
		t.Fatalf("calls = %v", *call_list)
	}
	body := (*call_list)[1].Body
	values, _ := body["values"].(map[string]any)
	if (*call_list)[1].Path != "/addon/steam/setting" || body["menu"] != "Games" || body["shared"] != true || len(values) != 1 || values["GOAL"] != "20" {
		t.Fatalf("setting call = %v", (*call_list)[1])
	}
}

func Test_addon_page_and_menu(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	Addon_fake_runner(t)

	config := tool.Config{IP: "admin_ip", Session: &emptySession{}}
	page := route.View_setting_addon(config)
	for _, text := range []string{"&lt;b&gt;Steam", `action="/setting/addon/steam/update"`, `href="/setting/addon/steam"`, "https://example.com/broken.git", `data-status="failed"`} {
		if !strings.Contains(page, text) {
			t.Fatalf("list page has no %q", text)
		}
	}
	page = route.View_setting_addon_edit(config, "steam")
	for _, text := range []string{`name="field_GOAL" value="10"`, `name="field_COLLECT"`, `name="shared" checked`} {
		if !strings.Contains(page, text) {
			t.Fatalf("setting page has no %q", text)
		}
	}
	if menu := tool.Addon_menu(); len(menu) != 1 || menu[0][0] != "Steam" || menu[0][1] != "/addon/steam" {
		t.Fatalf("menu = %v", menu)
	}
	page = route.View_addon(config, "steam")
	for _, text := range []string{`id="search_form"`, `class="opennamu_addon_frame" title="&lt;b&gt;Steam"`, `"/addon/steam/"`, `addon_search`} {
		if !strings.Contains(page, text) {
			t.Fatalf("addon page has no %q", text)
		}
	}
	if page = route.View_addon(config, "other"); page != "" {
		t.Fatal("unknown addon has a page")
	}

	t.Setenv("NAMU_ADDON_URL", "")
	if menu := tool.Addon_menu(); menu != nil {
		t.Fatalf("menu without runner = %v", menu)
	}
	if _, api_err := route.Api_setting_addon(config); api_err == nil || api_err.Code != "addon runner" {
		t.Fatalf("error without runner = %v", api_err)
	}
}

func Test_addon_proxy(t *testing.T) {
	received := http.Header{}
	received_path := ""
	runner := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		received = request.Header.Clone()
		received_path = request.URL.RequestURI()
		writer.Header().Set("Set-Cookie", "session=stolen")
		writer.Header().Set("Content-Security-Policy", "default-src *")
		writer.WriteHeader(http.StatusTeapot)
		_, _ = writer.Write([]byte("addon page"))
	}))
	defer runner.Close()
	t.Setenv("NAMU_ADDON_URL", runner.URL)
	t.Setenv("NAMU_ADDON_KEY", "runner_test_key")

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Any(tool.Addon_path+":name/*path", route.Addon_proxy)
	server := httptest.NewServer(router)
	defer server.Close()

	request, err := http.NewRequest(http.MethodGet, server.URL+"/addon/steam/api/game?title=%EA%B0%80%2F", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Cookie", "opennamu=secret")
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("X-Forwarded-For", "192.0.2.1")
	request.Header.Set(tool.Addon_key_header, "visitor")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)

	if response.StatusCode != http.StatusTeapot || string(body) != "addon page" || received_path != "/run/steam/api/game?title=%EA%B0%80%2F" {
		t.Fatalf("response = %d %q, path = %q", response.StatusCode, body, received_path)
	}
	for _, name := range []string{"Cookie", "Authorization", "X-Forwarded-For"} {
		if received.Get(name) != "" {
			t.Fatalf("runner received %s", name)
		}
	}
	if received.Get(tool.Addon_key_header) != "runner_test_key" {
		t.Fatal("runner key is wrong")
	}
	if response.Header.Get("Set-Cookie") != "" {
		t.Fatal("addon set a wiki cookie")
	}
	policy := response.Header.Values("Content-Security-Policy")
	if len(policy) != 1 || !strings.HasPrefix(policy[0], "sandbox ") || strings.Contains(policy[0], "allow-same-origin") {
		t.Fatalf("policy = %v", policy)
	}

	request, _ = http.NewRequest(http.MethodGet, server.URL+"/addon/steam/", nil)
	request.Header.Set("Sec-Fetch-Dest", "document")
	page_response, err := http.DefaultTransport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	defer page_response.Body.Close()
	if page_response.StatusCode != http.StatusFound || page_response.Header.Get("Location") != "/addon/steam" {
		t.Fatalf("direct page = %d %q", page_response.StatusCode, page_response.Header.Get("Location"))
	}

	bad_response, err := http.Get(server.URL + "/addon/Bad%2Ename/")
	if err != nil {
		t.Fatal(err)
	}
	defer bad_response.Body.Close()
	if bad_response.StatusCode != http.StatusNotFound {
		t.Fatalf("bad name status = %d", bad_response.StatusCode)
	}
}
