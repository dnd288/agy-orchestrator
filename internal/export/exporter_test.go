package export

import (
	"strings"
	"testing"
)

func TestExportHTMLGFMFeatures(t *testing.T) {
	md := strings.Join([]string{
		"## 1. Summary Table",
		"",
		"| Field | Value | Notes |",
		"| :--- | :--- | :--- |",
		"| **Flag** | **`false`** | Nested bold + code |",
		"| Link | [Issue #8](https://example.com/issues/8) | ~~legacy~~ |",
		"",
		"---",
		"",
		"- [x] Completed check",
		"- [ ] Pending check",
		"  - Nested bullet item",
		"",
		"1. First ordered item",
		"2. Second ordered item",
		"",
		"> Quoted governance constraint",
		"",
		"#### Detail Subsection",
		"",
		"<script>alert('xss')</script>",
	}, "\n")

	out := string(ExportHTML("TUNE-01 Verification", md))

	wants := []string{
		"<div class=\"table-wrap\"><table>",
		"<thead>",
		"<tbody>",
		">Field</th>",
		"<strong><code>false</code></strong>",
		"<a href=\"https://example.com/issues/8\">Issue #8</a>",
		"<del>legacy</del>",
		"<hr",
		"<input",
		"type=\"checkbox\"",
		"Nested bullet item",
		"<ol>",
		"<blockquote>",
		"<h4>Detail Subsection</h4>",
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("expected ExportHTML output to contain %q\nfull output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "<script>") {
		t.Fatalf("expected raw <script> tag to be suppressed/escaped, got:\n%s", out)
	}
}

func TestExportHTMLWithFormatRawPassthrough(t *testing.T) {
	rawHTML := "<!doctype html><html><body><h1>Palette Report</h1></body></html>"

	if !IsRawHTML("html", "anything") {
		t.Fatalf("expected format=html to be treated as raw HTML")
	}
	if !IsRawHTML("markdown", rawHTML) {
		t.Fatalf("expected <!doctype html> content to be treated as raw HTML")
	}
	if IsRawHTML("markdown", "# Normal Markdown") {
		t.Fatalf("expected normal markdown not to be treated as raw HTML")
	}

	passthrough := string(ExportHTMLWithFormat("Title", "html", rawHTML))
	if passthrough != rawHTML {
		t.Fatalf("expected raw HTML passthrough, got %q", passthrough)
	}

	rendered := string(ExportHTMLWithFormat("Report Title", "markdown", "| A | B |\n| --- | --- |\n| 1 | 2 |"))
	if !strings.Contains(rendered, "AGY ORCHESTRATOR VIEW REPORT") || !strings.Contains(rendered, "<table>") {
		t.Fatalf("expected markdown fallback to render Quiet Graphite GFM HTML, got:\n%s", rendered)
	}
}
