package route

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	stdjson "encoding/json"
	"net/url"
	"strings"
	"sync"
	"time"

	"opennamu/route/tool"
)

const mcp_oauth_code_expire = 5 * time.Minute

type Mcp_oauth_client struct {
	Name          string   `json:"client_name"`
	Redirect_uris []string `json:"redirect_uris"`
}

type Mcp_oauth_request struct {
	Client       Mcp_oauth_client
	Client_id    string
	Redirect_uri string
	Challenge    string
	State        string
}

type mcp_oauth_code struct {
	Request Mcp_oauth_request
	User_id string
	Expire  time.Time
}

var mcp_oauth_code_mutex sync.Mutex
var mcp_oauth_code_map = map[string]mcp_oauth_code{}

func Mcp_oauth_loopback(address *url.URL) bool {
	return address.Scheme == "http" && (address.Hostname() == "localhost" || address.Hostname() == "127.0.0.1" || address.Hostname() == "::1")
}

func Mcp_oauth_redirect_valid(redirect_uri string) bool {
	address, err := url.Parse(redirect_uri)
	return err == nil && address.Hostname() != "" && address.User == nil && !strings.Contains(redirect_uri, "#") &&
		(address.Scheme == "https" || Mcp_oauth_loopback(address))
}

func Mcp_oauth_redirect_match(registered string, requested string) bool {
	if registered == requested {
		return true
	}
	left, left_err := url.Parse(registered)
	right, right_err := url.Parse(requested)
	return left_err == nil && right_err == nil && Mcp_oauth_loopback(left) && Mcp_oauth_loopback(right) &&
		left.Hostname() == right.Hostname() && left.EscapedPath() == right.EscapedPath() && left.RawQuery == right.RawQuery
}

func Mcp_oauth_client_valid(client Mcp_oauth_client) bool {
	size := 0
	for _, redirect_uri := range client.Redirect_uris {
		if !Mcp_oauth_redirect_valid(redirect_uri) {
			return false
		}
		size += len(redirect_uri)
	}
	return size > 0 && size <= 1500
}

func Mcp_oauth_client_parse(client_id string) (Mcp_oauth_client, bool) {
	client := Mcp_oauth_client{}
	data, err := base64.RawURLEncoding.DecodeString(client_id)
	if err != nil || stdjson.Unmarshal(data, &client) != nil || !Mcp_oauth_client_valid(client) {
		return client, false
	}
	client.Name = tool.Bot_key_clean_label(client.Name)
	return client, client.Name != ""
}

