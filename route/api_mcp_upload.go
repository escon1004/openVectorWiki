package route

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"opennamu/route/tool"
)

const mcp_upload_expire = 5 * time.Minute

type mcp_upload struct {
	User_id   string
	Arguments Mcp_arguments
	Expire    time.Time
}

var mcp_upload_mutex sync.Mutex
var mcp_upload_map = map[string]mcp_upload{}

func Mcp_upload_add(user_id string, arguments Mcp_arguments, now time.Time) string {
	mcp_upload_mutex.Lock()
	defer mcp_upload_mutex.Unlock()

	for token, upload := range mcp_upload_map {
		if !now.Before(upload.Expire) {
			delete(mcp_upload_map, token)
		}
	}
	token := tool.Get_random_key(48)
	mcp_upload_map[token] = mcp_upload{User_id: user_id, Arguments: arguments, Expire: now.Add(mcp_upload_expire)}
	return token
}

func Mcp_upload_take(token string, now time.Time) (mcp_upload, bool) {
	mcp_upload_mutex.Lock()
	defer mcp_upload_mutex.Unlock()

	upload, exists := mcp_upload_map[token]
	delete(mcp_upload_map, token)
	return upload, exists && now.Before(upload.Expire)
}

func Mcp_upload_store(config tool.Config, arguments Mcp_arguments, file_reader io.Reader) (any, error) {
	index := strings.LastIndex(arguments.File_name, ".")
	if index < 1 {
		return nil, fmt.Errorf("file_name needs an extension, such as photo.png")
	}
	license := strings.TrimSpace(arguments.License)
	if license == "" {
		license = "direct_input"
	}

	result, api_err := Api_file_upload_post_reader(config, arguments.File_name[:index], file_reader, arguments.File_name[index+1:], license, arguments.Description, "", false, false, false)
	if api_err != nil {
		if api_err.Status == tool.Api_status_require_auth {
			return nil, fmt.Errorf("permission denied: the account needs the upload permission")
		}
		return nil, fmt.Errorf("%s", api_err.Error())
	}
	return map[string]any{"title": result.Doc_name, "markup": "[[" + result.Doc_name + "]]"}, nil
}

func Mcp_upload_image(config tool.Config, base_url string, arguments Mcp_arguments) (any, error) {
	if arguments.Data != "" {
		data, err := tool.Get_base64_decode(strings.TrimSpace(arguments.Data))
		if err != nil {
			return nil, fmt.Errorf("data is not valid base64")
		}
		return Mcp_upload_store(config, arguments, strings.NewReader(data))
	}
	if strings.LastIndex(arguments.File_name, ".") < 1 {
		return nil, fmt.Errorf("file_name needs an extension, such as photo.png")
	}

	db := tool.DB_connect()
	defer tool.DB_close(db)
	if !tool.Check_permission(db, "upload", config.IP) {
		return nil, fmt.Errorf("permission denied: the account needs the upload permission")
	}

	upload_url := base_url + tool.Mcp_upload_path + Mcp_upload_add(config.IP, arguments, time.Now())
	return map[string]any{
		"upload_url":         upload_url,
		"command":            `curl -T "LOCAL_FILE" "` + upload_url + `"`,
		"expires_in_seconds": int(mcp_upload_expire / time.Second),
	}, nil
}

func Api_mcp_upload(config tool.Config, token string, file_reader io.Reader) (any, error) {
	upload, valid := Mcp_upload_take(token, time.Now())
	if !valid || !Mcp_enabled() {
		return nil, fmt.Errorf("the upload address is invalid, used or expired; call upload_image again")
	}
	config.IP = upload.User_id
	if !Api_document_api_edit_allowed(config) {
		return nil, fmt.Errorf("permission denied: the account needs the api_edit permission")
	}
	return Mcp_upload_store(config, upload.Arguments, file_reader)
}
