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
		return Login_next_redirect(config)
	}

	if api_err := Api_oauth_register_access(config, provider); api_err != nil {
		return Oauth_error_page(db, config, api_err)
	}

	contract := tool.Get_setting_value(db, "contract", "", "")
	if contract != "" {
		contract += `<hr class="main_hr">`
	}
	form := contract + Login_form_field("register_id", tool.Get_language(db, "id", true), "id", "text", "username", "")
	if tool.Invite_required(db) {
		form += Login_form_field("register_invite", tool.Get_language(db, "invite", true), "invite", "text", "off", "")
	}
	form += tool.Get_captcha_ui(db, config) +
		`<button class="__ON_BUTTON__" type="submit">` + tool.Get_language(db, "register_submit", true) + `</button>`

	return User_form_page(db, config, tool.Get_language(db, "register", true), Login_form_page(form, ""))
}
