package main

import (
	"io"
	"net/http"
	"strconv"

	"opennamu/route"
	"opennamu/route/tool"

	"github.com/gin-gonic/gin"
)

const mcp_max_body_size = 8 << 20

func Register_mcp_routes(r *gin.Engine) {
	r.POST(tool.Mcp_path, func(c *gin.Context) {
		if !route.Mcp_enabled() {
			c.Status(http.StatusNotFound)
			return
		}
		if _, exists := c.Get(tool.Bot_identity_context_key); !exists {
			c.Header("WWW-Authenticate", "Bearer")
			c.JSON(http.StatusUnauthorized, route.Mcp_response_error(nil, -32001, "Bot key required"))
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
		response := route.Api_mcp(config, body, c.GetBool(tool.Bot_read_only_context_key))
		if response == nil {
			c.Status(http.StatusAccepted)
			return
		}
		c.JSON(http.StatusOK, response)
	})
	r.GET(tool.Mcp_path, func(c *gin.Context) {
		c.Header("Allow", http.MethodPost)
		c.Status(http.StatusMethodNotAllowed)
	})
}
