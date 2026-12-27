package route

import (
	"database/sql"

	"opennamu/route/tool"
)

func Login_form_field(id string, label string, name string, input_type string, autocomplete string, hint string) string {
	if hint != "" {
		hint = ` <span class="opennamu_login_hint">` + tool.HTML_escape(hint) + `</span>`
	}
	return `<div class="opennamu_login_field"><label for="` + id + `">` + label + `</label>` + hint +
		` <input id="` + id + `" class="__ON_INPUT__" name="` + name + `" type="` + input_type + `" autocomplete="` + autocomplete + `"></div><hr class="main_hr">`
}

func Login_form_page(form string, providers string) string {
	return `<div class="opennamu_login"><form method="post">` + form + `</form>` + providers + `</div>`
}

func Login_provider_links(db *sql.DB) string {
	body := ""
	for _, provider := range Oauth_provider_ids() {
		if !Oauth_provider_configured(db, provider) {
			continue
		}
		login_label := tool.Get_language(db, "oauth_"+provider+"_login", true)
		if provider == "oidc" {
			login_label = Oauth_provider_name(db, provider) + ` ` + tool.Get_language(db, "login", true)
		}
		body += `<hr class="main_hr"><a class="opennamu_login_provider" href="/login/` + provider + `">` + login_label + `</a>`
	}
	if body != "" {
		body = `<div class="opennamu_login_or">` + tool.Get_language(db, "or", true) + `</div>` + body
	}
	return body
}
