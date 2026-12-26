// Package bodyrules 按渠道规则改写发往上游的 JSON 请求体。
package bodyrules

import (
	"bytes"
	"encoding/json"
	"mime"
	"strings"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
)

// Apply 对 JSON 请求体执行渠道改写规则；非 JSON 或无匹配规则时原样返回。
func Apply(body []byte, contentType string, endpointType string, rules []models.BodyRule) ([]byte, bool) {
	if len(rules) == 0 || len(body) == 0 {
		return body, false
	}
	if mediaType, _, err := mime.ParseMediaType(contentType); err == nil && mediaType != "application/json" {
		return body, false
	}
	matched := make([]models.BodyRule, 0, len(rules))
	for _, rule := range rules {
		if ruleMatchesEndpoint(rule, endpointType) {
			matched = append(matched, rule)
		}
	}
	if len(matched) == 0 {
		return body, false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return body, false
	}
	changed := false
	for _, rule := range matched {
		if applyBodyRule(payload, rule) {
			changed = true
		}
	}
	if !changed {
		return body, false
	}
	out, err := endpoint.EncodeJSON(payload)
	if err != nil {
		return body, false
	}
	return out, true
}

func ruleMatchesEndpoint(rule models.BodyRule, endpointType string) bool {
	if len(rule.Endpoints) == 0 {
		return true
	}
	for _, typ := range rule.Endpoints {
		if typ == endpointType {
			return true
		}
	}
	return false
}

func applyBodyRule(payload map[string]any, rule models.BodyRule) bool {
	parts := strings.Split(rule.Path, ".")
	parent := payload
	for _, part := range parts[:len(parts)-1] {
		next, ok := parent[part].(map[string]any)
		if !ok {
			if rule.Op == models.BodyRuleDelete || rule.Op == models.BodyRuleMax || rule.Op == models.BodyRuleMin {
				return false
			}
			next = map[string]any{}
			parent[part] = next
		}
		parent = next
	}
	key := parts[len(parts)-1]
	current, exists := parent[key]
	switch rule.Op {
	case models.BodyRuleSet:
		parent[key] = rule.Value
		return true
	case models.BodyRuleDefault:
		if exists && current != nil {
			return false
		}
		parent[key] = rule.Value
		return true
	case models.BodyRuleDelete:
		if !exists {
			return false
		}
		delete(parent, key)
		return true
	case models.BodyRuleMax, models.BodyRuleMin:
		limit, _ := rule.Value.(float64)
		value, ok := jsonNumber(current)
		if !ok {
			return false
		}
		if (rule.Op == models.BodyRuleMax && value > limit) || (rule.Op == models.BodyRuleMin && value < limit) {
			parent[key] = limit
			return true
		}
	}
	return false
}

func jsonNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	}
	return 0, false
}
