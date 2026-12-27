package route

import (
	"strconv"
	"strings"

	"opennamu/route/tool"
)

func View_login_register(config tool.Config) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)
	if error_name := Api_register_access(config).Data; error_name != "" {
		return tool.Get_error_page(db, config, error_name)
	}

	contract := tool.Get_setting_value(db, "contract", "", "")

	if contract != "" {
		contract += `<hr class="main_hr">`
	}

	password_hint := ""
	password_length_limit := tool.Str_to_int(tool.Get_setting_value(db, "password_min_length", "", ""))
	if password_length_limit > 0 {
		password_hint = strings.ReplaceAll(tool.Get_language(db, "password_min_length_hint", false), "{}", strconv.Itoa(password_length_limit))
	}

	form := contract +
		Login_form_field("register_id", tool.Get_language(db, "id", true), "id", "text", "username", "") +
		Login_form_field("register_password", tool.Get_language(db, "password", true), "password", "password", "new-password", password_hint) +
		Login_form_field("register_password_check", tool.Get_language(db, "password_confirm", true), "password_check", "password", "new-password", "")
	if tool.Invite_required(db) && !tool.Check_permission(db, "user_manage", config.IP) {
		form += Login_form_field("register_invite", tool.Get_language(db, "invite", true), "invite", "text", "off", "")
	}
	form += tool.Get_captcha_ui(db, config) +
		`<button class="__ON_BUTTON__" type="submit">` + tool.Get_language(db, "register_submit", true) + `</button>`

	providers := ""
	menu := [][]any{{"user", tool.Get_language(db, "return", true)}}
	if tool.IP_or_user(config.IP) {
		providers = Login_provider_links(db)
		menu = [][]any{{"login", tool.Get_language(db, "login", true)}}
	}

	return tool.Get_template(
		db,
		config,
		tool.Get_language(db, "register", true),
		Login_form_page(form, providers),
		[]any{},
		menu,
		map[string]string{},
	)
}
