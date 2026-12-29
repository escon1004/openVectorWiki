package route

import (
	"database/sql"
	"net/url"
	"strconv"
	"strings"

	"opennamu/route/tool"
)

func Api_setting_external_post(config tool.Config, form map[string]string) *tool.Api_error {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if !tool.Check_permission(db, "setting_external", config.IP) {
		return tool.Api_error_require_auth("")
	}
	provider_raw, provider_exists := form["recaptcha_ver"]
	provider, provider_supported := tool.Captcha_provider_normalize(provider_raw)
	if !provider_exists || !provider_supported {
		return tool.Api_error_general("captcha configuration")
	}
	if provider == "" {
		provider = "v2"
	}
	form["recaptcha_ver"] = provider

	for _, name := range []string{"recaptcha", "sec_re", "altcha_sec_re"} {
		value, exists := form[name]
		preserve_current := !exists || (name != "recaptcha" && strings.TrimSpace(value) == "")
		if !preserve_current {
			continue
		}
		current_value, err := tool.Captcha_setting_value_unique(db, name)
		if err != nil {
			return tool.Api_error_general("captcha configuration")
		}
		form[name] = current_value
	}
	if err := tool.Captcha_config_validate(provider, form["recaptcha"], form["sec_re"], form["altcha_sec_re"]); err != nil {
		return tool.Api_error_general("captcha configuration")
	}
	if form["ai_provider"] != "openai" && form["ai_provider"] != "google" {
		form["ai_provider"] = "ollama"
	}
	for _, name := range []string{"openai_api_key", "google_api_key", "qdrant_api_key", "embedding_api_key"} {
		if strings.TrimSpace(form[name]) == "" {
			form[name] = tool.Get_setting_value(db, name, "", "")
		}
	}
	for _, name := range []string{"qdrant_url", "embedding_url"} {
		form[name] = strings.TrimSpace(form[name])
		if form[name] == "" {
			continue
		}
		service_url, parse_err := url.Parse(form[name])
		if parse_err != nil || (service_url.Scheme != "http" && service_url.Scheme != "https") || service_url.Host == "" {
			return tool.Api_error_general("invalid data")
		}
	}
	form["embedding_model"] = strings.TrimSpace(form["embedding_model"])
	form["qdrant_collection"] = strings.TrimSpace(form["qdrant_collection"])
	if form["qdrant_collection"] == "" {
		form["qdrant_collection"] = tool.Qdrant_default_collection
	}
	if !tool.Qdrant_collection_valid(form["qdrant_collection"]) {
		return tool.Api_error_general("invalid data")
	}
	if form["qdrant_enable"] != "" && (form["qdrant_url"] == "" || form["embedding_url"] == "" || form["embedding_model"] == "") {
		return tool.Api_error_general("invalid data")
	}
	for name, default_value := range map[string]int{"qdrant_index_minute": tool.Qdrant_default_index_minute, "qdrant_search_rpm": tool.Qdrant_default_search_rpm, "mcp_rpm": tool.Mcp_default_rpm, "mcp_write_rpm": tool.Mcp_default_write_rpm} {
		limit, valid := tool.Mcp_rpm_parse(form[name], default_value)
		if !valid {
			return tool.Api_error_general("invalid data")
		}
		form[name] = strconv.Itoa(limit)
	}
	form["oauth_oidc_name"] = strings.TrimSpace(form["oauth_oidc_name"])
	form["oauth_oidc_issuer"] = strings.TrimSpace(form["oauth_oidc_issuer"])
	if form["oauth_oidc_issuer"] != "" && !Oauth_issuer_valid(form["oauth_oidc_issuer"]) {
		return tool.Api_error_general("invalid data")
	}
	for _, provider := range Oauth_provider_ids() {
		prefix := "oauth_" + provider + "_"
		secret_name := prefix + "client_secret"
		if strings.TrimSpace(form[secret_name]) == "" {
			form[secret_name] = tool.Get_setting_value(db, secret_name, "", "")
		}
		form[prefix+"client_id"] = strings.TrimSpace(form[prefix+"client_id"])
		form[prefix+"redirect_uri"] = strings.TrimSpace(form[prefix+"redirect_uri"])
		if form[prefix+"redirect_uri"] != "" {
			redirect_url, parse_err := url.Parse(form[prefix+"redirect_uri"])
			if parse_err != nil || (redirect_url.Scheme != "http" && redirect_url.Scheme != "https") || redirect_url.Host == "" {
				return tool.Api_error_general("invalid data")
			}
		}
	}
	if err := tool.DB_transaction(db, func(tx *sql.Tx) error {
		Setting_save_fields(tx, Setting_external_fields(), form)
		tool.Do_insert_auth_history(tx, config.IP, "edit_set (external)")
		return nil
	}); err != nil {
		panic(err)
	}
	tool.Qdrant_wake()
	return nil
}
