package requestlogfile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var safeTraceID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Store 管理请求报文日志；调用方只传入规范化的 trace ID。
type Store struct{ Dir string }

func (s Store) Path(traceID string, attempt int) (string, error) {
	if !safeTraceID.MatchString(traceID) || attempt < 0 {
		return "", fmt.Errorf("无效的请求日志标识")
	}
	return filepath.Join(s.Dir, fmt.Sprintf("%s_%d.log", traceID, attempt)), nil
}

func (s Store) Create(traceID string, attempt int) (*os.File, error) {
	path, err := s.Path(traceID, attempt)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}

func (s Store) OpenSpool(traceID string, attempt int, kind string) (*os.File, error) {
	if kind != "upstream" && kind != "client" {
		return nil, fmt.Errorf("无效的流式日志类型")
	}
	path, err := s.Path(traceID, attempt)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return nil, err
	}
	return os.OpenFile(path+"."+kind+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}

func (s Store) CopySpool(dst io.Writer, traceID string, attempt int, kind string) (bool, error) {
	path, err := s.Path(traceID, attempt)
	if err != nil {
		return false, err
	}
	path += "." + kind + ".part"
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, copyErr := io.Copy(dst, f)
	closeErr := f.Close()
	if copyErr != nil {
		return true, copyErr
	}
	if closeErr != nil {
		return true, closeErr
	}
	return true, nil
}

func (s Store) RemoveSpool(traceID string, attempt int, kind string) error {
	if kind != "upstream" && kind != "client" {
		return fmt.Errorf("无效的流式日志类型")
	}
	path, err := s.Path(traceID, attempt)
	if err != nil {
		return err
	}
	err = os.Remove(path + "." + kind + ".part")
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (s Store) RemoveTrace(traceID string) error {
	if !safeTraceID.MatchString(traceID) {
		return fmt.Errorf("无效的请求日志标识")
	}
	entries, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), traceID+"_") {
			continue
		}
		if err := os.Remove(filepath.Join(s.Dir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (s Store) RemoveOlderThan(before time.Time) (int, error) {
	return s.RemoveOlderThanKeeping(before, nil)
}

func (s Store) RemoveOlderThanKeeping(before time.Time, protected map[string]bool) (int, error) {
	entries, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.Contains(entry.Name(), "_") ||
			(!strings.HasSuffix(entry.Name(), ".log") && !strings.HasSuffix(entry.Name(), ".part")) {
			continue
		}
		base := strings.SplitN(entry.Name(), ".", 2)[0]
		if index := strings.LastIndexByte(base, '_'); index >= 0 && protected[base[:index]] {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return removed, err
		}
		if info.ModTime().Before(before) {
			if err := os.Remove(filepath.Join(s.Dir, entry.Name())); err != nil && !os.IsNotExist(err) {
				return removed, err
			}
			removed++
		}
	}
	return removed, nil
}

// requestBodyPath 原始客户端请求体（调试模式保存，用于重放）；文件名以 trace_ 开头以便随 trace 一起清理。
func (s Store) requestBodyPath(traceID string) (string, error) {
	if !safeTraceID.MatchString(traceID) {
		return "", fmt.Errorf("无效的请求日志标识")
	}
	return filepath.Join(s.Dir, traceID+"_request.body.log"), nil
}

// SaveRequestBody 保存原始客户端请求体
func (s Store) SaveRequestBody(traceID string, body []byte) error {
	path, err := s.requestBodyPath(traceID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	return os.WriteFile(path, body, 0600)
}

// HasRequestBody 是否保存了原始客户端请求体（可重放）
func (s Store) HasRequestBody(traceID string) bool {
	path, err := s.requestBodyPath(traceID)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// ReadRequestBody 读取原始客户端请求体；不存在时返回 (nil, nil)
func (s Store) ReadRequestBody(traceID string) ([]byte, error) {
	path, err := s.requestBodyPath(traceID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}
