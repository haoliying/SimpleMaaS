package middleware

import (
	"bytes"
	"io"
	"log"
	"time"

	"github.com/gin-gonic/gin"
)

// RequestLogger 请求日志中间件
func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		method := c.Request.Method

		// 读取请求体（用于日志）
		var bodyBytes []byte
		if c.Request.Body != nil {
			bodyBytes, _ = io.ReadAll(c.Request.Body)
			c.Request.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
		}

		c.Next()

		latency := time.Since(start)
		status := c.Writer.Status()

		// 截断 body 避免日志过大
		if len(bodyBytes) > 500 {
			bodyBytes = bodyBytes[:500]
		}

		log.Printf("[%s] %s %s status=%d latency=%v body=%s ip=%s",
			start.Format("2006-01-02 15:04:05"),
			method, path, status, latency.Round(time.Millisecond),
			string(bodyBytes), c.ClientIP())
	}
}
