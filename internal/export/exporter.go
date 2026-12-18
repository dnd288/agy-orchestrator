package export

import (
	"bytes"
	"fmt"
	"html"
	"strings"
)

func ExportMarkdown(title, md string) []byte {
	norm := strings.ReplaceAll(strings.ReplaceAll(md, "\r\n", "\n"), "\r", "\n")
	norm = strings.TrimSpace(norm)
	t := strings.TrimSpace(title)
	if t != "" {
		firstLine := norm
		if idx := strings.IndexByte(norm, '\n'); idx >= 0 {
			firstLine = norm[:idx]
		}
		if !strings.EqualFold(strings.TrimSpace(firstLine), "# "+t) {
			if norm == "" {
				norm = "# " + t
			} else {
				norm = "# " + t + "\n\n" + norm
			}
		}
	}
	if norm == "" {
		return []byte("\n")
	}
	return []byte(norm + "\n")
}

// ExportHTML generates a standalone self-contained Quiet Graphite HTML View Report (zero external CDNs).
func ExportHTML(title, md string) []byte {
	t := strings.TrimSpace(title)
	if t == "" {
		t = "Agy Orchestrator Report"
	}
	fullMD := string(ExportMarkdown(t, md))
	bodyHTML := markdownToBasicHTML(fullMD)

	var buf bytes.Buffer
	buf.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\" />\n")
	buf.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\" />\n")
	buf.WriteString(fmt.Sprintf("<title>%s</title>\n", html.EscapeString(t)))
	buf.WriteString(`<style>
:root{color-scheme:dark;--bg:#09090b;--surface:#18181b;--border:#27272a;--text:#e4e4e7;--muted:#a1a1aa;--accent:#fafafa;}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:14px/1.6 -apple-system,BlinkMacSystemFont,"Inter","Segoe UI",sans-serif;padding:32px 20px}
.wrap{max-width:920px;margin:0 auto;background:var(--surface);border:1px solid var(--border);border-radius:10px;padding:28px 32px}
header{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid var(--border);padding-bottom:12px;margin-bottom:20px;font-size:12px;color:var(--muted)}
h1,h2,h3{color:var(--accent);letter-spacing:-0.01em;margin:1.2em 0 0.5em}
h1{margin-top:0;font-size:20px}
h2{font-size:16px;border-bottom:1px solid var(--border);padding-bottom:6px}
h3{font-size:14px}
p{margin:0.6em 0}
ul{padding-left:20px;margin:0.5em 0}
li{margin:0.25em 0}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;background:#111113;border:1px solid var(--border);padding:1px 5px;border-radius:4px}
pre{background:#111113;border:1px solid var(--border);border-radius:6px;padding:12px;overflow-x:auto}
pre code{border:0;padding:0;background:transparent}
table{width:100%;border-collapse:collapse;margin:12px 0;font-size:13px}
th,td{border:1px solid var(--border);padding:6px 10px;text-align:left}
th{background:#111113;color:var(--accent)}
hr{border:0;border-top:1px solid var(--border);margin:20px 0}
</style>
</head>
<body>
<div class="wrap">
<header><span>AGY ORCHESTRATOR VIEW REPORT</span><span>Standalone Zero-CDN Artifact</span></header>
`)
	buf.WriteString(bodyHTML)
	buf.WriteString("</div>\n</body>\n</html>\n")
	return buf.Bytes()
}

func markdownToBasicHTML(md string) string {
	var out strings.Builder
	lines := strings.Split(md, "\n")
	inCode := false
	inList := false
	closeList := func() {
		if inList {
			out.WriteString("</ul>\n")
			inList = false
		}
	}
	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if strings.HasPrefix(trim, "```") {
			closeList()
			if !inCode {
				out.WriteString("<pre><code>")
				inCode = true
			} else {
				out.WriteString("</code></pre>\n")
				inCode = false
			}
			continue
		}
		if inCode {
			out.WriteString(html.EscapeString(raw) + "\n")
			continue
		}
		switch {
		case trim == "":
			closeList()
		case strings.HasPrefix(trim, "---"):
			closeList()
			out.WriteString("<hr />\n")
		case strings.HasPrefix(trim, "### "):
			closeList()
			out.WriteString("<h3>" + inlineFormat(strings.TrimPrefix(trim, "### ")) + "</h3>\n")
		case strings.HasPrefix(trim, "## "):
			closeList()
			out.WriteString("<h2>" + inlineFormat(strings.TrimPrefix(trim, "## ")) + "</h2>\n")
		case strings.HasPrefix(trim, "# "):
			closeList()
			out.WriteString("<h1>" + inlineFormat(strings.TrimPrefix(trim, "# ")) + "</h1>\n")
		case strings.HasPrefix(trim, "- ") || strings.HasPrefix(trim, "* "):
			if !inList {
				out.WriteString("<ul>\n")
				inList = true
			}
			out.WriteString("<li>" + inlineFormat(trim[2:]) + "</li>\n")
		default:
			closeList()
			out.WriteString("<p>" + inlineFormat(trim) + "</p>\n")
		}
	}
	if inCode {
		out.WriteString("</code></pre>\n")
	}
	closeList()
	return out.String()
}

func inlineFormat(s string) string {
	esc := html.EscapeString(s)
	// Handle `code` spans cleanly
	parts := strings.Split(esc, "`")
	for i := 1; i < len(parts); i += 2 {
		parts[i] = "<code>" + parts[i] + "</code>"
	}
	res := strings.Join(parts, "")
	// Simple **bold**
	for {
		a := strings.Index(res, "**")
		if a < 0 {
			break
		}
		b := strings.Index(res[a+2:], "**")
		if b < 0 {
			break
		}
		b += a + 2
		res = res[:a] + "<strong>" + res[a+2:b] + "</strong>" + res[b+2:]
	}
	return res
}
