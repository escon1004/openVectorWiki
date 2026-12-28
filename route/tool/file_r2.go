package tool

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const r2_region = "auto"
const r2_blob_prefix = "r2:"

var r2_bucket_regex = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
var r2_error_code_regex = regexp.MustCompile(`<Code>([A-Za-z0-9]+)</Code>`)
var r2_client = R2_client_make()

type R2_config struct {
	Endpoint   string
	Bucket     string
	Access_key string
	Secret_key string
}

type R2_object struct {
	Key  string
	Size int64
	Etag string
}

func R2_client_make() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{
		Timeout:   30 * time.Minute,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func R2_endpoint_parse(endpoint string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	return parsed.Scheme + "://" + parsed.Host, true
}

func (config R2_config) Valid() bool {
	_, endpoint_valid := R2_endpoint_parse(config.Endpoint)
	return endpoint_valid && r2_bucket_regex.MatchString(config.Bucket) && config.Access_key != "" && config.Secret_key != ""
}

func R2_config_load(db *sql.DB) (R2_config, error) {
	value := func(name string) string {
		if env_value := File_setting_env(name); env_value != "" {
			return env_value
		}
		return strings.TrimSpace(Get_setting_value_exact(db, name, "", ""))
	}
	config := R2_config{
		Endpoint:   value("r2_endpoint"),
		Bucket:     value("r2_bucket"),
		Access_key: value("r2_access_key_id"),
		Secret_key: value("r2_secret_access_key"),
	}
	if !config.Valid() {
		return config, errors.New("r2 is not configured")
	}
	config.Endpoint, _ = R2_endpoint_parse(config.Endpoint)
	return config, nil
}

func R2_hmac(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func (config R2_config) Sign(request *http.Request, payload_hash string, now time.Time) {
	time_text := now.UTC().Format("20060102T150405Z")
	date_text := time_text[:8]
	scope := date_text + "/" + r2_region + "/s3/aws4_request"
	signed_headers := "host;x-amz-content-sha256;x-amz-date"
	canonical_request := strings.Join([]string{
		request.Method,
		request.URL.EscapedPath(),
		"",
		"host:" + request.URL.Host,
		"x-amz-content-sha256:" + payload_hash,
		"x-amz-date:" + time_text,
		"",
		signed_headers,
		payload_hash,
	}, "\n")
	request_hash := sha256.Sum256([]byte(canonical_request))
	string_to_sign := strings.Join([]string{"AWS4-HMAC-SHA256", time_text, scope, hex.EncodeToString(request_hash[:])}, "\n")

	signing_key := R2_hmac([]byte("AWS4"+config.Secret_key), date_text)
	for _, part := range []string{r2_region, "s3", "aws4_request"} {
		signing_key = R2_hmac(signing_key, part)
	}
	request.Header.Set("X-Amz-Content-Sha256", payload_hash)
	request.Header.Set("X-Amz-Date", time_text)
	request.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+config.Access_key+"/"+scope+", SignedHeaders="+signed_headers+", Signature="+hex.EncodeToString(R2_hmac(signing_key, string_to_sign)))
}

func (config R2_config) Request(method string, key string, body io.Reader, size int64, payload_hash string, offset int64) (*http.Response, error) {
	request, err := http.NewRequest(method, config.Endpoint+"/"+config.Bucket+"/"+key, body)
	if err != nil {
		return nil, err
	}
	request.ContentLength = size
	if offset > 0 {
		request.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	config.Sign(request, payload_hash, time.Now())

	response, err := r2_client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
		error_code := ""
		if match := r2_error_code_regex.FindSubmatch(message); match != nil {
			error_code = string(match[1])
		}
		return nil, fmt.Errorf("r2 %s status: %s %s", method, response.Status, error_code)
	}
	if offset > 0 && response.StatusCode != http.StatusPartialContent {
		_ = response.Body.Close()
		return nil, errors.New("r2 ignored the requested range")
	}
	return response, nil
}

func (config R2_config) Upload(extension string, reader io.Reader, max_bytes int64) (R2_object, error) {
	object := R2_object{}
	temp_file, err := os.CreateTemp("", "opennamu-r2-*")
	if err != nil {
		return object, err
	}
	defer os.Remove(temp_file.Name())
	defer temp_file.Close()

	hasher := sha256.New()
	object.Size, err = io.Copy(io.MultiWriter(temp_file, hasher), io.LimitReader(reader, max_bytes+1))
	if err != nil {
		return object, err
	}
	if object.Size == 0 {
		return object, File_blob_err_empty
	}
	if object.Size > max_bytes {
		return object, File_blob_err_too_large
	}
	if _, err := temp_file.Seek(0, io.SeekStart); err != nil {
		return object, err
	}

	object.Etag = hex.EncodeToString(hasher.Sum(nil))
	object.Key = "files/" + Get_random_key(40) + "." + url.PathEscape(extension)
	response, err := config.Request(http.MethodPut, object.Key, io.NopCloser(temp_file), object.Size, object.Etag, 0)
	if err != nil {
		return object, err
	}
	return object, response.Body.Close()
}

func (config R2_config) Delete(key string) error {
	empty_hash := sha256.Sum256(nil)
	response, err := config.Request(http.MethodDelete, key, nil, 0, hex.EncodeToString(empty_hash[:]), 0)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func (config R2_config) Open(key string, offset int64) (io.ReadCloser, error) {
	empty_hash := sha256.Sum256(nil)
	response, err := config.Request(http.MethodGet, key, nil, 0, hex.EncodeToString(empty_hash[:]), offset)
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}

func File_blob_put_r2(runner DB_runner, doc_name string, object R2_object) {
	Exec_DB_internal(
		runner,
		"insert into file_blob (doc_name, chunk_no, data, blob_size, blob_etag) values (?, '00000000', ?, ?, ?)",
		doc_name,
		r2_blob_prefix+object.Key,
		strconv.FormatInt(object.Size, 10),
		object.Etag,
	)
}

func File_blob_r2_key(runner DB_runner, doc_name string) string {
	data := ""
	Query_row_DB(
		runner,
		"select data from file_blob where doc_name = ? and chunk_no = '00000000' and data like 'r2:%'",
		[]any{&data},
		doc_name,
	)
	return strings.TrimPrefix(data, r2_blob_prefix)
}

func R2_delete_file(db *sql.DB, key string) error {
	if key == "" {
		return nil
	}
	config, err := R2_config_load(db)
	if err != nil {
		return err
	}
	return config.Delete(key)
}
