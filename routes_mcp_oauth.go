package main

import (
	"io"
	"net/http"
	"time"

	"opennamu/route"
	"opennamu/route/tool"

	"github.com/gin-gonic/gin"
)

func Mcp_oauth_enabled(c *gin.Context) {
	if !route.Mcp_enabled() {
		c.AbortWithStatus(http.StatusNotFound)
	}
}

func Mcp_oauth_result(c *gin.Context, status int, result map[string]any, error_name string) {
	c.Header("Cache-Control", "no-store")
	if error_name != "" {
		c.JSON(http.StatusBadRequest, map[string]string{"error": error_name})
		return
	}
	c.JSON(status, result)
}

func Register_mcp_oauth_routes(r *gin.Engine) {
	resource := func(c *gin.Context) {
		c.JSON(http.StatusOK, route.Api_mcp_oauth_resource(Mcp_base_url(c)))
	}
	r.GET("/.well-known/oauth-protected-resource", Mcp_oauth_enabled, resource)
	r.GET("/.well-known/oauth-protected-resource"+tool.Mcp_path, Mcp_oauth_enabled, resource)
	r.GET("/.well-known/oauth-authorization-server", Mcp_oauth_enabled, func(c *gin.Context) {
		c.JSON(http.StatusOK, route.Api_mcp_oauth_metadata(Mcp_base_url(c)))
	})
	r.POST(tool.Mcp_oauth_path+"register", Mcp_oauth_enabled, func(c *gin.Context) {
		body, _ := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
		result, error_name := route.Api_mcp_oauth_register(body)
		Mcp_oauth_result(c, http.StatusCreated, result, error_name)
	})
	r.POST(tool.Mcp_oauth_path+"token", Mcp_oauth_enabled, func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		_ = c.Request.ParseForm()
		result, error_name := route.Api_mcp_oauth_token(Mcp_base_url(c), c.Request.PostForm, time.Now())
		Mcp_oauth_result(c, http.StatusOK, result, error_name)
	})
	r.GET(tool.Mcp_oauth_path+"authorize", Mcp_oauth_enabled, func(c *gin.Context) {
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(route.View_mcp_oauth_authorize(Make_route_config(c), Mcp_base_url(c), c.Request.URL.Query(), nil)))
	})
	r.POST(tool.Mcp_oauth_path+"authorize", Mcp_oauth_enabled, func(c *gin.Context) {
		_ = c.Request.ParseForm()
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(route.View_mcp_oauth_authorize(Make_route_config(c), Mcp_base_url(c), c.Request.URL.Query(), c.Request.PostForm)))
	})
}
