package route

import (
	"net/url"

	"opennamu/route/tool"
)

func View_login_oauth_register(config tool.Config, provider string, values url.Values) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if values != nil {
		result, api_err := Api_oauth_register_post(config, provider, values.Get("id"), Move_captcha_normal(values), values.Get("invite"))
		if api_err != nil {
			return Oauth_error_page(db, config, api_err)
		}
		if result.Next == "submit" {
			return tool.Get_redirect("/register/submit")
		}
		return tool.Get_redirect("/user")
	}

	if api_err := Api_oauth_register_access(config, provider); api_err != nil {
		return Oauth_error_page(db, config, api_err)
	}

	contract := tool.Get_setting_value(db, "contract", "", "")
	if contract != "" {
		contract += `<hr class="main_hr">`
	}
	id_label := tool.Get_language(db, "id", true)
	body := `<form method="post">` + contract +
		`<label for="register_id">` + id_label + `</label> ` +
		`<input id="register_id" class="__ON_INPUT__" placeholder="` + id_label + `" name="id" type="text">` +
		`<hr class="main_hr">`
	if tool.Invite_required(db) {
		invite_label := tool.Get_language(db, "invite", true)
		body += `<label for="register_invite">` + invite_label + `</label> ` +
			`<input id="register_invite" class="__ON_INPUT__" placeholder="` + invite_label + `" name="invite" type="text">` +
			`<hr class="main_hr">`
	}
	body += tool.Get_captcha_ui(db, config) +
		`<button class="__ON_BUTTON__" type="submit">` + tool.Get_language(db, "register", true) + `</button></form>`

	return User_form_page(db, config, tool.Get_language(db, "register", true), body)
}
