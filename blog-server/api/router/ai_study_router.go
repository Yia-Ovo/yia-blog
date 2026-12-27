package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"
	"github.com/gin-gonic/gin"
)

func (r *Router) aiStudyRouter(v1 *gin.RouterGroup) {
	if r.c.AIApp == nil {
		return
	}
	h := handler.NewAIHandler(r.c.AIApp)
	admin := v1.Group("/admin/ai", middleware.DefaultAdminAuth(), middleware.AdminSuperAuth())
	admin.GET("/study", h.Study)
	admin.GET("/study/history", h.StudyHistory)
	admin.POST("/study/save", h.SaveStudy)
	device := v1.Group("/device/ai")
	device.GET("/study", h.DeviceStudy)
	device.GET("/study/history", h.DeviceStudyHistory)
	device.POST("/study/save", h.DeviceSaveStudy)
	device.POST("/study/turn", h.DeviceStudyTurn)
}
