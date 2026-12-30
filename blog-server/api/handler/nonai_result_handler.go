package handler

import (
	apiConvert "blog-server/api/convert"
	"blog-server/common"
	"blog-server/common/gin/response"
	"github.com/gin-gonic/gin"
)

// writeNonAIResult 在HTTP边界完成用例结果到DTO的投影，错误信封保持统一。
func writeNonAIResult(c *gin.Context, data interface{}, errno common.Errno) {
	if object, ok := data.(gin.H); ok {
		data = map[string]interface{}(object)
	}
	response.WriteResp(c, apiConvert.NonAIResultToDTO(data), errno)
}
