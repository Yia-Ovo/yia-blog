package middleware

import (
	"blog-server/config"
	"bufio"
	"compress/gzip"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// gzipBufferLimit 限制阈值判断的内存；更大的配置阈值直接透传，不提前压缩。
const gzipBufferLimit = 64 * 1024

// CustomGzipMiddleware 在正文开始后判断类型，按客户端协商和实际长度压缩。
func CustomGzipMiddleware(conf *config.GlobalConfig) gin.HandlerFunc {
	if conf == nil || !conf.Gin.Gzip.EnableGzip {
		return func(c *gin.Context) { c.Next() }
	}
	minSize := max(conf.Gin.Gzip.MinSize, 0)
	excluded := append([]string(nil), conf.Gin.Gzip.GzipExcludeTypes...)
	return func(c *gin.Context) {
		request := c.Request
		if request.Method == http.MethodHead || request.Header.Get("Range") != "" || request.Header.Get("If-Range") != "" || request.Header.Get("Upgrade") != "" || headerHasToken(request.Header.Values("Connection"), "upgrade") {
			c.Next()
			return
		}
		previous := c.Writer
		writer := &conditionalGzipWriter{
			ResponseWriter: previous,
			allowed:        acceptsGzip(request.Header.Values("Accept-Encoding")),
			minSize:        minSize,
			excluded:       excluded,
		}
		c.Writer = writer
		completed := false
		defer func() {
			if completed {
				writer.finish()
			} else if writer.gzip != nil {
				_ = writer.gzip.Close()
			}
			c.Writer = previous
		}()
		c.Next()
		completed = true
	}
}

// acceptsGzip 显式 gzip 优先于通配符；重复声明采用较低权重，避免绕过拒绝值。
func acceptsGzip(values []string) bool {
	explicit, wildcard := -1.0, -1.0
	for _, value := range values {
		for _, entry := range strings.Split(value, ",") {
			parts := strings.Split(entry, ";")
			encoding := strings.ToLower(strings.TrimSpace(parts[0]))
			if encoding != "gzip" && encoding != "*" {
				continue
			}
			quality, seenQuality := 1.0, false
			for _, parameter := range parts[1:] {
				key, raw, found := strings.Cut(strings.TrimSpace(parameter), "=")
				if !strings.EqualFold(strings.TrimSpace(key), "q") {
					continue
				}
				if !found || seenQuality {
					quality = 0
					break
				}
				seenQuality = true
				quality = encodingQuality(strings.TrimSpace(raw))
			}
			target := &explicit
			if encoding == "*" {
				target = &wildcard
			}
			if *target < 0 || quality < *target {
				*target = quality
			}
		}
	}
	if explicit >= 0 {
		return explicit > 0
	}
	return wildcard > 0
}

func encodingQuality(value string) float64 {
	if value == "0" || value == "1" {
		quality, _ := strconv.ParseFloat(value, 64)
		return quality
	}
	if len(value) < 2 || len(value) > 5 || (value[0] != '0' && value[0] != '1') || value[1] != '.' {
		return 0
	}
	for _, digit := range value[2:] {
		if digit < '0' || digit > '9' || (value[0] == '1' && digit != '0') {
			return 0
		}
	}
	quality, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	return quality
}

func headerHasToken(values []string, token string) bool {
	for _, value := range values {
		for _, item := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(item), token) {
				return true
			}
		}
	}
	return false
}

type conditionalGzipWriter struct {
	gin.ResponseWriter
	allowed  bool
	minSize  int
	excluded []string
	started  bool
	checked  bool
	decided  bool
	buffer   []byte
	gzip     *gzip.Writer
	writeErr error
}

func (w *conditionalGzipWriter) canTransform() bool {
	status, header := w.Status(), w.Header()
	return !(status < 200 || status == http.StatusNoContent || status == http.StatusResetContent || status == http.StatusNotModified || status == http.StatusPartialContent || status >= 400 || header.Get("Content-Encoding") != "" || header.Get("Content-Range") != "" || headerHasToken(header.Values("Cache-Control"), "no-transform"))
}

