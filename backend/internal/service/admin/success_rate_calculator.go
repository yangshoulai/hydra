package admin

// SuccessRateStats 成功率统计
type SuccessRateStats struct {
	PendingRequests     int     `json:"pending_requests"`
	CancelledRequests   int     `json:"cancelled_requests"`
	InterruptedRequests int     `json:"interrupted_requests"`
	TotalRequests       int     `json:"total_requests"`
	SuccessRequests     int     `json:"success_requests"`
	FailedRequests      int     `json:"failed_requests"`
	SuccessRate         float64 `json:"success_rate"`
}
