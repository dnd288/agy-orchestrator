package gate

import (
	"encoding/json"
	"fmt"
	"strings"

	"agy-orchestrator/internal/domain"
)

const maxStoredWatchSeenKeys = 5000

type WatchEntry struct {
	Key     string `json:"key"`
	KeyHash string `json:"keyHash"`
	Item    any    `json:"item"`
}

// ParseWatchPayload decodes stdout as JSON (object/array/scalar), NDJSON lines, or raw text.
func ParseWatchPayload(stdout string) (any, bool) {
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		return nil, false
	}
	var single any
	if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
		return single, true
	}

	// Fallback to NDJSON when multiple lines each decode as JSON
	lines := strings.Split(trimmed, "\n")
	var ndjsonItems []any
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		var item any
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return trimmed, false
		}
		ndjsonItems = append(ndjsonItems, item)
	}
	if len(ndjsonItems) > 0 {
		return ndjsonItems, true
	}
	return trimmed, false
}

// ExtractWatchItems extracts deduplication keys using a gjson-lite path (supports `#` array wildcard).
func ExtractWatchItems(payload any, itemKeyPath string) ([]WatchEntry, string) {
	wholeHash := hashCanonical(payload)
	if payload == nil {
		return nil, ""
	}
	if s, ok := payload.(string); ok && strings.TrimSpace(s) == "" {
		return nil, ""
	}

	path := strings.TrimSpace(itemKeyPath)
	if path == "" {
		if arr, ok := payload.([]any); ok {
			out := make([]WatchEntry, 0, len(arr))
			for _, it := range arr {
				k := canonicalString(it)
				out = append(out, WatchEntry{
					Key:     k,
					KeyHash: domain.SHA256Hex(k),
					Item:    it,
				})
			}
			return out, wholeHash
		}
		k := canonicalString(payload)
		return []WatchEntry{{
			Key:     k,
			KeyHash: wholeHash,
			Item:    payload,
		}}, wholeHash
	}

	// Handle `#` array wildcard (e.g. "reviews.#.id", "#.id", "data.items.#.node.id", "reviews.#")
	if strings.Contains(path, "#") {
		items := extractWildcardEntries(payload, path)
		return items, wholeHash
	}

	// No `#`: if payload is a slice, extract field from each element
	if arr, ok := payload.([]any); ok {
		parts := splitPath(path)
		out := make([]WatchEntry, 0, len(arr))
		for _, el := range arr {
			val, found := lookupPath(el, parts)
			if !found || val == nil {
				continue
			}
			k := canonicalString(val)
			out = append(out, WatchEntry{
				Key:     k,
				KeyHash: domain.SHA256Hex(k),
				Item:    el,
			})
		}
		return out, wholeHash
	}

	// Single object/map with path
	val, found := lookupPath(payload, splitPath(path))
	if !found || val == nil {
		return nil, wholeHash
	}
	if arr, ok := val.([]any); ok {
		out := make([]WatchEntry, 0, len(arr))
		for _, el := range arr {
			k := canonicalString(el)
			out = append(out, WatchEntry{
				Key:     k,
				KeyHash: domain.SHA256Hex(k),
				Item:    el,
			})
		}
		return out, wholeHash
	}
	k := canonicalString(val)
	return []WatchEntry{{
		Key:     k,
		KeyHash: domain.SHA256Hex(k),
		Item:    payload,
	}}, wholeHash
}

func extractWildcardEntries(payload any, path string) []WatchEntry {
	parts := splitPath(path)
	hashIdx := -1
	for i, p := range parts {
		if p == "#" {
			hashIdx = i
			break
		}
	}
	if hashIdx < 0 {
		return nil
	}

	prefix := parts[:hashIdx]
	suffix := parts[hashIdx+1:]

	target := payload
	if len(prefix) > 0 {
		v, ok := lookupPath(payload, prefix)
		if !ok || v == nil {
			return nil
		}
		target = v
	}

	arr, ok := target.([]any)
	if !ok {
		return nil
	}

	var out []WatchEntry
	for _, el := range arr {
		if len(suffix) == 0 {
			k := canonicalString(el)
			out = append(out, WatchEntry{
				Key:     k,
				KeyHash: domain.SHA256Hex(k),
				Item:    el,
			})
			continue
		}
		if containsWildcard(suffix) {
			nested := extractWildcardEntries(el, strings.Join(suffix, "."))
			out = append(out, nested...)
			continue
		}
		keyVal, found := lookupPath(el, suffix)
		if !found || keyVal == nil {
			continue
		}
		k := canonicalString(keyVal)
		out = append(out, WatchEntry{
			Key:     k,
			KeyHash: domain.SHA256Hex(k),
			Item:    el,
		})
	}
	return out
}

func containsWildcard(parts []string) bool {
	for _, p := range parts {
		if p == "#" {
			return true
		}
	}
	return false
}

// DiffWatchEntries filters out already-seen key hashes and returns new items + updated seen keys.
func DiffWatchEntries(entries []WatchEntry, seenKeys []string, lastHash, wholeHash string) ([]any, []string, bool) {
	seenSet := make(map[string]bool, len(seenKeys))
	updated := make([]string, 0, len(seenKeys)+len(entries))
	for _, k := range seenKeys {
		if k != "" && !seenSet[k] {
			seenSet[k] = true
			updated = append(updated, k)
		}
	}

	newItems := make([]any, 0)
	for _, entry := range entries {
		if entry.KeyHash == "" || seenSet[entry.KeyHash] {
			continue
		}
		seenSet[entry.KeyHash] = true
		updated = append(updated, entry.KeyHash)
		newItems = append(newItems, entry.Item)
	}

	if len(updated) > maxStoredWatchSeenKeys {
		updated = updated[len(updated)-maxStoredWatchSeenKeys:]
	}

	changed := len(newItems) > 0 || (wholeHash != "" && wholeHash != lastHash)
	return newItems, updated, changed
}

// BuildWatchEvalEnv builds the expression evaluation environment for System 0 trigger_when rules.
func BuildWatchEvalEnv(payload any, newItems, allItems []any, pollCount, exitCode int, changed bool, rawOutput string) map[string]any {
	env := map[string]any{}
	if m, ok := payload.(map[string]any); ok {
		for k, v := range m {
			env[k] = v
		}
	}
	if newItems == nil {
		newItems = []any{}
	}
	if allItems == nil {
		allItems = []any{}
	}
	env["payload"] = payload
	env["new_items"] = newItems
	env["new_count"] = float64(len(newItems))
	env["delta_count"] = float64(len(newItems))
	env["all_items"] = allItems
	env["poll_count"] = float64(pollCount)
	env["exit_code"] = float64(exitCode)
	env["changed"] = changed
	env["raw_output"] = rawOutput
	return env
}

func EvaluateWatchTrigger(triggerWhen string, env map[string]any) (bool, error) {
	expr := strings.TrimSpace(triggerWhen)
	if expr == "" {
		expr = "len(new_items) > 0"
	}
	return EvaluateExpr(expr, env)
}

func splitPath(p string) []string {
	raw := strings.Split(strings.TrimSpace(p), ".")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func canonicalString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64, int, int64, bool:
		return fmt.Sprint(x)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

func hashCanonical(v any) string {
	if v == nil {
		return ""
	}
	return domain.SHA256Hex(canonicalString(v))
}