func (w *conditionalGzipWriter) check(data []byte) bool {
	w.checked = true
	if !w.canTransform() {
		return false
	}
	header := w.Header()
	contentType := header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(data)
		header.Set("Content-Type", contentType)
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	mediaType = strings.ToLower(mediaType)
	// 原文件下载和实时事件保持原始字节及刷新语义。
	if mediaType == "application/octet-stream" || mediaType == "text/event-stream" {
		return false
	}
	for _, excluded := range w.excluded {
		excluded = strings.ToLower(strings.TrimSpace(excluded))
		if strings.HasSuffix(excluded, "*") {
			if strings.HasPrefix(mediaType, strings.TrimSuffix(excluded, "*")) {
				return false
			}
		} else if mediaType == excluded {
			return false
		}
	}
	if !headerHasToken(header.Values("Vary"), "*") && !headerHasToken(header.Values("Vary"), "Accept-Encoding") {
		header.Add("Vary", "Accept-Encoding")
	}
	return true
}

func (w *conditionalGzipWriter) appendPending(data []byte) {
	if w.buffer == nil {
		w.buffer = make([]byte, 0, max(w.minSize, 512))
	}
	w.buffer = append(w.buffer, data...)
}

func (w *conditionalGzipWriter) startCompression() {
	w.decided = true
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Encoding", "gzip")
	if etag := w.Header().Get("ETag"); strings.HasPrefix(etag, `"`) {
		w.Header().Set("ETag", "W/"+etag)
	}
	w.gzip = gzip.NewWriter(w.ResponseWriter)
	if len(w.buffer) > 0 {
		_, w.writeErr = w.gzip.Write(w.buffer)
		w.buffer = nil
	}
}

func (w *conditionalGzipWriter) Write(data []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	if len(data) == 0 {
		return 0, nil
	}
	if !w.checked && !w.decided {
		// 未声明类型时先收集至多 512 字节，避免把分段 PNG 的首字节误判为文本。
		if w.Header().Get("Content-Type") == "" && w.allowed && w.minSize <= gzipBufferLimit && w.canTransform() && len(w.buffer)+len(data) < 512 {
			w.started = true
			w.appendPending(data)
			return len(data), nil
		}
		sample := data
		if len(w.buffer) > 0 {
			sample = make([]byte, min(512, len(w.buffer)+len(data)))
			n := copy(sample, w.buffer)
			copy(sample[n:], data)
		}
		if !w.check(sample) || !w.allowed || w.minSize > gzipBufferLimit {
			w.passThrough()
		}
		if w.writeErr != nil {
			return 0, w.writeErr
		}
	}
	w.started = true
	if w.decided {
		if w.gzip != nil {
			return w.gzip.Write(data)
		}
		return w.ResponseWriter.Write(data)
	}
	if len(data) >= w.minSize-len(w.buffer) {
		w.startCompression()
		if w.writeErr != nil {
			return 0, w.writeErr
		}
		return w.gzip.Write(data)
	}
	w.appendPending(data)
	return len(data), nil
}

func (w *conditionalGzipWriter) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

func (w *conditionalGzipWriter) WriteHeader(status int) {
	if !w.Written() {
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *conditionalGzipWriter) Written() bool {
	return w.started || w.ResponseWriter.Written()
}

func (w *conditionalGzipWriter) Size() int {
	if !w.decided && w.started {
		return len(w.buffer)
	}
	return w.ResponseWriter.Size()
}

func (w *conditionalGzipWriter) passThrough() {
	if w.decided {
		return
	}
	w.decided = true
	if len(w.buffer) > 0 {
		_, w.writeErr = w.ResponseWriter.Write(w.buffer)
		w.buffer = nil
	}
}

func (w *conditionalGzipWriter) WriteHeaderNow() {
	w.passThrough()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *conditionalGzipWriter) Flush() {
	if w.gzip != nil {
		w.writeErr = w.gzip.Flush()
	} else {
		w.passThrough()
	}
	w.ResponseWriter.Flush()
}

func (w *conditionalGzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.passThrough()
	if w.writeErr != nil {
		return nil, nil, w.writeErr
	}
	return w.ResponseWriter.Hijack()
}

func (w *conditionalGzipWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *conditionalGzipWriter) finish() {
	if !w.decided && !w.checked && len(w.buffer) > 0 && w.check(w.buffer) && w.allowed && len(w.buffer) >= w.minSize {
		w.startCompression()
	}
	if w.gzip != nil {
		_ = w.gzip.Close()
	} else {
		w.passThrough()
	}
}

var _ gin.ResponseWriter = (*conditionalGzipWriter)(nil)
