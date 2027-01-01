package tool

import (
	"bytes"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const Addon_path = "/addon/"
const Addon_key_header = "X-Addon-Key"
const addon_menu_interval = 30 * time.Second
const addon_list_timeout = 5 * time.Second
const addon_action_timeout = 10 * time.Minute

var addon_name_regex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
var addon_menu_lock sync.Mutex
var addon_menu_list [][]string
var addon_menu_time time.Time

type Addon_field struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

type Addon struct {
	Name   string        `json:"name"`
	Title  string        `json:"title"`
	Url    string        `json:"url"`
	Commit string        `json:"commit"`
	Status string        `json:"status"`
	Menu   string        `json:"menu"`
	Vector bool          `json:"vector"`
	Shared bool          `json:"shared"`
	Fields []Addon_field `json:"fields"`
}

type Addon_install struct {
	Url    string `json:"url"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

type Addon_list struct {
	Addons   []Addon         `json:"addons"`
	Installs []Addon_install `json:"installs"`
}

func Addon_name_valid(name string) bool {
	return addon_name_regex.MatchString(name)
}

func Addon_runner() (string, string, bool) {
	runner_url := strings.TrimRight(strings.TrimSpace(os.Getenv("NAMU_ADDON_URL")), "/")
	runner_key := strings.TrimSpace(os.Getenv("NAMU_ADDON_KEY"))
	return runner_url, runner_key, runner_url != "" && runner_key != ""
}

func Addon_request(method string, path string, body any, out any, timeout time.Duration) error {
	runner_url, runner_key, exists := Addon_runner()
	if !exists {
		return errors.New("addon runner")
	}

	body_data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequest(method, runner_url+path, bytes.NewReader(body_data))
	if err != nil {
		return errors.New("addon runner")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(Addon_key_header, runner_key)

	client := http.Client{Timeout: timeout}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("addon runner")
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		failure := struct {
			Error string `json:"error"`
		}{}
		_ = json.NewDecoder(response.Body).Decode(&failure)
		return errors.New("addon " + failure.Error)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(response.Body).Decode(out)
}

func Addon_list_load() (Addon_list, error) {
	list := Addon_list{}
	err := Addon_request(http.MethodGet, "/list", nil, &list, addon_list_timeout)
	if err == nil {
		Addon_menu_save(list)
	}
	return list, err
}

func Addon_action(path string, body any) error {
	err := Addon_request(http.MethodPost, path, body, nil, addon_action_timeout)
	_, _ = Addon_list_load()
	return err
}

func Addon_shared_values(db *sql.DB) map[string]string {
	config, exists := Qdrant_config_load(db)
	if !exists {
		return map[string]string{}
	}
	return map[string]string{
		"EMBED_URL":   config.Embedding_url,
		"EMBED_MODEL": config.Embedding_model,
		"EMBED_KEY":   config.Embedding_key,
		"QDRANT_URL":  config.Url,
		"QDRANT_KEY":  config.Api_key,
	}
}

func Addon_menu_save(list Addon_list) {
	menu_list := [][]string{}
	for _, addon := range list.Addons {
		if addon.Status == "running" && addon.Menu != "" && Addon_name_valid(addon.Name) {
			menu_list = append(menu_list, []string{addon.Menu, Addon_path + addon.Name + "/"})
		}
	}

	addon_menu_lock.Lock()
	defer addon_menu_lock.Unlock()
	addon_menu_list = menu_list
	addon_menu_time = time.Now()
}

func Addon_menu() [][]string {
	if _, _, exists := Addon_runner(); !exists {
		return nil
	}

	addon_menu_lock.Lock()
	defer addon_menu_lock.Unlock()
	if time.Since(addon_menu_time) > addon_menu_interval {
		addon_menu_time = time.Now()
		go func() {
			_, _ = Addon_list_load()
		}()
	}
	return addon_menu_list
}
