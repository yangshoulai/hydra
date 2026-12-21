package models

import (
	"fmt"
	"strings"
)

// 请求体改写操作
const (
	BodyRuleSet     = "set"     // 总是设置为 value
	BodyRuleDefault = "default" // 字段缺失时设置为 value
	BodyRuleDelete  = "delete"  // 删除字段
	BodyRuleMax     = "max"     // 数值字段超过 value 时截断为 value
	BodyRuleMin     = "min"     // 数值字段低于 value 时提升为 value
)

// BodyRule 渠道级请求体改写规则，作用于发往上游的 JSON 请求体（协议转换之后）。
type BodyRule struct {
	Op        string   `json:"op"`
	Path      string   `json:"path"` // 点分路径，如 "stream_options.include_usage"
	Value     any      `json:"value,omitempty"`
	Endpoints []string `json:"endpoints,omitempty"` // 上游端点类型过滤，为空表示全部
}

// 保护字段：改写后会破坏路由或计费语义
var protectedBodyPaths = map[string]bool{"model": true}

// ValidateBodyRules 校验并规范化规则列表
func ValidateBodyRules(rules []BodyRule) ([]BodyRule, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	if len(rules) > 50 {
		return nil, fmt.Errorf("请求体改写规则最多 50 条")
	}
	result := make([]BodyRule, 0, len(rules))
	for i, rule := range rules {
		rule.Op = strings.TrimSpace(rule.Op)
		rule.Path = strings.TrimSpace(rule.Path)
		if rule.Path == "" || strings.HasPrefix(rule.Path, ".") || strings.HasSuffix(rule.Path, ".") || strings.Contains(rule.Path, "..") {
			return nil, fmt.Errorf("第 %d 条规则的字段路径无效", i+1)
		}
		if protectedBodyPaths[rule.Path] {
			return nil, fmt.Errorf("第 %d 条规则不能改写 %s 字段", i+1, rule.Path)
		}
		switch rule.Op {
		case BodyRuleSet, BodyRuleDefault:
			if rule.Value == nil {
				return nil, fmt.Errorf("第 %d 条规则缺少取值", i+1)
			}
		case BodyRuleDelete:
			rule.Value = nil
		case BodyRuleMax, BodyRuleMin:
			if _, ok := rule.Value.(float64); !ok {
				return nil, fmt.Errorf("第 %d 条规则的取值必须是数字", i+1)
			}
		default:
			return nil, fmt.Errorf("第 %d 条规则的操作无效：%s", i+1, rule.Op)
		}
		result = append(result, rule)
	}
	return result, nil
}
