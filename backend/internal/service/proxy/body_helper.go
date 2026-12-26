package proxy

import (
	"io"
	"net/http"
)

// drainAndCloseBody 丢弃剩余响应体并关闭，帮助底层连接归还 keep-alive 池。
const drainLimit = 64 * 1024

func drainAndCloseBody(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.CopyN(io.Discard, resp.Body, drainLimit)
	_ = resp.Body.Close()
}

// readResponseBody 读取非流式上游响应，并在达到配置上限时立即失败。
// 调试采集也复用该限制，避免错误渠道通过超大错误页耗尽内存。
func readResponseBody(body io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return io.ReadAll(body)
	}
	data, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return data, err
	}
	if int64(len(data)) > maxBytes {
		return data[:maxBytes], ErrUpstreamResponseTooLarge
	}
	return data, nil
}
