package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type OTLPClient struct {
	endpoint    string
	serviceName string
	httpClient  *http.Client
	ch          chan map[string]any
	stopCh      chan struct{}
	once        sync.Once
	wg          sync.WaitGroup
}

func NewOTLPClient(endpoint, serviceName string) *OTLPClient {
	ep := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if ep == "" {
		return nil
	}
	if !strings.HasSuffix(ep, "/v1/traces") {
		ep += "/v1/traces"
	}
	if strings.TrimSpace(serviceName) == "" {
		serviceName = "agy-orchestrator"
	}
	c := &OTLPClient{
		endpoint:    ep,
		serviceName: serviceName,
		httpClient:  &http.Client{Timeout: 5 * time.Second},
		ch:          make(chan map[string]any, 256),
		stopCh:      make(chan struct{}),
	}
	c.wg.Add(1)
	go c.run()
	return c
}

func (c *OTLPClient) EmitSpan(name, status string, started, ended time.Time, attrs map[string]any) {
	if c == nil {
		return
	}
	spanID := randomHex(8)
	traceID := randomHex(16)
	var kvs []map[string]any
	for k, v := range attrs {
		kvs = append(kvs, map[string]any{"key": k, "value": map[string]any{"stringValue": stringify(v)}})
	}
	code := 1
	if status == "ERROR" {
		code = 2
	}
	sp := map[string]any{
		"traceId":           traceID,
		"spanId":            spanID,
		"name":              name,
		"kind":              1,
		"startTimeUnixNano": strconv.FormatInt(started.UnixNano(), 10),
		"endTimeUnixNano":   strconv.FormatInt(ended.UnixNano(), 10),
		"attributes":        kvs,
		"status":            map[string]any{"code": code},
	}
	select {
	case c.ch <- sp:
	default:
	}
}

func (c *OTLPClient) Shutdown(ctx context.Context) {
	if c == nil {
		return
	}
	c.once.Do(func() {
		close(c.stopCh)
	})
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (c *OTLPClient) run() {
	defer c.wg.Done()
	t := time.NewTicker(1 * time.Second)
	defer t.Stop()
	var batch []map[string]any
	flush := func() {
		if len(batch) == 0 {
			return
		}
		payload := map[string]any{
			"resourceSpans": []map[string]any{{
				"resource": map[string]any{
					"attributes": []map[string]any{{"key": "service.name", "value": map[string]any{"stringValue": c.serviceName}}},
				},
				"scopeSpans": []map[string]any{{
					"spans": batch,
				}},
			}},
		}
		b, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, c.endpoint, bytes.NewReader(b))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			resp, err := c.httpClient.Do(req)
			if err == nil {
				_ = resp.Body.Close()
			}
		}
		batch = nil
	}
	for {
		select {
		case sp := <-c.ch:
			batch = append(batch, sp)
			if len(batch) >= 32 {
				flush()
			}
		case <-t.C:
			flush()
		case <-c.stopCh:
			for {
				select {
				case sp := <-c.ch:
					batch = append(batch, sp)
				default:
					flush()
					return
				}
			}
		}
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func stringify(v any) string {
	switch x := v.(type) {
	case string:
		return x
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}
