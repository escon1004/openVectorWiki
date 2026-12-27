package test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"opennamu/route"
	"opennamu/route/tool"
)

const mcp_oauth_test_base = "https://wiki.test"
const mcp_oauth_test_redirect = "https://claude.ai/api/mcp/auth_callback"
const mcp_oauth_test_verifier = "0123456789abcdefghijklmnopqrstuvwxyz0123456789"

func Mcp_oauth_test_register(t *testing.T, name string, redirect_uris ...string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"client_name": name, "redirect_uris": redirect_uris, "token_endpoint_auth_method": "none"})
	result, error_name := route.Api_mcp_oauth_register(body)
	if error_name != "" {
		t.Fatalf("register = %s", error_name)
	}
	return result["client_id"].(string)
}

func Mcp_oauth_test_query(client_id string, redirect_uri string) url.Values {
	sum := sha256.Sum256([]byte(mcp_oauth_test_verifier))
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {client_id},
		"redirect_uri":          {redirect_uri},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"state":                 {"state value"},
		"resource":              {mcp_oauth_test_base + tool.Mcp_path},
	}
}

func Mcp_oauth_test_code(t *testing.T, user_id string, query url.Values, now time.Time) url.Values {
	t.Helper()
	request, error_name, valid := route.Mcp_oauth_request_parse(mcp_oauth_test_base, query)
	if !valid || error_name != "" {
		t.Fatalf("authorize request = %s, %v", error_name, valid)
	}
	return url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {route.Mcp_oauth_code_add(user_id, request, now)},
		"client_id":     {query.Get("client_id")},
		"redirect_uri":  {query.Get("redirect_uri")},
		"code_verifier": {mcp_oauth_test_verifier},
	}
}

func Test_mcp_oauth_request(t *testing.T) {
	for _, redirect_uri := range []string{"http://evil.test/callback", "javascript:alert(1)", "https://user@evil.test/", "https://a.test/#b", ""} {
		body, _ := json.Marshal(map[string]any{"client_name": "x", "redirect_uris": []string{redirect_uri}})
		if _, error_name := route.Api_mcp_oauth_register(body); error_name != "invalid_redirect_uri" {
			t.Errorf("%q was registered", redirect_uri)
		}
	}

	client_id := Mcp_oauth_test_register(t, "Claude Code", "http://localhost/callback", mcp_oauth_test_redirect)
	for redirect_uri, want := range map[string]bool{
		"http://localhost:3118/callback":     true,
		mcp_oauth_test_redirect:              true,
		"http://127.0.0.1:3118/callback":     false,
		"http://localhost:3118/other":        false,
		"https://claude.ai:444/api/mcp/auth": false,
		"https://evil.test/callback":         false,
	} {
		if _, _, valid := route.Mcp_oauth_request_parse(mcp_oauth_test_base, Mcp_oauth_test_query(client_id, redirect_uri)); valid != want {
			t.Errorf("redirect %q = %v", redirect_uri, valid)
		}
	}
	for name, value := range map[string]string{"response_type": "token", "code_challenge_method": "plain", "code_challenge": "", "resource": "https://other.test/api/mcp"} {
		query := Mcp_oauth_test_query(client_id, mcp_oauth_test_redirect)
		query.Set(name, value)
		if _, error_name, valid := route.Mcp_oauth_request_parse(mcp_oauth_test_base, query); !valid || error_name == "" {
			t.Errorf("%s=%q was accepted", name, value)
		}
	}
}

