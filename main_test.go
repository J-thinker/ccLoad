package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 搜索片段应送达处理器，但不能出现在访问日志中。
 * @param t 测试上下文
 */
func TestAccessLoggerHidesChannelSearch(t *testing.T) {
	var logs bytes.Buffer
	router := gin.New()
	router.Use(accessLogger(&logs))
	router.GET("/admin/channels", func(c *gin.Context) {
		if c.Query("search") != "test-secret" {
			t.Error("search did not reach handler")
		}
		c.Status(http.StatusOK)
	})
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/admin/channels?limit=20&search=test-secret", nil))
	if !strings.Contains(logs.String(), "/admin/channels") || strings.Contains(logs.String(), "test-secret") {
		t.Error("expected channel path without search value in access log")
	}
}
