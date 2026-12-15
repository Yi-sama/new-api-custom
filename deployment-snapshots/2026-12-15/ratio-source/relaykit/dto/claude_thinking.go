package dto

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
)

func ClaudeRequiresAdaptiveThinking(model string) bool {
	for _, name := range []string{"claude-opus-4-7", "claude-opus-4-8", "claude-opus-5-5", "claude-sonnet-5-5"} {
		if model == name || strings.HasPrefix(model, name+"-") {
			return true
		}
	}
	return false
}

// NormalizeAdaptiveThinking preserves effort rather than sending an obsolete fixed token budget.
func (c *ClaudeRequest) NormalizeAdaptiveThinking(effort string) error {
	if c == nil || !ClaudeRequiresAdaptiveThinking(c.Model) || effort == "none" {
		return nil
	}
	if c.Thinking != nil && c.Thinking.Type != "enabled" && c.Thinking.Type != "adaptive" {
		return nil
	}
	if effort == "" && c.Thinking == nil {
		return nil
	}
	if effort != "" {
		config := map[string]json.RawMessage{}
		if len(c.OutputConfig) > 0 {
			if kitutil.GetJsonType(c.OutputConfig) != "object" {
				return fmt.Errorf("Claude output_config must be an object")
			}
			if err := kitutil.Unmarshal(c.OutputConfig, &config); err != nil {
				return err
			}
		}
		value, err := kitutil.Marshal(effort)
		if err != nil {
			return err
		}
		config["effort"] = value
		raw, err := kitutil.Marshal(config)
		if err != nil {
			return err
		}
		c.OutputConfig = raw
	}
	if c.Thinking == nil {
		c.Thinking = &Thinking{}
	}
	c.Thinking.Type = "adaptive"
	c.Thinking.BudgetTokens = nil
	return nil
}
