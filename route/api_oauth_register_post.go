package route

import (
	"database/sql"
	"errors"
	"time"

	"opennamu/route/tool"
)

const oauth_register_timeout = 10 * time.Minute
const oauth_password_set_name = "oauth_password"

type Oauth_identity struct {
	Provider string
	Id       string
	Login    string
}

func Oauth_register_session_set(config tool.Config, identity Oauth_identity) error {
	config.Session.Set("oauth_register_provider", identity.Provider)
	config.Session.Set("oauth_register_id", identity.Id)
	config.Session.Set("oauth_register_login", identity.Login)
	config.Session.Set("oauth_register_time", time.Now().Unix())
	return config.Session.Save()
}

func Oauth_register_session_clear(config tool.Config) {
	for _, name := range []string{"oauth_register_provider", "oauth_register_id", "oauth_register_login", "oauth_register_time"} {
		config.Session.Delete(name)
	}
}

func Oauth_register_session_get(config tool.Config, provider string) (Oauth_identity, bool) {
	identity := Oauth_identity{}
	provider_def, exists := Oauth_provider_find(provider)
	if config.Session == nil || !exists || !provider_def.can_register {
		return identity, false
	}

	identity.Provider, _ = config.Session.Get("oauth_register_provider").(string)
	identity.Id, _ = config.Session.Get("oauth_register_id").(string)
	identity.Login, _ = config.Session.Get("oauth_register_login").(string)
	started, _ := config.Session.Get("oauth_register_time").(int64)
	if identity.Provider != provider_def.id || identity.Id == "" || time.Since(time.Unix(started, 0)) > oauth_register_timeout {
		return Oauth_identity{}, false
	}
	return identity, true
}

func Oauth_identity_save_tx(tx *sql.Tx, id string, identity Oauth_identity, password_hash string) error {
	existing_id := ""
	id_set_name := "oauth_" + identity.Provider + "_id"
	if tool.Query_row_DB(tx, "select id from user_set where name = ? and data = ? limit 1", []any{&existing_id}, id_set_name, identity.Id) {
		return err_oauth_linked_other
	}
	User_save(tx, id, id_set_name, identity.Id)
	User_save(tx, id, "oauth_"+identity.Provider+"_login", identity.Login)
	User_save(tx, id, oauth_password_set_name, password_hash)
	return nil
}

func Oauth_only_account(db *sql.DB, id string) bool {
	password_hash := User_value(db, id, oauth_password_set_name)
	return password_hash != "" && password_hash == User_value(db, id, "pw")
}

func Api_oauth_register_access(config tool.Config, provider string) *tool.Api_error {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if _, exists := Oauth_register_session_get(config, provider); !exists {
		return tool.Api_error_general("oauth state error")
	}
	if error_name := User_register_access(db, config); error_name != "" {
		return tool.Api_error_general(error_name)
	}
	return nil
}

func Api_oauth_register_post(config tool.Config, provider string, id string, captcha string, invite string) (Api_register_post_result, *tool.Api_error) {
	return_data := Api_register_post_result{}

	db := tool.DB_connect()
	defer tool.DB_close(db)

	identity, exists := Oauth_register_session_get(config, provider)
	if !exists {
		return return_data, tool.Api_error_general("oauth state error")
	}
	if !tool.Captcha_check(db, config.Session, config.IP, captcha) {
		return return_data, tool.Api_error_general("recaptcha")
	}
	if error_name := User_register_access(db, config); error_name != "" {
		return return_data, tool.Api_error_general(error_name)
	}
	if !tool.Get_user_name_check(db, id) {
		return return_data, tool.Api_error_general("user name error")
	}
	error_name, invite_hash := User_register_invite(db, config, invite)
	if error_name != "" {
		return return_data, tool.Api_error_general(error_name)
	}

	password := tool.Get_random_key(64)
	if User_other(db, "requires_approval") != "" {
		config.Session.Set("submit_id", id)
		config.Session.Set("submit_pw", password)
		config.Session.Set("submit_invite", invite_hash)
		config.Session.Set("submit_oauth_provider", identity.Provider)
		config.Session.Set("submit_oauth_id", identity.Id)
		config.Session.Set("submit_oauth_login", identity.Login)
		config.Session.Delete("submit_email")
		Oauth_register_session_clear(config)
		if err := config.Session.Save(); err != nil {
			return return_data, tool.Api_error_general("session save error")
		}
		return Api_register_post_result{Response: tool.Api_status_ok, Next: "submit"}, nil
	}

	encode := tool.Password_encode_default
	password_hash := tool.Password_encode(db, password, encode)
	if err := tool.DB_transaction(db, func(tx *sql.Tx) error {
		if err := Add_user_hash_tx(tx, id, password_hash, "", encode, invite_hash); err != nil {
			return err
		}
		return Oauth_identity_save_tx(tx, id, identity, password_hash)
	}); err != nil {
		if errors.Is(err, add_user_invite_error) {
			return return_data, tool.Api_error_general("invite error")
		}
		if errors.Is(err, add_user_name_error) {
			return return_data, tool.Api_error_general("user name error")
		}
		if errors.Is(err, err_oauth_linked_other) {
			return return_data, tool.Api_error_general("oauth already linked")
		}
		panic(err)
	}

	Oauth_register_session_clear(config)
	config.Session.Set("id", id)
	if err := config.Session.Save(); err != nil {
		return return_data, tool.Api_error_general("session save error")
	}
	Api_record_user_agent_post(config, id)

	return Api_register_post_result{Response: tool.Api_status_ok, Next: "user"}, nil
}
