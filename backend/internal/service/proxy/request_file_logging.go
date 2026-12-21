package proxy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	loggerutil "github.com/yangshoulai/hydra/internal/service/logger"
)

const maxDebugCaptureBytes int64 = 32 << 20

type captureResponseWriter struct {
	capturedBytes    int64
	captureTruncated bool
	gin.ResponseWriter
	spool         *os.File
	logger        *slog.Logger
	captureFailed bool
}

func (w *captureResponseWriter) capture(p []byte) {
	if w.captureFailed || w.captureTruncated || w.spool == nil {
		return
	}
	left := maxDebugCaptureBytes - w.capturedBytes
	chunk := p
	if int64(len(chunk)) > left {
		chunk = chunk[:left]
		w.captureTruncated = true
	}
	n, err := w.spool.Write(chunk)
	w.capturedBytes += int64(n)
	if err != nil {
		w.captureFailed = true
		w.logger.Warn("客户端响应日志写入中断", slog.String("error", err.Error()))
	}
	if w.captureTruncated {
		_, _ = io.WriteString(w.spool, "\n[调试正文达到 32 MiB 上限，后续内容未采集；正常转发继续]\n")
	}
}
func (w *captureResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if n > 0 {
		w.capture(p[:n])
	}
	return n, err
}
func (w *captureResponseWriter) WriteString(s string) (int, error) {
	n, err := w.ResponseWriter.WriteString(s)
	if n > 0 {
		w.capture([]byte(s[:n]))
	}
	return n, err
}

type bestEffortReadCloser struct {
	capturedBytes    int64
	captureTruncated bool
	source           io.ReadCloser
	spool            *os.File
	logger           *slog.Logger
	captureFailed    bool
	readBytes        int64
	collector        *endpoint.UsageCollector
}

func (r *bestEffortReadCloser) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	r.readBytes += int64(n)
	if n > 0 && r.collector != nil {
		r.collector.Feed(p[:n])
	}
	if n > 0 && r.spool != nil && !r.captureFailed && !r.captureTruncated {
		chunk := p[:n]
		left := maxDebugCaptureBytes - r.capturedBytes
		if int64(len(chunk)) > left {
			chunk = chunk[:left]
			r.captureTruncated = true
		}
		written, writeErr := r.spool.Write(chunk)
		r.capturedBytes += int64(written)
		if writeErr != nil {
			r.captureFailed = true
			r.logger.Warn("渠道流式日志写入中断", slog.String("error", writeErr.Error()))
		}
		if r.captureTruncated {
			_, _ = io.WriteString(r.spool, "\n[调试正文达到 32 MiB 上限，后续内容未采集；正常转发继续]\n")
		}
	}

	return n, err
}

func (r *bestEffortReadCloser) Close() error { return r.source.Close() }

func (ps *ProxyService) captureUpstreamStream(traceID string, num int, body io.ReadCloser, debugMode bool, protocol string) (io.ReadCloser, *endpoint.UsageCollector, func() int64) {
	collector := endpoint.NewUsageCollector(protocol)
	r := &bestEffortReadCloser{source: body, logger: ps.logger, collector: collector}
	if debugMode && ps.attemptLogStore.Dir != "" {
		spool, err := ps.attemptLogStore.OpenSpool(traceID, num, "upstream")
		if err != nil {
			ps.logger.Warn("创建渠道流式日志失败", slog.String("trace_id", traceID), slog.String("error", err.Error()))
		} else {
			r.spool = spool
		}
	}
	return r, collector, func() int64 {
		if r.spool != nil {
			if err := r.spool.Close(); err != nil {
				ps.logger.Warn("关闭渠道流式日志失败", slog.String("error", err.Error()))
			}
		}
		return r.readBytes
	}
}

func writeHeaders(w io.Writer, raw string) {
	if raw == "" {
		_, _ = io.WriteString(w, "（无）\n")
		return
	}
	var parsed map[string][]string
	if json.Unmarshal([]byte(raw), &parsed) == nil {
		formatted, _ := json.MarshalIndent(parsed, "", "  ")
		_, _ = w.Write(formatted)
		_, _ = io.WriteString(w, "\n")
		return
	}
	_, _ = io.WriteString(w, raw+"\n")
}

func writeBody(w io.Writer, body []byte, headers http.Header, endpointType string) {
	if len(body) == 0 {
		_, _ = io.WriteString(w, "（空或未捕获）\n")
		return
	}
	if !utf8.Valid(body) {
		_, _ = fmt.Fprintf(w, "[二进制正文已省略，大小 %d 字节]\n", len(body))
		return
	}
	text := requestBodyForDebugLog(body, headers, endpointType)
	if json.Valid([]byte(text)) {
		var formatted bytes.Buffer
		if json.Indent(&formatted, []byte(text), "", "  ") == nil {
			text = formatted.String()
		}
	}
	_, _ = io.WriteString(w, text)
	if !strings.HasSuffix(text, "\n") {
		_, _ = io.WriteString(w, "\n")
	}
}

