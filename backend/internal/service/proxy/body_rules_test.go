package proxy

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/yangshoulai/hydra/internal/models"
)

func TestApplyBodyRules(t *testing.T) {
	rules := []models.BodyRule{
		{Op: models.BodyRuleSet, Path: "stream_options.include_usage", Value: true},
		{Op: models.BodyRuleDefault, Path: "temperature", Value: 0.7},
		{Op: models.BodyRuleDelete, Path: "logprobs"},
		{Op: models.BodyRuleMax, Path: "max_tokens", Value: float64(4096)},
		{Op: models.BodyRuleSet, Path: "only_for_messages", Value: 1.0, Endpoints: []string{"AnthropicMessages"}},
	}
	body := []byte(`{"model":"m","max_tokens":100000,"logprobs":true,"seed":12345678901234567}`)
	out, changed := applyBodyRules(body, "application/json", "OpenAIChatCompletions", rules)
	if !changed {
		t.Fatal("expected change")
	}
	var got map[string]any
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got["max_tokens"].(json.Number).String() != "4096" || got["temperature"].(json.Number).String() != "0.7" {
		t.Fatalf("numeric rules wrong: %s", out)
	}
	if _, ok := got["logprobs"]; ok {
		t.Fatalf("logprobs should be deleted: %s", out)
	}
	if _, ok := got["only_for_messages"]; ok {
		t.Fatalf("endpoint filter ignored: %s", out)
	}
	if got["seed"].(json.Number).String() != "12345678901234567" {
		t.Fatalf("large integers must keep precision: %s", out)
	}
	if got["stream_options"].(map[string]any)["include_usage"] != true {
		t.Fatalf("nested set failed: %s", out)
	}

	if _, changed := applyBodyRules([]byte("--boundary"), "multipart/form-data; boundary=x", "OpenAIChatCompletions", rules); changed {
		t.Fatal("multipart body must not be rewritten")
	}
}

func TestValidateBodyRules(t *testing.T) {
	if _, err := models.ValidateBodyRules([]models.BodyRule{{Op: "set", Path: "model", Value: "x"}}); err == nil {
		t.Fatal("model must be protected")
	}
	if _, err := models.ValidateBodyRules([]models.BodyRule{{Op: "max", Path: "max_tokens", Value: "big"}}); err == nil {
		t.Fatal("max requires number")
	}
	if _, err := models.ValidateBodyRules([]models.BodyRule{{Op: "bogus", Path: "a"}}); err == nil {
		t.Fatal("unknown op must fail")
	}
}
