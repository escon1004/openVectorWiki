package main

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"opennamu/route"
	"opennamu/route/tool"

	"github.com/gin-gonic/gin"
)

const mcp_max_body_size = 8 << 20

func Mcp_base_url(c *gin.Context) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" || strings.HasPrefix(tool.Get_domain(db, true), "https://") {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

func Register_mcp_routes(r *gin.Engine) {
	handle := func(c *gin.Context) {
		if !route.Mcp_enabled() {
			c.Status(http.StatusNotFound)
			return
		}
		if _, exists := c.Get(tool.Bot_identity_context_key); !exists && c.FullPath() != tool.Mcp_guest_path {
			c.Header("WWW-Authenticate", `Bearer resource_metadata="`+Mcp_base_url(c)+"/.well-known/oauth-protected-resource"+tool.Mcp_path+`"`)
			c.JSON(http.StatusUnauthorized, route.Mcp_response_error(nil, -32001, "Authorization required"))
			return
		}

		config := Make_route_config(c)
		if allowed, retry_after := route.Mcp_rate_check(config, false); !allowed {
			c.Header("Retry-After", strconv.Itoa(retry_after))
			c.JSON(http.StatusTooManyRequests, route.Mcp_response_error(nil, -32002, "Rate limit exceeded; retry after "+strconv.Itoa(retry_after)+" seconds"))
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, mcp_max_body_size))
		if err != nil {
			c.JSON(http.StatusRequestEntityTooLarge, route.Mcp_response_error(nil, -32600, "Request is too large"))
			return
		}
		response := route.Api_mcp(config, Mcp_base_url(c), body, c.GetBool(tool.Bot_read_only_context_key))
		if response == nil {
			c.Status(http.StatusAccepted)
			return
		}
		c.JSON(http.StatusOK, response)
	}
	r.POST(tool.Mcp_path, handle)
	r.POST(tool.Mcp_guest_path, handle)
	r.PUT(tool.Mcp_upload_path+":token", func(c *gin.Context) {
		result, err := route.Api_mcp_upload(Make_route_config(c), c.Param("token"), c.Request.Body)
		if err != nil {
			c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, result)
	})
	not_allowed := func(c *gin.Context) {
		c.Header("Allow", http.MethodPost)
		c.Status(http.StatusMethodNotAllowed)
	}
	r.GET(tool.Mcp_path, not_allowed)
	r.GET(tool.Mcp_guest_path, not_allowed)
}