func Api_mcp_oauth_metadata(base_url string) map[string]any {
	return map[string]any{
		"issuer":                                base_url,
		"authorization_endpoint":                base_url + tool.Mcp_oauth_path + "authorize",
		"token_endpoint":                        base_url + tool.Mcp_oauth_path + "token",
		"registration_endpoint":                 base_url + tool.Mcp_oauth_path + "register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	}
}

func Api_mcp_oauth_resource(base_url string) map[string]any {
	return map[string]any{
		"resource":                 base_url + tool.Mcp_path,
		"authorization_servers":    []string{base_url},
		"bearer_methods_supported": []string{"header"},
	}
}

func Api_mcp_oauth_register(body []byte) (map[string]any, string) {
	client := Mcp_oauth_client{}
	if stdjson.Unmarshal(body, &client) != nil {
		return nil, "invalid_client_metadata"
	}
	if !Mcp_oauth_client_valid(client) {
		return nil, "invalid_redirect_uri"
	}
	client.Name = tool.Bot_key_clean_label(client.Name)
	if client.Name == "" {
		client.Name = "MCP"
	}
	data, err := stdjson.Marshal(client)
	if err != nil {
		return nil, "invalid_client_metadata"
	}
	return map[string]any{
		"client_id":                  base64.RawURLEncoding.EncodeToString(data),
		"client_id_issued_at":        time.Now().Unix(),
		"client_name":                client.Name,
		"redirect_uris":              client.Redirect_uris,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}, ""
}

func Mcp_oauth_resource_valid(base_url string, values url.Values) bool {
	resource := strings.TrimSuffix(values.Get("resource"), "/")
	return resource == "" || strings.EqualFold(resource, base_url+tool.Mcp_path)
}

func Mcp_oauth_request_parse(base_url string, values url.Values) (Mcp_oauth_request, string, bool) {
	request := Mcp_oauth_request{
		Client_id:    values.Get("client_id"),
		Redirect_uri: values.Get("redirect_uri"),
		Challenge:    values.Get("code_challenge"),
		State:        values.Get("state"),
	}
	client, valid := Mcp_oauth_client_parse(request.Client_id)
	if !valid {
		return request, "", false
	}
	request.Client = client
	valid = false
	for _, redirect_uri := range client.Redirect_uris {
		valid = valid || Mcp_oauth_redirect_match(redirect_uri, request.Redirect_uri)
	}
	if !valid {
		return request, "", false
	}

	switch {
	case values.Get("response_type") != "code":
		return request, "unsupported_response_type", true
	case len(request.Challenge) != 43 || values.Get("code_challenge_method") != "S256":
		return request, "invalid_request", true
	case !Mcp_oauth_resource_valid(base_url, values):
		return request, "invalid_target", true
	}
	return request, "", true
}

func Mcp_oauth_redirect(request Mcp_oauth_request, name string, value string) string {
	address, err := url.Parse(request.Redirect_uri)
	if err != nil {
		return "/"
	}
	query := address.Query()
	query.Set(name, value)
	if request.State != "" {
		query.Set("state", request.State)
	}
	address.RawQuery = query.Encode()
	return address.String()
}

func Mcp_oauth_code_add(user_id string, request Mcp_oauth_request, now time.Time) string {
	mcp_oauth_code_mutex.Lock()
	defer mcp_oauth_code_mutex.Unlock()

	for code, data := range mcp_oauth_code_map {
		if !now.Before(data.Expire) {
			delete(mcp_oauth_code_map, code)
		}
	}
	code := tool.Get_random_key(48)
	mcp_oauth_code_map[code] = mcp_oauth_code{Request: request, User_id: user_id, Expire: now.Add(mcp_oauth_code_expire)}
	return code
}

func Mcp_oauth_code_take(code string, now time.Time) (mcp_oauth_code, bool) {
	mcp_oauth_code_mutex.Lock()
	defer mcp_oauth_code_mutex.Unlock()

	data, exists := mcp_oauth_code_map[code]
	delete(mcp_oauth_code_map, code)
	return data, exists && now.Before(data.Expire)
}

func Api_mcp_oauth_token(base_url string, values url.Values, now time.Time) (map[string]any, string) {
	if !Mcp_oauth_resource_valid(base_url, values) {
		return nil, "invalid_target"
	}

	db := tool.DB_connect()
	defer tool.DB_close(db)

	access, refresh, valid := "", "", false
	client_id := values.Get("client_id")
	switch values.Get("grant_type") {
	case "authorization_code":
		code, exists := Mcp_oauth_code_take(values.Get("code"), now)
		sum := sha256.Sum256([]byte(values.Get("code_verifier")))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])
		if !exists || code.Request.Client_id != client_id || code.Request.Redirect_uri != values.Get("redirect_uri") ||
			subtle.ConstantTimeCompare([]byte(challenge), []byte(code.Request.Challenge)) != 1 {
			return nil, "invalid_grant"
		}
		access, refresh, valid = tool.Mcp_oauth_make(db, code.User_id, client_id, code.Request.Client.Name, now)
	case "refresh_token":
		access, refresh, valid = tool.Mcp_oauth_refresh(db, values.Get("refresh_token"), client_id, now)
	default:
		return nil, "unsupported_grant_type"
	}
	if !valid {
		return nil, "invalid_grant"
	}
	return map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(tool.Mcp_oauth_access_time / time.Second),
		"refresh_token": refresh,
	}, ""
}
