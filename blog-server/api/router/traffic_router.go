package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"

	"github.com/gin-gonic/gin"
)

func (r *Router) trafficRouter(v1 *gin.RouterGroup) {
	if r.c.TrafficApp == nil {
		return
	}
	h := handler.NewTrafficHandler(r.c.TrafficApp)
	v1.GET("/traffic/summary", h.PublicSummary)

	adminTraffic := v1.Group("/admin/traffic", middleware.DefaultAdminAuth())
	adminTraffic.GET("/metrics", h.AdminMetrics)
}
