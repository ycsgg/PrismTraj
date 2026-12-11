package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		// BestSpeed gives ~8-10x compression on JSON/JS/CSS with minimal CPU latency.
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

func acceptsGzip(header string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		enc := part
		qZero := false
		if semi := strings.IndexByte(part, ';'); semi >= 0 {
			enc = strings.TrimSpace(part[:semi])
			params := strings.ToLower(part[semi+1:])
			if strings.Contains(params, "q=0") && !strings.Contains(params, "q=0.") {
				qZero = true
			}
			if strings.Contains(params, "q=0.0") && !strings.Contains(params, "q=0.001") {
				// Reject explicit q=0 / q=0.0 / q=0.00 / q=0.000
				for _, kv := range strings.Split(params, ";") {
					kv = strings.TrimSpace(kv)
					if strings.HasPrefix(kv, "q=") {
						v := strings.TrimPrefix(kv, "q=")
						if v == "0" || v == "0.0" || v == "0.00" || v == "0.000" {
							qZero = true
						} else {
							qZero = false
						}
					}
				}
			}
		}
		if strings.EqualFold(enc, "gzip") && !qZero {
			return true
		}
	}
	return false
}

func isPrecompressedPath(urlPath string) bool {
	switch strings.ToLower(path.Ext(urlPath)) {
	case ".woff2", ".woff", ".zip", ".gz", ".br", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".ico":
		return true
	default:
		return false
	}
}

func isSSEPath(urlPath string) bool {
	return strings.HasSuffix(urlPath, "/events") || strings.HasSuffix(urlPath, "/ai/curate")
}

func isPrecompressedContentType(ct string) bool {
	ct = strings.ToLower(ct)
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	switch ct {
	case "text/event-stream",
		"application/zip",
		"application/gzip",
		"application/x-gzip",
		"font/woff2",
		"font/woff",
		"image/png",
		"image/jpeg",
		"image/webp",
		"image/gif":
		return true
	default:
		return false
	}
}

type gzipResponseWriter struct {
	http.ResponseWriter
	reqPath     string
	wroteHeader bool
	useGzip     bool
	gz          *gzip.Writer
}

func (g *gzipResponseWriter) decide(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	h := g.Header()
	if !hasVaryAcceptEncoding(h.Values("Vary")) {
		h.Add("Vary", "Accept-Encoding")
	}

	skip := status == http.StatusNoContent ||
		status == http.StatusNotModified ||
		(status >= 100 && status < 200) ||
		h.Get("Content-Encoding") != "" ||
		isPrecompressedPath(g.reqPath) ||
		isPrecompressedContentType(h.Get("Content-Type"))

	if !skip {
		h.Del("Content-Length")
		h.Set("Content-Encoding", "gzip")
		gz := gzipWriterPool.Get().(*gzip.Writer)
		gz.Reset(g.ResponseWriter)
		g.gz = gz
		g.useGzip = true
	}
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) WriteHeader(status int) {
	g.decide(status)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(p))
		}
		g.decide(http.StatusOK)
	}
	if g.useGzip {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	if g.useGzip && g.gz != nil {
		_ = g.gz.Flush()
	}
	if fl, ok := g.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func (g *gzipResponseWriter) close() {
	if g.gz != nil {
		_ = g.gz.Close()
		g.gz.Reset(io.Discard)
		gzipWriterPool.Put(g.gz)
		g.gz = nil
	}
}

func hasVaryAcceptEncoding(vals []string) bool {
	for _, v := range vals {
		for _, tok := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "Accept-Encoding") {
				return true
			}
		}
	}
	return false
}

func serveWithGzip(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if r.Method == http.MethodHead || !acceptsGzip(r.Header.Get("Accept-Encoding")) || isPrecompressedPath(r.URL.Path) || isSSEPath(r.URL.Path) {
		next.ServeHTTP(w, r)
		return
	}
	gw := &gzipResponseWriter{
		ResponseWriter: w,
		reqPath:        r.URL.Path,
	}
	defer gw.close()
	next.ServeHTTP(gw, r)
}
