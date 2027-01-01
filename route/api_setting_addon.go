package route

import (
	"net/url"
	"strings"

	"opennamu/route/tool"
)

func Api_setting_addon(config tool.Config) (tool.Addon_list, *tool.Api_error) {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if !tool.Check_permission(db, "owner", config.IP) {
		return tool.Addon_list{}, tool.Api_error_require_auth("")
	}

	list, err := tool.Addon_list_load()
	if err != nil {
		return tool.Addon_list{}, tool.Api_error_general(err.Error())
	}
	return list, nil
}

func Api_setting_addon_install(config tool.Config, addon_url string) *tool.Api_error {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if !tool.Check_permission(db, "owner", config.IP) {
		return tool.Api_error_require_auth("")
	}

	addon_url = strings.TrimSpace(addon_url)
	parsed_url, err := url.Parse(addon_url)
	if err != nil || parsed_url.Scheme == "" || parsed_url.User != nil {
		return tool.Api_error_general("addon git")
	}
	if err := tool.Addon_action("/install", map[string]any{"url": addon_url}); err != nil {
		return tool.Api_error_general(err.Error())
	}

	tool.Do_insert_auth_history(db, config.IP, "addon install "+addon_url)
	return nil
}

func Api_setting_addon_dismiss(config tool.Config, addon_url string) *tool.Api_error {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if !tool.Check_permission(db, "owner", config.IP) {
		return tool.Api_error_require_auth("")
	}
	if err := tool.Addon_action("/dismiss", map[string]any{"url": addon_url}); err != nil {
		return tool.Api_error_general(err.Error())
	}
	return nil
}

func Api_setting_addon_action(config tool.Config, name string, action string, form map[string]string) *tool.Api_error {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if !tool.Check_permission(db, "owner", config.IP) {
		return tool.Api_error_require_auth("")
	}
	if !tool.Addon_name_valid(name) {
		return tool.Api_error_not_exist("")
	}

	body := map[string]any{"shared_values": tool.Addon_shared_values(db)}
	switch action {
	case "update", "restart", "start", "stop", "delete":
	case "setting":
		values := map[string]string{}
		for form_name, value := range form {
			if key, exists := strings.CutPrefix(form_name, "field_"); exists {
				values[key] = strings.TrimSpace(value)
			}
		}
		body["values"] = values
		body["menu"] = form["addon_menu"]
		body["shared"] = form["shared"] != ""
	default:
		return tool.Api_error_general("invalid data")
	}

	if err := tool.Addon_action("/addon/"+name+"/"+action, body); err != nil {
		return tool.Api_error_general(err.Error())
	}

	tool.Do_insert_auth_history(db, config.IP, "addon "+action+" "+name)
	return nil
}
