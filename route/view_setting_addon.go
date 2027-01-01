package route

import (
	"strings"
	"unicode/utf8"

	"opennamu/route/tool"
)

func View_setting_addon(config tool.Config) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	lang := func(name string) string {
		return tool.Get_language(db, name, true)
	}

	list, api_err := Api_setting_addon(config)
	if api_err != nil {
		if api_err.Status == tool.Api_status_require_auth {
			return tool.Get_error_page(db, config, "auth")
		}
		return Setting_page(db, config, lang("addon"), `<p role="alert">`+lang("addon_runner_error")+`</p>`, "setting")
	}

	row := func(title string, info string, status string, tool_data string) string {
		status_text := map[string]string{
			"running": lang("addon_running"),
			"stopped": lang("addon_stopped"),
			"busy":    lang("addon_installing"),
			"failed":  lang("error"),
		}[status]
		first_rune, _ := utf8.DecodeRuneInString(title)
		return `<li><span class="opennamu_addon_mark">` + tool.HTML_escape(strings.ToUpper(string(first_rune))) + `</span>` +
			`<div class="opennamu_addon_info"><b>` + tool.HTML_escape(title) + `</b><span>` + tool.HTML_escape(info) + `</span></div>` +
			`<span class="opennamu_addon_status" data-status="` + tool.HTML_escape(status) + `">` + status_text + `</span>` +
			`<div class="opennamu_addon_tool">` + tool_data + `</div></li>`
	}

	busy := false
	data := strings.Builder{}
	data.WriteString(`<form method="post" class="opennamu_addon_install"><input type="url" name="url" aria-label="` + lang("addon_url") + `" placeholder="` + lang("addon_url") + `" required><button type="submit">` + lang("addon_install") + `</button></form>`)
	data.WriteString(`<ul class="opennamu_addon_list">`)
	for _, addon := range list.Addons {
		busy = busy || addon.Status == "busy"
		link := "/setting/addon/" + tool.Url_parser(addon.Name)
		button := func(action string, label string) string {
			confirm_data := ""
			if action == "delete" {
				confirm_data = ` data-confirm="` + lang("addon_delete_confirm") + `" onsubmit="return confirm(this.dataset.confirm)"`
			}
			return `<form method="post" action="` + link + `/` + action + `"` + confirm_data + `><button type="submit" class="opennamu_addon_` + action + `">` + lang(label) + `</button></form>`
		}

		tool_data := button("update", "update")
		if addon.Status == "stopped" {
			tool_data += button("start", "on")
		} else {
			tool_data += button("restart", "restart")
		}
		tool_data += `<a href="` + link + `">` + lang("setting") + `</a>`
		if addon.Status != "stopped" {
			tool_data += button("stop", "off")
		}
		tool_data += button("delete", "delete")
		data.WriteString(row(addon.Title, strings.TrimPrefix(addon.Url, "https://")+" · "+addon.Commit, addon.Status, tool_data))
	}
	for _, install := range list.Installs {
		busy = busy || install.Status == "busy"
		title := strings.TrimSuffix(install.Url[strings.LastIndex(install.Url, "/")+1:], ".git")
		info := strings.TrimPrefix(install.Url, "https://")
		tool_data := ""
		if install.Status == "failed" {
			error_name := "addon_" + install.Error + "_error"
			if install.Error != "git" && install.Error != "manifest" && install.Error != "exist" {
				error_name = "inter_error"
			}
			tool_data = `<p role="alert">` + lang(error_name) + `</p><form method="post"><input type="hidden" name="dismiss" value="` + tool.HTML_escape(install.Url) + `"><button type="submit" class="opennamu_addon_dismiss">` + lang("close") + `</button></form>`
		}
		data.WriteString(row(title, info, install.Status, tool_data))
	}
	data.WriteString(`</ul>`)
	if busy {
		data.WriteString(`<script>setTimeout(() => location.replace(location.href), 3000);</script>`)
	}

	return Setting_page(db, config, lang("addon"), data.String(), "setting")
}

func View_setting_addon_error(config tool.Config, api_err *tool.Api_error) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if api_err != nil && api_err.Status == tool.Api_status_error {
		return tool.Get_error_page(db, config, api_err.Code)
	}
	return tool.Api_post_redirect_error(db, config, api_err, "/setting/addon")
}

func View_setting_addon_post(config tool.Config, form map[string]string) string {
	if form["dismiss"] != "" {
		return View_setting_addon_error(config, Api_setting_addon_dismiss(config, form["dismiss"]))
	}
	return View_setting_addon_error(config, Api_setting_addon_install(config, form["url"]))
}

func View_setting_addon_action_post(config tool.Config, name string, action string, form map[string]string) string {
	return View_setting_addon_error(config, Api_setting_addon_action(config, name, action, form))
}

func View_setting_addon_edit(config tool.Config, name string) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	list, api_err := Api_setting_addon(config)
	if api_err != nil {
		return View_setting_addon_error(config, api_err)
	}

	lang := func(name string) string {
		return tool.Get_language(db, name, true)
	}
	for _, addon := range list.Addons {
		if addon.Name != name {
			continue
		}

		data := strings.Builder{}
		data.WriteString(`<form method="post" class="opennamu_addon_setting">`)
		data.WriteString(`<label for="addon_menu">` + lang("addon_menu") + `</label>` + Main_hr())
		data.WriteString(Setting_input("addon_menu", addon.Menu, "text") + Main_hr())
		if addon.Vector {
			shared := ""
			if addon.Shared {
				shared = "on"
			}
			data.WriteString(`<label><input type="checkbox" name="shared" ` + Setting_checked(shared) + `> ` + lang("addon_shared") + `</label>` + Main_hr())
		}
		for _, field := range addon.Fields {
			field_name := "field_" + field.Key
			label := tool.HTML_escape(field.Label)
			if field.Type == "checkbox" {
				checked := ""
				if field.Value != "" && field.Value != "0" {
					checked = "on"
				}
				data.WriteString(`<label><input type="checkbox" name="` + tool.HTML_escape(field_name) + `" value="1" ` + Setting_checked(checked) + `> ` + label + `</label>` + Main_hr())
				continue
			}
			data.WriteString(`<label for="` + tool.HTML_escape(field_name) + `">` + label + `</label>` + Main_hr())
			data.WriteString(Setting_input(field_name, field.Value, field.Type) + Main_hr())
		}
		data.WriteString(`<button id="opennamu_save_button" type="submit">` + lang("addon_save") + `</button></form>`)
		return Setting_page(db, config, tool.HTML_escape(addon.Title)+" "+lang("setting"), data.String(), "setting/addon")
	}
	return View_setting_addon_error(config, tool.Api_error_not_exist(""))
}
