package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// internalError 返回 500 通用错误。err 只通过 c.Error 记录到请求日志
// （Logging middleware 会输出 c.Errors），不回传客户端——数据库错误可能
// 包含 SQL 语句、约束名、连接信息，原样返回会向任何能访问端口的调用方
// 暴露数据库结构。
func internalError(c *gin.Context, message string, err error) {
	if err != nil {
		c.Error(err)
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": message})
}
