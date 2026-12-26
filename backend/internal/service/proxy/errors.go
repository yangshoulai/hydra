package proxy

import "errors"

// 以下错误只写入请求日志供管理员查看；返回客户端的文案在 ForwardErrorResponse 处单独给出。
var (
	// ErrModelNotFound 统一模型不存在
	ErrModelNotFound = errors.New("没有启用的渠道模型支持该模型与协议，请在渠道的「模型」中检查")
	// ErrNoAvailableRoute 无可用路由
	ErrNoAvailableRoute = errors.New("没有可用路由：候选渠道已停用、熔断或没有可用密钥")
	// ErrAllUpstreamAttemptsFailed 所有上游重试都失败
	ErrAllUpstreamAttemptsFailed = errors.New("所有上游路由均调用失败")
	// ErrReadRequestBodyFailed 读取请求体失败
	ErrReadRequestBodyFailed = errors.New("读取请求体失败")
	// ErrRequestBodyTooLarge 请求体超过系统限制
	ErrRequestBodyTooLarge = errors.New("请求体超过系统限制")
	// ErrUpstreamCallFailed 上游调用失败
	ErrUpstreamCallFailed = errors.New("调用上游失败")
	// ErrEmptyResponse 响应为空
	ErrEmptyResponse = errors.New("上游返回空响应")
	// ErrUpstreamStreamIdle 上游流在空闲期限内未继续输出数据
	ErrUpstreamStreamIdle = errors.New("上游流式响应空闲超时")
	// ErrClientWrite 向客户端写出响应失败（客户端已断开）
	ErrClientWrite = errors.New("客户端已断开连接")
	// ErrUpstreamResponseTooLarge 非流式上游响应超过系统限制
	ErrUpstreamResponseTooLarge = errors.New("上游响应超过系统限制")
	// ErrModelNotAllowedForToken 令牌无权访问模型
	ErrModelNotAllowedForToken = errors.New("访问令牌没有该模型的权限")
	// ErrRequestTotalTimeout 一次代理请求的总预算耗尽
	ErrRequestTotalTimeout = errors.New("超出请求总时长上限")
)

// RetryableProxyError 可重试的代理错误
type RetryableProxyError struct {
	Cause        error
	FailureType  FailureType
	FailureScope FailureScope
	Stage        string
}

func (e *RetryableProxyError) Error() string {
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return e.Stage
}

func (e *RetryableProxyError) Unwrap() error {
	return e.Cause
}

// NewRetryableProxyError 创建可重试错误
func NewRetryableProxyError(cause error, failureType FailureType, failureScope FailureScope, stage string) *RetryableProxyError {
	return &RetryableProxyError{
		Cause:        cause,
		FailureType:  failureType,
		FailureScope: failureScope,
		Stage:        stage,
	}
}

// AsRetryableProxyError 判断是否为可重试错误
func AsRetryableProxyError(err error) (*RetryableProxyError, bool) {
	var retryErr *RetryableProxyError
	if !errors.As(err, &retryErr) {
		return nil, false
	}
	return retryErr, true
}

type detailedProxyError struct {
	base   error
	detail string
}

func (e *detailedProxyError) Error() string {
	if e.detail == "" {
		return e.base.Error()
	}
	return e.base.Error() + ": " + e.detail
}

func (e *detailedProxyError) Unwrap() error {
	return e.base
}

// NewUpstreamCallError 创建上游调用错误
func NewUpstreamCallError(detail string) error {
	if detail == "" {
		return ErrUpstreamCallFailed
	}
	return &detailedProxyError{
		base:   ErrUpstreamCallFailed,
		detail: detail,
	}
}

// EmptySSEBodyError 空响应体错误（用于触发重试）
type EmptySSEBodyError struct {
	TraceID string
	Message string
}

func (e *EmptySSEBodyError) Error() string {
	return e.Message
}

func (e *EmptySSEBodyError) Timeout() bool {
	return false
}

func (e *EmptySSEBodyError) Temporary() bool {
	return false
}
