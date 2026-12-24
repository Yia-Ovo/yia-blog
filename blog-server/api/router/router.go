package router

import (
	"blog-server/config"
	"blog-server/ioc"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Router 负责装配 /api/blog/v1 路由分组，唯一依赖为 *ioc.Container。
type Router struct {
	FullPPROF bool
	rootPath  string
	conf      *config.GlobalConfig
	c         *ioc.Container
	checkFunc func() error
}

// NewRouter 构造 HTTP 路由装配器。
func NewRouter(
	conf *config.GlobalConfig,
	c *ioc.Container,
	checkFunc func() error,
) *Router {
	return &Router{
		FullPPROF: conf.Server.EnablePprof,
		rootPath:  "/api/blog",
		conf:      conf,
		c:         c,
		checkFunc: checkFunc,
	}
}

func (r *Router) checkServer() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if err := r.checkFunc(); err != nil {
			ctx.JSON(500, gin.H{"message": err.Error()})
			return
		}
		ctx.JSON(http.StatusOK, gin.H{})
	}
}

// Register 挂载健康检查、按需本机 pprof 与全部分业务模块路由。
func (r *Router) Register(engine *gin.Engine) {
	if r.conf.Server.EnablePprof && r.conf.Server.AllowsLocalPprof() {
		SetupPprof(engine, "/debug/pprof")
	}
	engine.Any("/ping", r.checkServer())

	root := engine.Group(r.rootPath)
	r.route(root)
}

func (r *Router) route(rg *gin.RouterGroup) {
	v1 := rg.Group("/v1")
	{
		r.userRouter(v1)
		r.adminRouter(v1)
		r.categoryRouter(v1)
		r.articleRouter(v1)
		r.commentRouter(v1)
		r.appearanceRouter(v1)
		r.weatherRouter(v1)
		r.quoteRouter(v1)
		r.newsRouter(v1)
		r.avatarRouter(v1)
		r.aiRouter(v1)
		r.trafficRouter(v1)
	}
}
