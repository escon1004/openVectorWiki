package route

import (
	"database/sql"
	"fmt"
	"strings"

	"opennamu/route/tool"
)

func Api_setting_main_post(config tool.Config, form map[string]string) *tool.Api_error {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if !tool.Check_permission(db, "setting_main", config.IP) {
		return tool.Api_error_require_auth("")
	}
	if file_storage, exists := form["file_storage"]; exists && file_storage != "" && file_storage != "db" && file_storage != "r2" {
		return tool.Api_error_general("error")
	}
	for _, name := range []string{"r2_endpoint", "r2_bucket", "r2_access_key_id", "r2_secret_access_key"} {
		form[name] = strings.TrimSpace(form[name])
	}
	if form["r2_secret_access_key"] == "" {
		form["r2_secret_access_key"] = tool.Get_setting_value_exact(db, "r2_secret_access_key", "", "")
	}
	r2_value := map[string]string{}
	for _, name := range []string{"file_storage", "r2_endpoint", "r2_bucket", "r2_access_key_id", "r2_secret_access_key"} {
		r2_value[name] = tool.File_setting_env(name)
		if r2_value[name] == "" {
			r2_value[name] = form[name]
		} else {
			form[name] = tool.Get_setting_value_exact(db, name, "", "")
		}
	}
	if r2_value["file_storage"] == "r2" {
		r2_config := tool.R2_config{Endpoint: r2_value["r2_endpoint"], Bucket: r2_value["r2_bucket"], Access_key: r2_value["r2_access_key_id"], Secret_key: r2_value["r2_secret_access_key"]}
		if !r2_config.Valid() {
			return tool.Api_error_general("invalid data")
		}
	}
	if !Acl_value_valid(db, form["user_document_view_acl_all"]) {
		return tool.Api_error_general("error")
	}
	if enabled, exists := form[related_document_enabled_setting]; exists && enabled != "1" && enabled != "0" {
		return tool.Api_error_general("error")
	}
	if enabled, exists := form[category_suggestion_enabled_setting]; exists && enabled != "1" && enabled != "0" {
		return tool.Api_error_general("error")
	}
	if enabled, exists := form[edit_auto_merge_setting]; exists && enabled != "1" && enabled != "0" {
		return tool.Api_error_general("error")
	}
	if keep_days, exists := form[tool.Edit_request_keep_days_setting]; exists {
		value := tool.Str_to_int(strings.TrimSpace(keep_days))
		if keep_days != "" && (value < 1 || value > 3650) {
			return tool.Api_error_general("error")
		}
	}

	if trusted_raw, exists := form["trusted_proxies"]; exists {
		if err := tool.Validate_trusted_proxies(trusted_raw); err != nil {
			return tool.Api_error_general(fmt.Sprintf("trusted_proxies: %v", err))
		}
	}
	if err := tool.DB_transaction(db, func(tx *sql.Tx) error {
		Setting_save_fields(tx, Setting_main_fields(), form)
		tool.Do_insert_auth_history(tx, config.IP, "edit_set (main)")
		return nil
	}); err != nil {
		panic(err)
	}
	return nil
}
