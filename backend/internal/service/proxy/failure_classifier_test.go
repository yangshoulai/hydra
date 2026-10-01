package proxy

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestClassifyHTTPErrorWithBodyDistinguishesAuthAndQuota(t *testing.T) {
	classifier := NewFailureClassifier()

	failureType, failureScope, _ := classifier.ClassifyHTTPErrorWithBody(
		http.StatusUnauthorized,
		[]byte(`{"error":{"message":"Incorrect API key provided"}}`),
		"application/json",
	)
	if failureType != FailureTypeHard || failureScope != FailureScopeKey {
		t.Fatalf("invalid key should be hard/key, got %s/%s", failureType, failureScope)
	}

	failureType, failureScope, _ = classifier.ClassifyHTTPErrorWithBody(
		http.StatusForbidden,
		[]byte(`{"error":{"message":"insufficient quota for this organization"}}`),
		"application/json",
	)
	if failureType != FailureTypeSoft || failureScope != FailureScopeKey {
		t.Fatalf("quota problem should be soft/key, got %s/%s", failureType, failureScope)
	}

	failureType, failureScope, _ = classifier.ClassifyHTTPErrorWithBody(
		http.StatusForbidden,
		[]byte(`{"error":{"message":"organization policy blocked this request"}}`),
		"application/json",
	)
	if failureType != FailureTypeSoft || failureScope != FailureScopeKey {
		t.Fatalf("unknown 403 should default to soft/key, got %s/%s", failureType, failureScope)
	}
}

func TestClassifyResponseErrorPreservesFullBodyForDebugLog(t *testing.T) {
	body := `{"error":"invalid key"}` + strings.Repeat("x", 128*1024)
	resp := &http.Response{
		StatusCode: http.StatusUnauthorized,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	service := &ProxyService{failureClassifier: NewFailureClassifier()}
	service.classifyResponseErrorWithBody(resp, nil)
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Fatalf("分类后响应体长度为 %d，期望 %d", len(got), len(body))
	}
}