// writeRequestFiles 在请求结束时为每次尝试生成独立、可直接阅读的文本日志。
func (ps *ProxyService) writeRequestFiles(c *gin.Context, proxyCtx *ProxyContext, log *models.RequestLog, detail *models.RequestLogDetail) {
	if ps.attemptLogStore.Dir == "" {
		return
	}
	if len(proxyCtx.RequestBody) > 0 {
		if err := ps.attemptLogStore.SaveRequestBody(log.TraceID, proxyCtx.RequestBody); err != nil {
			ps.logger.Warn("保存原始请求体失败", slog.String("trace_id", log.TraceID), slog.String("error", err.Error()))
		}
	}
	attempts := proxyCtx.Attempts
	if len(attempts) == 0 {
		attempts = []*AttemptRecord{{AttemptNum: 0}}
	}
	for i, attempt := range attempts {
		f, err := ps.attemptLogStore.Create(log.TraceID, attempt.AttemptNum)
		if err != nil {
			ps.logger.Warn("写入请求报文日志失败", slog.String("trace_id", log.TraceID), slog.String("error", err.Error()))
			continue
		}
		w := bufio.NewWriterSize(f, 64*1024)
		upstreamCopied := false
		clientCopied := false
		_, _ = fmt.Fprintf(w, "Hydra 请求日志\nTrace ID: %s\n尝试序号: %d\n时间: %s\n处理结果: %s\n\n", log.TraceID, attempt.AttemptNum, log.CreatedAt.Format(time.RFC3339), log.ProcessingStatus)
		_, _ = fmt.Fprintf(w, "=== 客户端请求 ===\n%s %s\n思考程度: %s\n请求头:\n", log.Method, loggerutil.SafeURLValueForLog(c.Request.URL), log.ReasoningEffort)
		writeHeaders(w, detail.RequestHeadersJSON)
		_, _ = io.WriteString(w, "请求体:\n")
		writeBody(w, proxyCtx.RequestBody, proxyCtx.RequestHeaders, log.EndpointType)
		_, _ = fmt.Fprintf(w, "\n=== 渠道请求 ===\n渠道: %s\n模型: %s -> %s\nURL: %s\n请求头:\n", attempt.ChannelName, attempt.Model, attempt.ChannelModel, attempt.UpstreamURL)
		writeHeaders(w, marshalHeaders(sanitizeHeaders(attempt.UpstreamRequestHeaders)))
		_, _ = io.WriteString(w, "请求体:\n")
		writeBody(w, attempt.UpstreamRequestBody, attempt.UpstreamRequestHeaders, log.EndpointType)
		_, _ = fmt.Fprintf(w, "\n=== 渠道响应 ===\nHTTP 状态: %d\n错误: %s\n响应头:\n", attempt.UpstreamStatusCode, attempt.ErrorMessage)
		writeHeaders(w, marshalHeaders(sanitizeHeaders(attempt.UpstreamResponseHeaders)))
		_, _ = io.WriteString(w, "响应体:\n")
		if ok, copyErr := ps.attemptLogStore.CopySpool(w, log.TraceID, attempt.AttemptNum, "upstream"); copyErr != nil {
			ps.logger.Warn("读取渠道流式日志失败", slog.String("error", copyErr.Error()))
		} else if !ok {
			writeBody(w, attempt.UpstreamResponseBody, attempt.UpstreamResponseHeaders, "")
		} else {
			upstreamCopied = true
		}
		if i == len(attempts)-1 {
			_, _ = fmt.Fprintf(w, "\n=== 客户端响应 ===\nHTTP 状态: %d\n响应头:\n", log.StatusCode)
			writeHeaders(w, detail.ResponseHeadersJSON)
			_, _ = io.WriteString(w, "响应体:\n")
			if captured, ok := c.Writer.(*captureResponseWriter); ok {
				if syncErr := captured.spool.Sync(); syncErr != nil {
					ps.logger.Warn("同步客户端响应日志失败", slog.String("error", syncErr.Error()))
				}
			}
			if ok, copyErr := ps.attemptLogStore.CopySpool(w, log.TraceID, 0, "client"); copyErr != nil {
				ps.logger.Warn("读取客户端响应日志失败", slog.String("error", copyErr.Error()))
			} else if !ok {
				writeBody(w, proxyCtx.ResponseBody, c.Writer.Header(), "")
			} else {
				clientCopied = true
			}
		}
		if err := w.Flush(); err != nil {
			ps.logger.Warn("刷新请求报文日志失败", slog.String("trace_id", log.TraceID), slog.String("error", err.Error()))
			_ = f.Close()
			if path, pathErr := ps.attemptLogStore.Path(log.TraceID, attempt.AttemptNum); pathErr == nil {
				_ = os.Remove(path)
			}
			continue
		}
		if err := f.Close(); err != nil {
			ps.logger.Warn("关闭请求报文日志失败", slog.String("error", err.Error()))
			if path, pathErr := ps.attemptLogStore.Path(log.TraceID, attempt.AttemptNum); pathErr == nil {
				_ = os.Remove(path)
			}
			continue
		}
		if upstreamCopied {
			if err := ps.attemptLogStore.RemoveSpool(log.TraceID, attempt.AttemptNum, "upstream"); err != nil {
				ps.logger.Warn("清理渠道流式日志临时文件失败", slog.String("error", err.Error()))
			}
		}
		if clientCopied {
			if err := ps.attemptLogStore.RemoveSpool(log.TraceID, 0, "client"); err != nil {
				ps.logger.Warn("清理客户端响应日志临时文件失败", slog.String("error", err.Error()))
			}
		}
		if path, pathErr := ps.attemptLogStore.Path(log.TraceID, attempt.AttemptNum); pathErr == nil {
			_ = os.Chtimes(path, log.CreatedAt, log.CreatedAt)
		}
	}
}
