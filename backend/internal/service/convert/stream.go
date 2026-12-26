package convert

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

// errStreamTruncated 上游流没有给出结束标记就断开
var errStreamTruncated = fmt.Errorf("上游流式响应提前中断: %w", io.ErrUnexpectedEOF)

func writeSSE(out *bytes.Buffer, event string, payload any) {
	data, err := encode(payload)
	if err != nil {
		return
	}
	if event != "" {
		out.WriteString("event: ")
		out.WriteString(event)
		out.WriteByte('\n')
	}
	out.WriteString("data: ")
	out.Write(data)
	out.WriteString("\n\n")
}

// streamState 单个方向的流式转换状态机
type streamState interface {
	// handleData 处理一条 data 负载；返回 error 表示上游在流中报错
	handleData(data []byte, out *bytes.Buffer) error
	// finish 在上游 EOF 时调用；没有收到结束标记时返回 error
	finish(out *bytes.Buffer) error
}

// sseTransformer 逐行读取上游 SSE，经状态机转换后输出。
// 错误发生前已经转换好的内容会先交给读取方，随后 Read 返回该错误。
type sseTransformer struct {
	upstream io.ReadCloser
	reader   *bufio.Reader
	state    streamState
	out      bytes.Buffer
	sawData  bool
	stray    []byte // 首段非 SSE 内容，用于上游误返回普通 JSON 时给出可读错误
	err      error
}

func newSSETransformer(upstream io.ReadCloser, state streamState) io.ReadCloser {
	return &sseTransformer{upstream: upstream, reader: bufio.NewReaderSize(upstream, 64*1024), state: state}
}

func (t *sseTransformer) Read(p []byte) (int, error) {
	for t.out.Len() == 0 {
		if t.err != nil {
			return 0, t.err
		}
		line, err := t.reader.ReadBytes('\n')
		if handleErr := t.handleLine(line); handleErr != nil {
			t.err = handleErr
			continue
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, io.EOF) {
			t.err = err
			continue
		}
		t.err = io.EOF
		if finishErr := t.finish(); finishErr != nil {
			t.err = finishErr
		}
	}
	return t.out.Read(p)
}

func (t *sseTransformer) handleLine(line []byte) error {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	if !bytes.HasPrefix(line, []byte("data:")) {
		if !t.sawData && len(t.stray) < 4096 && line[0] != ':' && !bytes.HasPrefix(line, []byte("event:")) {
			t.stray = append(t.stray, line...)
		}
		return nil
	}
	t.sawData = true
	return t.state.handleData(bytes.TrimSpace(line[5:]), &t.out)
}

func (t *sseTransformer) finish() error {
	if !t.sawData {
		if payload, err := decode(t.stray); err == nil {
			if upstreamErr := upstreamErrorFrom(payload); upstreamErr != nil {
				return upstreamErr
			}
		}
		return &UpstreamError{Message: "上游没有返回有效的 SSE 数据"}
	}
	return t.state.finish(&t.out)
}

func (t *sseTransformer) Close() error { return t.upstream.Close() }

func firstOf(items []any) any {
	if len(items) == 0 {
		return nil
	}
	return items[0]
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

var idSequence atomic.Uint64

func newID(prefix string) string {
	return prefix + fmt.Sprintf("%x%04x", time.Now().UnixNano(), idSequence.Add(1)&0xffff)
}