func Test_mcp_oauth_token(t *testing.T) {
	db := Setup_bot_key_db(t)
	defer tool.DB_close(db)
	now := time.Now()
	client_id := Mcp_oauth_test_register(t, "Claude", mcp_oauth_test_redirect)
	query := Mcp_oauth_test_query(client_id, mcp_oauth_test_redirect)

	for name, value := range map[string]string{
		"code_verifier": "wrong",
		"redirect_uri":  "https://claude.ai/other",
		"client_id":     Mcp_oauth_test_register(t, "Other", mcp_oauth_test_redirect),
	} {
		values := Mcp_oauth_test_code(t, "bot_owner", query, now)
		values.Set(name, value)
		if _, error_name := route.Api_mcp_oauth_token(mcp_oauth_test_base, values, now); error_name != "invalid_grant" {
			t.Errorf("wrong %s = %q", name, error_name)
		}
	}
	values := Mcp_oauth_test_code(t, "bot_owner", query, now)
	if _, error_name := route.Api_mcp_oauth_token(mcp_oauth_test_base, values, now.Add(6*time.Minute)); error_name != "invalid_grant" {
		t.Errorf("expired code = %q", error_name)
	}

	values = Mcp_oauth_test_code(t, "bot_owner", query, now)
	first, error_name := route.Api_mcp_oauth_token(mcp_oauth_test_base, values, now)
	if error_name != "" {
		t.Fatalf("token = %s", error_name)
	}
	if _, error_name := route.Api_mcp_oauth_token(mcp_oauth_test_base, values, now); error_name != "invalid_grant" {
		t.Errorf("reused code = %q", error_name)
	}
	access := first["access_token"].(string)
	if user_id, read_only, valid := tool.Mcp_oauth_verify(db, access, now); !valid || read_only || user_id != "bot_owner" {
		t.Fatalf("verify = %q, %v, %v", user_id, read_only, valid)
	}
	if _, _, valid := tool.Mcp_oauth_verify(db, access, now.Add(tool.Mcp_oauth_access_time)); valid {
		t.Error("an expired token was accepted")
	}
	if _, _, valid := tool.Bot_key_verify(db, "onb"+strings.TrimPrefix(access, "ona")); valid {
		t.Error("an access token worked as a bot key")
	}

	gin.SetMode(gin.ReleaseMode)
	router := Bot_key_router(t)
	router.POST(tool.Mcp_path, func(c *gin.Context) { c.String(http.StatusOK, c.GetString(tool.Bot_identity_context_key)) })
	for path, want := range map[string]string{tool.Mcp_path: "bot_owner", "/api/echo": ""} {
		request := httptest.NewRequest(http.MethodPost, path, nil)
		request.Header.Set("Authorization", "Bearer "+access)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if strings.Contains(recorder.Body.String(), "bot_owner") != (want != "") {
			t.Errorf("%s = %s", path, recorder.Body.String())
		}
	}

	refresh := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {first["refresh_token"].(string)}, "client_id": {client_id}}
	second, error_name := route.Api_mcp_oauth_token(mcp_oauth_test_base, refresh, now)
	if error_name != "" {
		t.Fatalf("refresh = %s", error_name)
	}
	if _, _, valid := tool.Mcp_oauth_verify(db, access, now); valid {
		t.Error("the replaced access token was accepted")
	}
	if _, _, valid := tool.Mcp_oauth_verify(db, second["access_token"].(string), now); !valid {
		t.Error("the new access token was rejected")
	}
	if list := route.Api_bot_key_list(Identifier_config("bot_owner")); len(list.Data) != 1 {
		t.Errorf("connection list = %+v", list)
	}
	if _, error_name := route.Api_mcp_oauth_token(mcp_oauth_test_base, refresh, now); error_name != "invalid_grant" {
		t.Errorf("reused refresh token = %q", error_name)
	}
	if _, _, valid := tool.Mcp_oauth_verify(db, second["access_token"].(string), now); valid {
		t.Error("a reused refresh token did not end the connection")
	}

	for index := 0; index < 12; index++ {
		if _, _, valid := tool.Mcp_oauth_make(db, "bot_owner", client_id, "Claude", now.Add(time.Duration(index)*time.Second)); !valid {
			t.Fatal("a connection was refused")
		}
	}
	if count := len(tool.Get_bot_key_list(db, "bot_owner")); count != 10 {
		t.Errorf("connections = %d", count)
	}
	if _, response := tool.Bot_key_make(db, "bot_owner", "bot", false); response != "ok" {
		t.Errorf("bot key next to connections = %s", response)
	}
	if _, _, valid := tool.Mcp_oauth_make(db, "nobody", client_id, "Claude", now); valid {
		t.Error("an unknown account was connected")
	}
}
