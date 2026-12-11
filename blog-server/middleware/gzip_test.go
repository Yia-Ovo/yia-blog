package middleware

import (
	"blog-server/config"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func gzipTestConfig(minSize int) *config.GlobalConfig {
	conf := &config.GlobalConfig{}
	conf.Gin.Gzip = config.GzipConfig{EnableGzip: true, MinSize: minSize, GzipExcludeTypes: []string{"image/*", "video/*", "audio/*", "application/zip"}}
	return conf
}

func gzipTestResponse(conf *config.GlobalConfig, method, accept string, headers http.Header, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(CustomGzipMiddleware(conf))
	engine.Any("/probe", handler)
	request := httptest.NewRequest(method, "/probe", nil)
	request.Header = headers.Clone()
	if request.Header == nil {
		request.Header = make(http.Header)
	}
	if accept != "" {
		request.Header.Set("Accept-Encoding", accept)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

func gzipTestBody(t *testing.T, response *httptest.ResponseRecorder) []byte {
	t.Helper()
	if response.Result().Header.Get("Content-Encoding") != "gzip" {
		return response.Body.Bytes()
	}
	reader, err := gzip.NewReader(bytes.NewReader(response.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCustomGzipNegotiationAndImageExclusion(t *testing.T) {
	jsonBody := []byte(fmt.Sprintf(`{"data":"%s"}`, strings.Repeat("a", 4096)))
	pngBody := append([]byte{137, 80, 78, 71, 13, 10, 26, 10}, bytes.Repeat([]byte{65}, 4096)...)
	for _, media := range []struct {
		contentType string
		body        []byte
	}{{"application/json", jsonBody}, {"image/png", pngBody}} {
		for _, accept := range []string{"", "identity", "gzip", "gzip;q=0"} {
			t.Run(media.contentType+"/"+accept, func(t *testing.T) {
				response := gzipTestResponse(gzipTestConfig(1024), http.MethodGet, accept, nil, func(c *gin.Context) {
					c.Data(http.StatusOK, media.contentType, media.body)
				})
				wantEncoding := ""
				if media.contentType == "application/json" && accept == "gzip" {
					wantEncoding = "gzip"
				}
				if got := response.Result().Header.Get("Content-Encoding"); got != wantEncoding {
					t.Fatalf("encoding=%q, want %q", got, wantEncoding)
				}
				if !bytes.Equal(gzipTestBody(t, response), media.body) || response.Result().Header.Get("Content-Type") != media.contentType {
					t.Fatal("body or type changed")
				}
			})
		}
	}
}

func TestCustomGzipAcceptEncodingQuality(t *testing.T) {
	for _, test := range []struct {
		accept string
		gzip   bool
	}{
		{"GZip ; Q=0.5", true}, {"br, gzip;q=1.000", true}, {"*;q=0.7", true},
		{"gzip;q=0, *;q=1", false}, {"*;q=0, gzip;q=0.2", true},
		{"xgzip", false}, {"gzip;q=NaN", false}, {"gzip;q=1.001", false},
		{"gzip;q=0.1234", false}, {"gzip;q=1e0", false}, {"gzip;q=", false},
		{"gzip;q=0.5;q=1", false}, {"gzip;q=1,gzip;q=0", false},
	} {
		t.Run(test.accept, func(t *testing.T) {
			response := gzipTestResponse(gzipTestConfig(1), http.MethodGet, test.accept, nil, func(c *gin.Context) { c.String(http.StatusOK, "quality") })
			if got := response.Result().Header.Get("Content-Encoding") == "gzip"; got != test.gzip {
				t.Fatalf("gzip=%v, want %v", got, test.gzip)
			}
			if string(gzipTestBody(t, response)) != "quality" {
				t.Fatal("quality negotiation changed body")
			}
		})
	}
}

func TestCustomGzipPreservesPrefixAcrossThreshold(t *testing.T) {
	for _, chunks := range [][]string{
		{"prefix-", strings.Repeat("payload", 300)},
		{strings.Repeat("a", 400), strings.Repeat("b", 400), strings.Repeat("c", 224)},
	} {
		response := gzipTestResponse(gzipTestConfig(1024), http.MethodGet, "gzip", nil, func(c *gin.Context) {
			c.Header("Content-Type", "text/plain; charset=utf-8")
			for _, chunk := range chunks {
				if n, err := c.Writer.WriteString(chunk); err != nil || n != len(chunk) {
					t.Fatalf("write=%d, err=%v", n, err)
				}
			}
		})
		if response.Result().Header.Get("Content-Encoding") != "gzip" || string(gzipTestBody(t, response)) != strings.Join(chunks, "") {
			t.Fatal("threshold crossing lost or duplicated a chunk")
		}
	}
}

func TestCustomGzipSmallAndEmptyResponses(t *testing.T) {
	for _, size := range []int{0, 100, 1023, 1024} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			body := strings.Repeat("s", size)
			response := gzipTestResponse(gzipTestConfig(1024), http.MethodGet, "gzip", nil, func(c *gin.Context) {
				c.Header("Content-Length", strconv.Itoa(size))
				c.Data(http.StatusAccepted, "text/plain", []byte(body))
			})
			if response.Code != http.StatusAccepted || string(gzipTestBody(t, response)) != body {
				t.Fatal("small response changed status or body")
			}
			if got := response.Result().Header.Get("Content-Encoding") == "gzip"; got != (size >= 1024) {
				t.Fatal("minimum length not respected")
			}
			if size < 1024 && response.Result().Header.Get("Content-Length") != strconv.Itoa(size) {
				t.Fatal("plain content length changed")
			}
		})
	}
	for _, status := range []int{http.StatusNoContent, http.StatusResetContent, http.StatusNotModified} {
		response := gzipTestResponse(gzipTestConfig(0), http.MethodGet, "gzip", nil, func(c *gin.Context) { c.Status(status) })
		if response.Code != status || response.Body.Len() != 0 || response.Result().Header.Get("Content-Encoding") != "" {
			t.Fatalf("bodyless status %d changed", status)
		}
	}
}

func TestCustomGzipPreservesExistingEncodingAndHeaders(t *testing.T) {
	var encoded bytes.Buffer
	compressor := gzip.NewWriter(&encoded)
	_, _ = compressor.Write([]byte(strings.Repeat("original", 300)))
	_ = compressor.Close()
	for _, encoding := range []string{"gzip", "br"} {
		response := gzipTestResponse(gzipTestConfig(1), http.MethodGet, "gzip", nil, func(c *gin.Context) {
			c.Header("Content-Encoding", encoding)
			c.Header("Content-Length", strconv.Itoa(encoded.Len()))
			c.Header("Vary", "Origin")
			c.Header("ETag", `"encoded"`)
			c.Data(http.StatusOK, "application/json", encoded.Bytes())
		})
		if !bytes.Equal(response.Body.Bytes(), encoded.Bytes()) || response.Result().Header.Get("Content-Encoding") != encoding || response.Result().Header.Get("Vary") != "Origin" || response.Result().Header.Get("ETag") != `"encoded"` || response.Result().Header.Get("Content-Length") != strconv.Itoa(encoded.Len()) {
			t.Fatal("upstream encoding or headers changed")
		}
	}
}

func TestCustomGzipVaryETagAndLength(t *testing.T) {
	for _, vary := range []string{"Origin", "Origin, accept-encoding", "*"} {
		for _, etag := range []string{`"version"`, `W/"version"`} {
			response := gzipTestResponse(gzipTestConfig(100), http.MethodGet, "gzip", nil, func(c *gin.Context) {
				c.Header("Vary", vary)
				c.Header("ETag", etag)
				c.Header("Content-Length", "2000")
				c.String(http.StatusOK, strings.Repeat("v", 2000))
			})
			header := response.Result().Header
			if header.Get("Content-Length") != "" || header.Get("ETag") != `W/"version"` || !headerHasToken(header.Values("Vary"), strings.Split(vary, ",")[0]) {
				t.Fatalf("gzip metadata invalid: %v", header)
			}
			if vary != "*" && !headerHasToken(header.Values("Vary"), "Accept-Encoding") {
				t.Fatal("missing encoding cache key")
			}
			if string(gzipTestBody(t, response)) != strings.Repeat("v", 2000) {
				t.Fatal("metadata handling changed body")
			}
		}
	}
	response := gzipTestResponse(gzipTestConfig(1), http.MethodGet, "identity", nil, func(c *gin.Context) { c.String(http.StatusOK, "plain") })
	if !headerHasToken(response.Result().Header.Values("Vary"), "Accept-Encoding") {
		t.Fatal("identity variant lacks encoding cache key")
	}
}

func TestCustomGzipFlushAndExplicitHeaderCommit(t *testing.T) {
	for _, mode := range []string{"flush-before", "flush-buffer", "header-buffer", "flush-gzip"} {
		t.Run(mode, func(t *testing.T) {
			prefix, suffix := "prefix-", strings.Repeat("suffix", 400)
			response := gzipTestResponse(gzipTestConfig(1024), http.MethodGet, "gzip", nil, func(c *gin.Context) {
				c.Header("Content-Type", "text/plain")
				if mode == "flush-before" {
					c.Writer.Flush()
				}
				if mode == "flush-gzip" {
					prefix = strings.Repeat(prefix, 200)
				}
				_, _ = c.Writer.WriteString(prefix)
				if mode == "header-buffer" {
					c.Writer.WriteHeaderNow()
				} else {
					c.Writer.Flush()
				}
				if !c.Writer.Written() {
					t.Fatal("flush did not commit response")
				}
				_, _ = c.Writer.WriteString(suffix)
			})
			if got := response.Result().Header.Get("Content-Encoding") == "gzip"; got != (mode == "flush-gzip") {
				t.Fatal("compression changed after early flush")
			}
			if string(gzipTestBody(t, response)) != prefix+suffix || !response.Flushed && mode != "header-buffer" {
				t.Fatal("flush lost data or did not reach underlying writer")
			}
		})
	}
}

func TestCustomGzipRequestAndResponsePassthrough(t *testing.T) {
	for _, test := range []struct {
		name        string
		method      string
		request     http.Header
		response    http.Header
		contentType string
		status      int
	}{
		{"head", http.MethodHead, nil, nil, "text/plain", http.StatusOK},
		{"range", http.MethodGet, http.Header{"Range": {"bytes=0-10"}}, nil, "text/plain", http.StatusOK},
		{"if-range", http.MethodGet, http.Header{"If-Range": {`"version"`}}, nil, "text/plain", http.StatusOK},
		{"upgrade", http.MethodGet, http.Header{"Connection": {"keep-alive, Upgrade"}}, nil, "text/plain", http.StatusOK},
		{"no-transform", http.MethodGet, nil, http.Header{"Cache-Control": {"private, no-transform"}}, "text/plain", http.StatusOK},
		{"content-range", http.MethodGet, nil, http.Header{"Content-Range": {"bytes 0-10/100"}}, "text/plain", http.StatusPartialContent},
		{"binary", http.MethodPost, nil, nil, "application/octet-stream", http.StatusOK},
		{"events", http.MethodGet, nil, nil, "text/event-stream", http.StatusOK},
		{"image-parameters", http.MethodGet, nil, nil, "Image/PNG; charset=utf-8", http.StatusOK},
		{"error", http.MethodGet, nil, nil, "application/json", http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := []byte(strings.Repeat("passthrough", 200))
			response := gzipTestResponse(gzipTestConfig(1), test.method, "gzip", test.request, func(c *gin.Context) {
				for key, values := range test.response {
					c.Writer.Header()[key] = values
				}
				c.Data(test.status, test.contentType, body)
			})
			if response.Result().Header.Get("Content-Encoding") != "" || !bytes.Equal(response.Body.Bytes(), body) || response.Code != test.status {
				t.Fatal("passthrough response transformed")
			}
		})
	}
}

func TestCustomGzipSniffsSplitUnknownType(t *testing.T) {
	for _, body := range [][]byte{
		append([]byte{137, 80, 78, 71, 13, 10, 26, 10}, bytes.Repeat([]byte{65}, 1500)...),
		[]byte(strings.Repeat("known text", 200)),
		[]byte("short text"),
	} {
		response := gzipTestResponse(gzipTestConfig(1), http.MethodGet, "gzip", nil, func(c *gin.Context) {
			_, _ = c.Writer.Write(body[:1])
			_, _ = c.Writer.Write(body[1:])
		})
		wantGzip := !bytes.HasPrefix(body, []byte{137, 80, 78, 71})
		if got := response.Result().Header.Get("Content-Encoding") == "gzip"; got != wantGzip || !bytes.Equal(gzipTestBody(t, response), body) {
			t.Fatal("split type detection changed representation")
		}
	}
}

func TestCustomGzipLargeThresholdStreamsWithoutBuffering(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(CustomGzipMiddleware(gzipTestConfig(1 << 30)))
	recorder := httptest.NewRecorder()
	body := strings.Repeat("bounded", 20000)
	engine.GET("/probe", func(c *gin.Context) {
		c.Header("Content-Type", "text/plain")
		_, _ = c.Writer.WriteString(body)
		if recorder.Body.Len() != len(body) {
			t.Fatal("large threshold retained the first chunk")
		}
		_, _ = c.Writer.WriteString(body)
	})
	request := httptest.NewRequest(http.MethodGet, "/probe", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	engine.ServeHTTP(recorder, request)
	if recorder.Result().Header.Get("Content-Encoding") != "" || recorder.Body.String() != body+body {
		t.Fatal("large threshold changed streaming response")
	}
}

func TestCustomGzipDisabledAndWriterRestoration(t *testing.T) {
	for _, conf := range []*config.GlobalConfig{nil, {}, gzipTestConfig(1)} {
		gin.SetMode(gin.TestMode)
		engine := gin.New()
		engine.Use(func(c *gin.Context) {
			original := c.Writer
			c.Next()
			if c.Writer != original {
				t.Fatal("gzip writer leaked to outer middleware")
			}
		}, CustomGzipMiddleware(conf))
		engine.GET("/probe", func(c *gin.Context) { c.String(http.StatusOK, "restored") })
		request := httptest.NewRequest(http.MethodGet, "/probe", nil)
		request.Header.Set("Accept-Encoding", "gzip")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if string(gzipTestBody(t, response)) != "restored" {
			t.Fatal("writer restoration changed body")
		}
	}
}

func TestCustomGzipPanicBeforeThresholdLeavesRecoveryInControl(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(gin.CustomRecovery(func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }), CustomGzipMiddleware(gzipTestConfig(1024)))
	engine.GET("/probe", func(c *gin.Context) {
		c.Header("Content-Type", "text/plain")
		_, _ = c.Writer.WriteString("unfinished private prefix")
		panic("probe panic")
	})
	request := httptest.NewRequest(http.MethodGet, "/probe", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError || response.Body.Len() != 0 || response.Result().Header.Get("Content-Encoding") != "" {
		t.Fatal("unfinished gzip buffer committed before recovery")
	}
}
