package export

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var gfmMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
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

// IsRawHTML reports whether the artifact content is already a standalone HTML document.
func IsRawHTML(format, content string) bool {
	if strings.EqualFold(strings.TrimSpace(format), "html") {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(content))
	return strings.HasPrefix(low, "<!doctype html") || strings.HasPrefix(low, "<html")
}

// ExportHTMLWithFormat serves raw HTML directly when format is html (or standalone HTML document),
// and otherwise converts GFM Markdown into a standalone Quiet Graphite HTML View Report.
func ExportHTMLWithFormat(title, format, content string) []byte {
	if IsRawHTML(format, content) {
		return []byte(content)
	}
	return ExportHTML(title, content)
}

// ExportHTML generates a standalone self-contained Quiet Graphite HTML View Report (zero external CDNs).
func ExportHTML(title, md string) []byte {
	t := strings.TrimSpace(title)
	if t == "" {
		t = "Agy Orchestrator Report"
	}
	fullMD := ExportMarkdown(t, md)
	bodyHTML := markdownToGFMHTML(fullMD)

	var buf bytes.Buffer
	buf.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\" />\n")
	buf.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\" />\n")
	buf.WriteString(fmt.Sprintf("<title>%s</title>\n", html.EscapeString(t)))
	buf.WriteString(`<style>
:root{color-scheme:dark;--bg:#09090b;--surface:#18181b;--inset:#111113;--border:#27272a;--text:#e4e4e7;--prose:#d4d4d8;--muted:#a1a1aa;--accent:#fafafa;--link:#5e9bff;}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:14px/1.65 -apple-system,BlinkMacSystemFont,"Inter","Segoe UI",sans-serif;padding:28px 18px}
.wrap{max-width:960px;margin:0 auto;background:var(--surface);border:1px solid var(--border);border-radius:10px;padding:26px 30px}
header{display:flex;justify-content:space-between;align-items:center;gap:12px;border-bottom:1px solid var(--border);padding-bottom:12px;margin-bottom:20px;font-size:12px;color:var(--muted)}
.brand{display:inline-flex;align-items:center;gap:8px}
h1,h2,h3,h4,h5,h6{color:var(--accent);letter-spacing:-0.01em;margin:1.25em 0 0.5em;line-height:1.3}
h1{margin-top:0;font-size:21px}
h2{font-size:16.5px;border-bottom:1px solid var(--border);padding-bottom:6px}
h3{font-size:14.5px}
h4,h5,h6{font-size:13px;color:var(--prose)}
p{margin:0.65em 0;color:var(--prose)}
ul,ol{padding-left:22px;margin:0.55em 0;color:var(--prose)}
li{margin:0.25em 0}
li > ul,li > ol{margin:0.2em 0}
li > input[type="checkbox"]{margin-right:6px;accent-color:var(--link)}
blockquote{margin:12px 0;padding:8px 14px;border-left:3px solid var(--link);background:var(--inset);border-radius:0 6px 6px 0;color:var(--muted)}
blockquote p{margin:0.3em 0}
a{color:var(--link);text-decoration:none}
a:hover{text-decoration:underline}
del{color:var(--muted)}
img{max-width:100%;height:auto;border-radius:6px;border:1px solid var(--border)}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;background:var(--inset);border:1px solid var(--border);padding:1px 5px;border-radius:4px;overflow-wrap:anywhere}
pre{background:var(--inset);border:1px solid var(--border);border-radius:6px;padding:12px;overflow-x:auto}
pre code{border:0;padding:0;background:transparent;overflow-wrap:normal}
.table-wrap{width:100%;overflow-x:auto;margin:12px 0;border:1px solid var(--border);border-radius:6px;background:var(--inset)}
table{width:100%;border-collapse:collapse;font-size:13px}
th,td{border-bottom:1px solid var(--border);border-right:1px solid var(--border);padding:7px 11px;text-align:left;vertical-align:top}
th:last-child,td:last-child{border-right:0}
tr:last-child td{border-bottom:0}
th{background:#141418;color:var(--accent);font-weight:600;white-space:nowrap}
hr{border:0;border-top:1px solid var(--border);margin:20px 0}
@media(max-width:640px){body{padding:14px 10px}.wrap{padding:18px 16px}}
</style>
</head>
<body>
<div class="wrap">
<header><span class="brand"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 220 120" height="16" aria-hidden="true"><defs><mask id="ao-export-cut" maskUnits="userSpaceOnUse" x="0" y="0" width="220" height="120"><rect width="220" height="120" fill="#fff"/><rect x="94.5" y="44.5" width="31" height="31" rx="8.5" fill="#000"/></mask></defs><g mask="url(#ao-export-cut)" fill="#eceef1" stroke="#eceef1"><rect x="24" y="24" width="72" height="72" rx="24" fill="none" stroke-width="16"/><rect x="88" y="16" width="16" height="88" rx="3" stroke="none"/><rect x="124" y="24" width="72" height="72" rx="24" fill="none" stroke-width="16"/></g><rect x="99.5" y="49.5" width="21" height="21" rx="3.5" fill="#828fff"/></svg><span>AGY ORCHESTRATOR VIEW REPORT</span></span><span>Standalone Zero-CDN Artifact</span></header>
`)
	buf.WriteString(bodyHTML)
	buf.WriteString("</div>\n</body>\n</html>\n")
	return buf.Bytes()
}

func markdownToGFMHTML(md []byte) string {
	var out bytes.Buffer
	if err := gfmMarkdown.Convert(md, &out); err != nil {
		return "<pre><code>" + html.EscapeString(string(md)) + "</code></pre>\n"
	}
	rendered := out.String()
	// Wrap rendered tables so wide GFM tables scroll horizontally inside narrow viewports.
	rendered = strings.ReplaceAll(rendered, "<table>", `<div class="table-wrap"><table>`)
	rendered = strings.ReplaceAll(rendered, "</table>", `</table></div>`)
	return rendered
}
