package route

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"opennamu/route/tool"

	"github.com/gin-gonic/gin"
)

const addon_page_policy = "sandbox allow-scripts allow-forms allow-modals allow-downloads allow-popups allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation"

var addon_request_header_list = []string{"Accept", "Accept-Encoding", "Accept-Language", "Content-Type", "Content-Length", "If-Modified-Since", "If-None-Match", "Range", "User-Agent"}

func Addon_proxy(c *gin.Context) {
	runner_url, runner_key, exists := tool.Addon_runner()
	target, err := url.Parse(runner_url)
	name := c.Param("name")
	if !exists || err != nil || !tool.Addon_name_valid(name) {
		c.Status(http.StatusNotFound)
		return
	}

	if c.Param("path") == "/" && c.GetHeader("Sec-Fetch-Dest") == "document" {
		c.Redirect(http.StatusFound, tool.Addon_path+name)
		return
	}

	proxy := httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			path := "/run/" + name + c.Param("path")
			request.Out.URL.Path = path
			request.Out.URL.RawPath = ""
			if escaped_path, found := strings.CutPrefix(request.In.URL.EscapedPath(), tool.Addon_path+name); found {
				request.Out.URL.RawPath = "/run/" + name + escaped_path
			}
			header := http.Header{}
			for _, header_name := range addon_request_header_list {
				if values := request.In.Header.Values(header_name); len(values) > 0 {
					header[header_name] = values
				}
			}
			header.Set(tool.Addon_key_header, runner_key)
			request.Out.Header = header
		},
		ModifyResponse: func(response *http.Response) error {
			for _, header_name := range []string{"Set-Cookie", "Clear-Site-Data", "Service-Worker-Allowed", "Strict-Transport-Security", "Access-Control-Allow-Credentials"} {
				response.Header.Del(header_name)
			}
			response.Header.Set("Content-Security-Policy", addon_page_policy)
			response.Header.Set("X-Content-Type-Options", "nosniff")
			response.Header.Set("Access-Control-Allow-Origin", "*")
			return nil
		},
		ErrorHandler: func(writer http.ResponseWriter, _ *http.Request, err error) {
			log.Printf("addon %s: %v", name, err)
			writer.WriteHeader(http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}
