package middleware

import (
	"blog-server/common"
	"blog-server/common/gin/response"
	"blog-server/domain/do"
	domainRepo "blog-server/domain/repo"
	"blog-server/ioc"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// TrafficMiddleware 在热路径上完成：1) 并发舱壁快速失败 2) 分片 IP 令牌桶限流 3) 无锁滑动窗流量采集。
// 当容器或监控仓储未初始化时透明放行，不影响精简测试引擎。
func TrafficMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if ioc.AppContainer == nil || ioc.AppContainer.TrafficMonitor == nil {
			c.Next()
			return
		}
		TrafficMiddlewareWith(ioc.AppContainer.TrafficMonitor, ioc.AppContainer.TrafficGuard)(c)
	}
}

// TrafficMiddlewareWith 允许独立注入监控与门控仓储，便于并发压测和单测隔离验证。
func TrafficMiddlewareWith(monitor domainRepo.TrafficMonitorRepo, guard domainRepo.TrafficGuardRepo) gin.HandlerFunc {
	return func(c *gin.Context) {
		if monitor == nil {
			c.Next()
			return
		}
		method := c.Request.Method
		path := c.Request.URL.Path
		if method == http.MethodOptions || path == "/ping" {
			c.Next()
			return
		}

		begin := time.Now()
		longLived := isLongLivedStream(c.Request)

		// 1. 并发舱壁：防止上游慢依赖或突刺流量拖垮整个进程。
		var release func()
		if guard != nil && !longLived {
			var ok bool
			release, ok = guard.AcquireInFlight()
			if !ok {
				c.Header("Retry-After", "2")
				response.WriteResp(c, nil, common.Errno{Code: http.StatusTooManyRequests, Msg: "系统当前并发较高，请稍后重试。"})
				c.Abort()
				monitor.Record(do.TrafficSample{
					Method:   method,
					Route:    normalizedRoute(c),
					Status:   http.StatusTooManyRequests,
					Duration: time.Since(begin),
					Shed:     true,
					At:       time.Now(),
				})
				return
			}
			defer release()
		}

		// 2. 分片 IP 令牌桶限流：按客户端地址平抑突刺，不影响正常阅读与后台轮询。
		if guard != nil && !longLived {
			allowed, retryAfter := guard.AllowClient(c.ClientIP(), begin)
			if !allowed {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
				response.WriteResp(c, nil, common.Errno{Code: http.StatusTooManyRequests, Msg: "请求过于频繁，请稍后再试。"})
				c.Abort()
				monitor.Record(do.TrafficSample{
					Method:      method,
					Route:       normalizedRoute(c),
					Status:      http.StatusTooManyRequests,
					Duration:    time.Since(begin),
					RateLimited: true,
					At:          time.Now(),
				})
				return
			}
		}

		monitor.IncInFlight()
		defer func() {
			monitor.DecInFlight()
			status := c.Writer.Status()
			if status == 0 {
				status = http.StatusOK
			}
			monitor.Record(do.TrafficSample{
				Method:   method,
				Route:    normalizedRoute(c),
				Status:   status,
				Duration: time.Since(begin),
				At:       time.Now(),
			})
		}()

		c.Next()
	}
}

func isLongLivedStream(r *http.Request) bool {
	if r == nil {
		return false
	}
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return true
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/event-stream") {
		return true
	}
	return false
}

func normalizedRoute(c *gin.Context) string {
	if full := c.FullPath(); full != "" {
		return full
	}
	return "UNMATCHED"
}
