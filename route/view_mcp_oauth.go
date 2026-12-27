package route

import (
	"net/url"
	"time"

	"opennamu/route/tool"
)

const login_next_session_name = "login_next"
const mcp_oauth_session_name = "mcp_oauth_key"

func Login_next_redirect(config tool.Config) string {
	next, _ := config.Session.Get(login_next_session_name).(string)
	if next == "" {
		return tool.Get_redirect("/user")
	}
	config.Session.Delete(login_next_session_name)
	_ = config.Session.Save()
	return tool.Get_redirect(next)
}

func View_mcp_oauth_authorize(config tool.Config, base_url string, query url.Values, values url.Values) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	request, request_error, valid := Mcp_oauth_request_parse(base_url, query)
	if !valid {
		return tool.Get_error_page(db, config, "invalid data")
	}
	if request_error != "" {
		return tool.Get_redirect(Mcp_oauth_redirect(request, "error", request_error))
	}
	if tool.IP_or_user(config.IP) {
		config.Session.Set(login_next_session_name, tool.Mcp_oauth_path+"authorize?"+query.Encode())
		_ = config.Session.Save()
		return tool.Get_redirect("/login")
	}
	if !tool.Get_user_set_exists(db, config.IP, "pw") {
		return tool.Get_error_page(db, config, "auth")
	}

	key, _ := config.Session.Get(mcp_oauth_session_name).(string)
	if values != nil {
		if key == "" || values.Get("key") != key {
			return tool.Get_error_page(db, config, "invalid data")
		}
		if values.Get("allow") != "1" {
			return tool.Get_redirect(Mcp_oauth_redirect(request, "error", "access_denied"))
		}
		return tool.Get_redirect(Mcp_oauth_redirect(request, "code", Mcp_oauth_code_add(config.IP, request, time.Now())))
	}
	if key == "" {
		key = tool.Get_random_key(32)
		config.Session.Set(mcp_oauth_session_name, key)
		_ = config.Session.Save()
	}

	lang := func(name string) string { return tool.Get_language(db, name, true) }
	address, _ := url.Parse(request.Redirect_uri)
	body := `<dl class="opennamu_login_info">` +
		`<div><dt>` + lang("mcp_connect_account") + `</dt><dd>` + tool.HTML_escape(config.IP) + `</dd></div>` +
		`<div><dt>` + lang("mcp_connect_host") + `</dt><dd>` + tool.HTML_escape(address.Host+" ("+request.Client.Name+")") + `</dd></div>` +
		`<div><dt>` + lang("mcp_connect_work") + `</dt><dd>` + lang("mcp_connect_work_list") + `</dd></div></dl>` +
		`<input type="hidden" name="key" value="` + key + `">` +
		`<button class="__ON_BUTTON__" type="submit" name="allow" value="1">` + lang("mcp_connect_allow") + `</button> ` +
		`<button class="opennamu_login_cancel" type="submit" name="allow" value="0">` + lang("mcp_connect_deny") + `</button>`
	return tool.Get_template(
		db,
		config,
		tool.Get_setting_value(db, "name", "", "Wiki")+" "+lang("mcp_connect"),
		Login_form_page(body, ""),
		[]any{},
		[][]any{},
		map[string]string{},
	)
}
