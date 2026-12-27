package test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_oidc_login(t *testing.T) {
	db := Setup_raw_test_db(t)
	defer tool.DB_close(db)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, permission := range []string{"login_available", "register_available", "admin_default_feature"} {
		exec("insert into alist (name, acl) values ('ip', ?)", permission)
		exec("insert into alist (name, acl) values ('user', ?)", permission)
	}
	for name, value := range map[string]string{"client_id": "wiki:1", "client_secret": "secret/+", "redirect_uri": "https://wiki.example.com/login/oidc/callback", "name": "<b>Blue</b>"} {
		exec("insert into other (name, data, coverage) values (?, ?, '')", "oauth_oidc_"+name, value)
	}
	new_config := func() tool.Config {
		return tool.Config{IP: "1.2.3.4", Session: New_oauth_test_session()}
	}
	if _, api_err := route.Api_oauth_start(new_config(), "oidc", "login"); api_err == nil || api_err.Code != "oauth not configured" {
		t.Fatalf("start without issuer = %v", api_err)
	}
	if strings.Contains(route.View_login_login(new_config()), "/login/oidc") {
		t.Fatal("login button is shown without an issuer")
	}
	exec("insert into other (name, data, coverage) values ('oauth_oidc_issuer', 'https://a.example.com/realm/', '')")

	announced_issuer := ""
	token_url := "https://token.example.com/token"
	auth_methods := ""
	challenge := ""
	previous_transport := http.DefaultTransport
	http.DefaultTransport = oauth_test_round_trip_func(func(request *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(request.URL.Path, "/.well-known/openid-configuration"):
			issuer := announced_issuer
			if issuer == "" {
				issuer = strings.TrimSuffix(request.URL.String(), "/.well-known/openid-configuration") + "/"
			}
			return Oauth_test_json_response(request, 200, `{"issuer":"`+issuer+`","authorization_endpoint":"https://auth.example.com/authorize?tenant=1","token_endpoint":"`+token_url+`","userinfo_endpoint":"https://token.example.com/me"`+auth_methods+`}`), nil
		case request.URL.Path == "/token":
			if err := request.ParseForm(); err != nil {
				return nil, err
			}
			id, secret, basic := request.BasicAuth()
			if auth_methods == "" && (!basic || id != "wiki%3A1" || secret != "secret%2F%2B" || request.Form.Has("client_secret")) {
				return nil, fmt.Errorf("unexpected basic authentication")
			}
			if auth_methods != "" && (basic || request.Form.Get("client_id") != "wiki:1" || request.Form.Get("client_secret") != "secret/+") {
				return nil, fmt.Errorf("unexpected post authentication")
			}
			hash := sha256.Sum256([]byte(request.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(hash[:]) != challenge {
				return nil, fmt.Errorf("code verifier does not match")
			}
			return Oauth_test_json_response(request, 200, `{"access_token":"token"}`), nil
		case request.URL.Path == "/me" && request.Header.Get("Authorization") == "Bearer token":
			return Oauth_test_json_response(request, 200, `{"sub":"1"}`), nil
		}
		return nil, fmt.Errorf("unexpected request %s", request.URL)
	})
	t.Cleanup(func() { http.DefaultTransport = previous_transport })

	login := func(config tool.Config) route.Api_oauth_callback_result {
		t.Helper()
		start, api_err := route.Api_oauth_start(config, "oidc", "login")
		if api_err != nil {
			t.Fatal(api_err)
		}
		target, err := url.Parse(start.Url)
		if err != nil {
			t.Fatal(err)
		}
		query := target.Query()
		challenge = query.Get("code_challenge")
		if target.Host != "auth.example.com" || query.Get("tenant") != "1" || query.Get("client_id") != "wiki:1" || query.Get("scope") != "openid" || query.Get("code_challenge_method") != "S256" || challenge == "" {
			t.Fatalf("authorize url = %s", start.Url)
		}
		result, api_err := route.Api_oauth_callback(config, "oidc", "code", query.Get("state"), "")
		if api_err != nil {
			t.Fatal(api_err)
		}
		return result
	}

	page := route.View_login_login(new_config())
	if !strings.Contains(page, "/login/oidc") || !strings.Contains(page, "&lt;b&gt;Blue&lt;/b&gt;") || strings.Contains(page, "<b>Blue</b>") {
		t.Fatal("login button name is missing or not escaped")
	}
	register_page := route.View_login_register(new_config())
	if !strings.Contains(register_page, "/login/oidc") || !strings.Contains(register_page, "name=\"password_check\"") {
		t.Fatal("registration page lacks the login button or the password check")
	}

	config := new_config()
	if result := login(config); result.Next != "register" {
		t.Fatalf("first login = %+v", result)
	}
	if result, api_err := route.Api_oauth_register_post(config, "oidc", "외부사용자", "", ""); api_err != nil || result.Next != "user" {
		t.Fatalf("register = %+v, %v", result, api_err)
	}
	auth_methods = `,"token_endpoint_auth_methods_supported":["client_secret_basic","client_secret_post"]`
	config = new_config()
	if result := login(config); result.Next != "user" || config.Session.Get("id") != "외부사용자" {
		t.Fatalf("second login = %+v", result)
	}

	announced_issuer = "https://other.example.com"
	if _, api_err := route.Api_oauth_start(new_config(), "oidc", "login"); api_err == nil || api_err.Code != "oauth error" {
		t.Fatalf("issuer mismatch = %v", api_err)
	}
	announced_issuer = ""
	token_url = "http://token.example.com/token"
	if _, api_err := route.Api_oauth_start(new_config(), "oidc", "login"); api_err == nil || api_err.Code != "oauth error" {
		t.Fatalf("plain http endpoint = %v", api_err)
	}
	token_url = "https://token.example.com/token"

	exec("update other set data = 'https://b.example.com' where name = 'oauth_oidc_issuer'")
	config = new_config()
	if result := login(config); result.Next != "register" || config.Session.Get("id") != nil {
		t.Fatalf("same subject from another issuer = %+v", result)
	}
}

func Test_oidc_issuer_valid(t *testing.T) {
	for issuer, valid := range map[string]bool{
		"https://auth.example.com":          true,
		"https://auth.example.com/realms/a": true,
		"http://127.0.0.1:8080":             true,
		"auth.example.com":                  false,
		"ftp://auth.example.com":            false,
		"https://auth.example.com/?a=1":     false,
		"https://auth.example.com/#a":       false,
		"https://user:pw@auth.example.com":  false,
	} {
		if route.Oauth_issuer_valid(issuer) != valid {
			t.Errorf("%s valid = %v", issuer, !valid)
		}
	}
}
