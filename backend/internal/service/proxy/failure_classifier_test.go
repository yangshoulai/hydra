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
	service.classifyResponseErrorWithBody(nil, resp, nil)
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Fatalf("分类后响应体长度为 %d，期望 %d", len(got), len(body))
	}
}

func TestClassifyHTTPErrorStatusTable(t *testing.T) {
	fc := NewFailureClassifier()
	cases := []struct {
		status int
		typ    FailureType
		scope  FailureScope
	}{
		{200, FailureTypeNone, FailureScopeNone},
		{400, FailureTypeSoft, FailureScopeNone},
		{401, FailureTypeSoft, FailureScopeKey},
		{402, FailureTypeSoft, FailureScopeKey},
		{404, FailureTypeModelNotFound, FailureScopeModelConfig},
		{408, FailureTypeSoft, FailureScopeModelConfig},
		{413, FailureTypeSoft, FailureScopeNone},
		{422, FailureTypeSoft, FailureScopeNone},
		{429, FailureTypeSoft, FailureScopeKey},
		{500, FailureTypeSoft, FailureScopeModelConfig},
		{503, FailureTypeSoft, FailureScopeModelConfig},
	}
	for _, tc := range cases {
		typ, scope, _ := fc.ClassifyHTTPError(tc.status)
		if typ != tc.typ || scope != tc.scope {
			t.Errorf("status %d: got (%s,%s), want (%s,%s)", tc.status, typ, scope, tc.typ, tc.scope)
		}
	}
}
