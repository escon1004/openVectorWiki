package route

import "opennamu/route/tool"

func View_login_login(config tool.Config) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if !tool.IP_or_user(config.IP) {
		return tool.Get_redirect("/user")
	}

	if !tool.Get_auth_info(db, config.IP)["login_available"] {
		return tool.Get_error_page(db, config, "ban")
	}

	form := Login_form_field("login_id", tool.Get_language(db, "id", true), "id", "text", "username", "") +
		Login_form_field("login_password", tool.Get_language(db, "password", true), "password", "password", "current-password", "") +
		tool.Get_captcha_ui(db, config) +
		`<button class="__ON_BUTTON__" type="submit">` + tool.Get_language(db, "login", true) + `</button>`

	menu := [][]any{}
	if User_other(db, "reg") != "on" {
		menu = append(menu, []any{"register", tool.Get_language(db, "register", true)})
	}
	return tool.Get_template(
		db,
		config,
		tool.Get_language(db, "login", true),
		Login_form_page(form, Login_provider_links(db)),
		[]any{},
		menu,
		map[string]string{},
	)
}
