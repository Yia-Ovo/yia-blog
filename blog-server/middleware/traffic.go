package middleware

import (
	"blog-server/common/consts"
	"blog-server/common/gin/response"
	"blog-server/domain/do"
	domainRepo "blog-server/domain/repo"
	"blog-server/ioc"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// TrafficMiddleware 在热路径上完成：1) 并发舱壁快速失败 2) 分片 IP 令牌桶限流 3) 无锁滑动窗流量采集。
// 当容器或监控仓储未初始化时透明放行，不影响精简测试引擎。
func TrafficMiddleware() gin.HandlerFunc {
	var once sync.Once
	var configured gin.HandlerFunc
	return func(c *gin.Context) {
		if ioc.AppContainer == nil || ioc.AppContainer.TrafficMonitor == nil {
			c.Next()
			return
		}
		// 同一个引擎共享长连接名额，不能每次请求重新创建信号量。
		once.Do(func() {
			configured = TrafficMiddlewareWith(ioc.AppContainer.TrafficMonitor, ioc.AppContainer.TrafficGuard)
		})
		configured(c)
	}
}

// TrafficMiddlewareWith 允许独立注入监控与门控仓储，便于并发压测和单测隔离验证。
func TrafficMiddlewareWith(monitor domainRepo.TrafficMonitorRepo, guard domainRepo.TrafficGuardRepo) gin.HandlerFunc {
	streamSlots := make(chan struct{}, consts.TrafficDefaultMaxStreams)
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
		longLived := isLongLivedStream(c)

		// 1. 并发舱壁：防止上游慢依赖或突刺流量拖垮整个进程。
		var release func()
		if guard != nil {
			var ok bool
			if longLived {
				select {
				case streamSlots <- struct{}{}:
					release, ok = func() { <-streamSlots }, true
				default:
				}
			} else {
				release, ok = guard.AcquireInFlight()
			}
			if !ok {
				c.Header("Retry-After", "2")
				writeTrafficLimit(c, "系统当前并发较高，请稍后重试。")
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
		if guard != nil {
			allowed, retryAfter := guard.AllowClient(c.ClientIP(), begin)
			if !allowed {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
				writeTrafficLimit(c, "请求过于频繁，请稍后再试。")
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

func isLongLivedStream(c *gin.Context) bool {
	if c == nil || c.Request == nil || c.Request.Method != http.MethodGet {
		return false
	}
	// SSE 路由本身返回流，无须依赖客户端可伪造的 Accept；未知路由始终按普通请求门控。
	switch c.FullPath() {
	case "/api/blog/v1/admin/ai/events", "/api/blog/v1/admin/ai/link/events", "/api/blog/v1/device/ai/chat/events":
		return true
	case "/api/blog/v1/device/ai/link/ws":
		if !strings.EqualFold(c.Request.Header.Get("Upgrade"), "websocket") {
			return false
		}
		for _, token := range strings.Split(c.Request.Header.Get("Connection"), ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}
	return false
}

func writeTrafficLimit(c *gin.Context, message string) {
	c.Set(consts.TrafficBizCodeContextKey, http.StatusTooManyRequests)
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusTooManyRequests, response.Resp{Code: http.StatusTooManyRequests, Msg: message})
}

func normalizedRoute(c *gin.Context) string {
	if full := c.FullPath(); full != "" {
		return full
	}
	return "UNMATCHED"
}
