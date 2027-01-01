package main

import (
	"net/http"

	"opennamu/route"
	"opennamu/route/tool"

	"github.com/gin-gonic/gin"
)

func Register_addon_routes(r *gin.Engine) {
	r.GET("/setting/addon", func(c *gin.Context) {
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(route.View_setting_addon(Make_route_config(c))))
	})
	r.POST("/setting/addon", func(c *gin.Context) {
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(route.View_setting_addon_post(Make_route_config(c), Setting_form(c))))
	})
	r.GET("/setting/addon/:name", func(c *gin.Context) {
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(route.View_setting_addon_edit(Make_route_config(c), c.Param("name"))))
	})
	r.POST("/setting/addon/:name", func(c *gin.Context) {
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(route.View_setting_addon_action_post(Make_route_config(c), c.Param("name"), "setting", Setting_form(c))))
	})
	r.POST("/setting/addon/:name/:action", func(c *gin.Context) {
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(route.View_setting_addon_action_post(Make_route_config(c), c.Param("name"), c.Param("action"), Setting_form(c))))
	})
	r.GET(tool.Addon_path+":name", func(c *gin.Context) {
		data := route.View_addon(Make_route_config(c), c.Param("name"))
		if data == "" {
			c.Status(http.StatusNotFound)
			return
		}
		Write_data(c, http.StatusOK, "text/html; charset=utf-8", []byte(data))
	})
	r.Any(tool.Addon_path+":name/*path", route.Addon_proxy)
}
