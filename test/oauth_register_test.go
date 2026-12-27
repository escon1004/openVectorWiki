package test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_google_register(t *testing.T) {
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
	for name, value := range map[string]string{"client_id": "id", "client_secret": "secret", "redirect_uri": "https://wiki.example.com/login/google/callback"} {
		exec("insert into other (name, data, coverage) values (?, ?, '')", "oauth_google_"+name, value)
	}

	subject := "google-1"
	previous_transport := http.DefaultTransport
	http.DefaultTransport = oauth_test_round_trip_func(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Host {
		case "oauth2.googleapis.com":
			return Oauth_test_json_response(request, 200, `{"access_token":"token"}`), nil
		case "openidconnect.googleapis.com":
			return Oauth_test_json_response(request, 200, `{"sub":"`+subject+`"}`), nil
		}
		return nil, fmt.Errorf("unexpected request %s", request.URL)
	})
	t.Cleanup(func() { http.DefaultTransport = previous_transport })

	login := func(config tool.Config) route.Api_oauth_callback_result {
		t.Helper()
		start, api_err := route.Api_oauth_start(config, "google", "login")
		if api_err != nil {
			t.Fatal(api_err)
		}
		target, err := url.Parse(start.Url)
		if err != nil {
			t.Fatal(err)
		}
		result, api_err := route.Api_oauth_callback(config, "google", "code", target.Query().Get("state"), "")
		if api_err != nil {
			t.Fatal(api_err)
		}
		return result
	}
	new_config := func() tool.Config {
		return tool.Config{IP: "1.2.3.4", Session: New_oauth_test_session()}
	}

	if _, api_err := route.Api_oauth_register_post(new_config(), "google", "침입자", "", ""); api_err == nil || api_err.Code != "oauth state error" {
		t.Fatalf("register without Google = %v", api_err)
	}

	config := new_config()
	if result := login(config); result.Next != "register" {
		t.Fatalf("first login = %+v", result)
	}
	if id, _ := config.Session.Get("id").(string); id != "" {
		t.Fatalf("logged in before registration as %q", id)
	}
	if _, api_err := route.Api_oauth_register_post(config, "google", "regular_ip", "", ""); api_err == nil || api_err.Code != "user name error" {
		t.Fatalf("existing name = %v", api_err)
	}
	if result, api_err := route.Api_oauth_register_post(config, "google", "구글사용자", "", ""); api_err != nil || result.Next != "user" {
		t.Fatalf("register = %+v, %v", result, api_err)
	}
	if id, _ := config.Session.Get("id").(string); id != "구글사용자" {
		t.Fatalf("session id = %q", id)
	}
	if acl := tool.Get_user_set_data(db, "구글사용자", "acl"); acl != "user" {
		t.Fatalf("acl = %q", acl)
	}
	config = new_config()
	if result := login(config); result.Next != "user" || config.Session.Get("id") != "구글사용자" {
		t.Fatalf("second login = %+v", result)
	}
	if api_err := route.Api_oauth_unlink(tool.Config{IP: "구글사용자", Session: New_oauth_test_session()}, "google"); api_err == nil || api_err.Code != "oauth only account" {
		t.Fatalf("unlink = %v", api_err)
	}

	exec("insert into other (name, data, coverage) values ('requires_approval', 'on', '')")
	exec("insert into other (name, data, coverage) values ('approval_question', '질문', '')")
	subject = "google-2"
	config = new_config()
	login(config)
	if result, api_err := route.Api_oauth_register_post(config, "google", "승인대기", "", ""); api_err != nil || result.Next != "submit" {
		t.Fatalf("approval register = %+v, %v", result, api_err)
	}
	route.View_register_submit(config, url.Values{"answer": {"답"}})
	if api_err := route.Api_app_submit_post(Identifier_config("admin_ip"), url.Values{"approve": {"승인대기"}}); api_err != nil {
		t.Fatal(api_err)
	}
	config = new_config()
	if result := login(config); result.Next != "user" || config.Session.Get("id") != "승인대기" {
		t.Fatalf("approved login = %+v", result)
	}
}
