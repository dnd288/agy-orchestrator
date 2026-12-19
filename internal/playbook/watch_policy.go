package playbook

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

var allowedWatchBinaries = map[string]bool{
	"gh":        true,
	"curl":      true,
	"git":       true,
	"jq":        true,
	"yq":        true,
	"cat":       true,
	"head":      true,
	"tail":      true,
	"grep":      true,
	"egrep":     true,
	"fgrep":     true,
	"rg":        true,
	"awk":       true,
	"sed":       true,
	"sort":      true,
	"uniq":      true,
	"wc":        true,
	"cut":       true,
	"tr":        true,
	"ls":        true,
	"stat":      true,
	"find":      true,
	"test":      true,
	"[":         true,
	"[[":        true,
	"echo":      true,
	"printf":    true,
	"true":      true,
	"false":     true,
	"date":      true,
	"sha256sum": true,
	"shasum":    true,
	"md5sum":    true,
	"base64":    true,
	"pwd":       true,
	"basename":  true,
	"dirname":   true,
	"readlink":  true,
	"realpath":  true,
	"diff":      true,
	"cmp":       true,
	"file":      true,
	"kubectl":   true,
	"docker":    true,
}

var allowedGitWatchSubcmds = map[string]bool{
	"fetch":         true,
	"status":        true,
	"log":           true,
	"diff":          true,
	"show":          true,
	"rev-parse":     true,
	"ls-remote":     true,
	"ls-files":      true,
	"branch":        true,
	"tag":           true,
	"describe":      true,
	"rev-list":      true,
	"merge-base":    true,
	"cat-file":      true,
	"for-each-ref":  true,
	"shortlog":      true,
	"show-ref":      true,
}

var blockedGHSubcmds = map[string]bool{
	"merge":     true,
	"close":     true,
	"create":    true,
	"delete":    true,
	"edit":      true,
	"comment":   true,
	"review":    true,
	"reopen":    true,
	"cancel":    true,
	"rerun":     true,
	"enable":    true,
	"disable":   true,
	"set":       true,
	"remove":    true,
	"add":       true,
	"trigger":   true,
	"dispatch":  true,
	"push":      true,
	"publish":   true,
	"sync":      true,
	"revert":    true,
	"ready":     true,
	"lock":      true,
	"unlock":    true,
	"transfer":  true,
	"archive":   true,
	"unarchive": true,
	"rename":    true,
}

// IsReadOnlyWatchCommand enforces System 0 permission isolation for 0-token watch polling scripts.
func IsReadOnlyWatchCommand(cmd string) (bool, string) {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return false, "watch command cannot be empty"
	}
	if IsDestructiveCommand(trimmed) {
		return false, "matches blocked destructive command pattern"
	}
	if hasUnsafeShellConstruct(trimmed) {
		return false, "command substitution (`...` or $(...)) is not allowed in watch commands"
	}

	segments, err := splitShellSegments(trimmed)
	if err != nil {
		return false, err.Error()
	}
	if len(segments) == 0 {
		return false, "watch command has no executable segments"
	}

	for _, seg := range segments {
		tokens, err := tokenizeShellSegment(seg)
		if err != nil {
			return false, err.Error()
		}
		if err := validateWatchRedirections(tokens); err != nil {
			return false, err.Error()
		}
		args := stripRedirectionTokens(tokens)
		args = stripEnvAssignments(args)
		if len(args) == 0 {
			continue
		}
		bin := filepath.Base(args[0])
		if !allowedWatchBinaries[bin] {
			return false, fmt.Sprintf("binary %q is not in System 0 read-only watch allowlist", bin)
		}
		if ok, reason := validateBinaryReadOnlyArgs(bin, args[1:]); !ok {
			return false, reason
		}
	}
	return true, ""
}

func hasUnsafeShellConstruct(s string) bool {
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && !inSingle && i+1 < len(s) {
			i++
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if inSingle {
			continue
		}
		if c == '`' {
			return true
		}
		if c == '$' && i+1 < len(s) && s[i+1] == '(' {
			return true
		}
		if !inDouble && (c == '>' || c == '<') && i+1 < len(s) && s[i+1] == '(' {
			return true // process substitution >(...) / <(...)
		}
	}
	return false
}

func splitShellSegments(s string) ([]string, error) {
	var segments []string
	var cur strings.Builder
	inSingle := false
	inDouble := false

	flush := func() {
		seg := strings.TrimSpace(cur.String())
		if seg != "" {
			segments = append(segments, seg)
		}
		cur.Reset()
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && !inSingle && i+1 < len(s) {
			cur.WriteByte(c)
			cur.WriteByte(s[i+1])
			i++
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(c)
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(c)
			continue
		}
		if !inSingle && !inDouble {
			if c == ';' {
				flush()
				continue
			}
			if c == '|' {
				if i+1 < len(s) && s[i+1] == '|' {
					i++
				}
				flush()
				continue
			}
			if c == '&' {
				if i+1 < len(s) && s[i+1] == '&' {
					i++
					flush()
					continue
				}
				return nil, fmt.Errorf("background operator '&' is not allowed in watch commands")
			}
		}
		cur.WriteByte(c)
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in watch command")
	}
	flush()
	return segments, nil
}

type shellToken struct {
	text       string
	hadQuotes  bool
	isRedirect bool
}

func tokenizeShellSegment(seg string) ([]shellToken, error) {
	var tokens []shellToken
	i := 0
	n := len(seg)
	for i < n {
		for i < n && unicode.IsSpace(rune(seg[i])) {
			i++
		}
		if i >= n {
			break
		}

		// Handle redirections like >, >>, 2>, 2>>, 2>&1, >&2
		if seg[i] == '>' || ((seg[i] == '1' || seg[i] == '2') && i+1 < n && seg[i+1] == '>') {
			start := i
			if seg[i] != '>' {
				i++
			}
			i++
			if i < n && (seg[i] == '>' || seg[i] == '&') {
				i++
				if seg[i-1] == '&' && i < n && unicode.IsDigit(rune(seg[i])) {
					i++
				}
			}
			tokens = append(tokens, shellToken{text: seg[start:i], isRedirect: true})
			continue
		}

		var sb strings.Builder
		hadQuotes := false
		inSingle := false
		inDouble := false
		for i < n {
			c := seg[i]
			if !inSingle && !inDouble && (unicode.IsSpace(rune(c)) || c == '>') {
				break
			}
			if c == '\\' && !inSingle && i+1 < n {
				i++
				sb.WriteByte(seg[i])
				i++
				continue
			}
			if c == '\'' && !inDouble {
				inSingle = !inSingle
				hadQuotes = true
				i++
				continue
			}
			if c == '"' && !inSingle {
				inDouble = !inDouble
				hadQuotes = true
				i++
				continue
			}
			sb.WriteByte(c)
			i++
		}
		tokens = append(tokens, shellToken{text: sb.String(), hadQuotes: hadQuotes})
	}
	return tokens, nil
}

func validateWatchRedirections(tokens []shellToken) error {
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if !tok.isRedirect {
			continue
		}
		if tok.text == "2>&1" || tok.text == "1>&2" || tok.text == ">&2" || tok.text == ">&1" {
			continue
		}
		// Allow >/dev/null or 2>/dev/null or >>/dev/null
		if i+1 < len(tokens) && !tokens[i+1].isRedirect && tokens[i+1].text == "/dev/null" {
			i++
			continue
		}
		return fmt.Errorf("file output redirection %q is not allowed in read-only watch commands", tok.text)
	}
	return nil
}

func stripRedirectionTokens(tokens []shellToken) []string {
	var out []string
	for i := 0; i < len(tokens); i++ {
		if tokens[i].isRedirect {
			if tokens[i].text != "2>&1" && tokens[i].text != "1>&2" && tokens[i].text != ">&2" && tokens[i].text != ">&1" {
				i++ // skip target (/dev/null)
			}
			continue
		}
		out = append(out, tokens[i].text)
	}
	return out
}

func stripEnvAssignments(args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		eq := strings.IndexByte(a, '=')
		if eq <= 0 {
			break
		}
		key := a[:eq]
		validKey := true
		for j, r := range key {
			if !(unicode.IsLetter(r) || r == '_' || (j > 0 && unicode.IsDigit(r))) {
				validKey = false
				break
			}
		}
		if !validKey {
			break
		}
		i++
	}
	return args[i:]
}

func validateBinaryReadOnlyArgs(bin string, args []string) (bool, string) {
	switch bin {
	case "git":
		return validateGitArgs(args)
	case "gh":
		return validateGHArgs(args)
	case "curl":
		return validateCurlArgs(args)
	case "sed":
		for _, a := range args {
			if a == "-i" || a == "--in-place" || strings.HasPrefix(a, "--in-place=") || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "i")) {
				return false, "sed in-place editing (-i) is blocked in read-only watch commands"
			}
		}
	case "find":
		for _, a := range args {
			switch a {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprint0", "-fprintf", "-fls":
				return false, fmt.Sprintf("find mutating/exec flag %q is blocked in watch commands", a)
			}
		}
	case "awk":
		for _, a := range args {
			if strings.Contains(strings.ToLower(a), "system(") {
				return false, "awk system() execution is blocked in watch commands"
			}
		}
	case "kubectl":
		sub := firstPositional(args, map[string]bool{"-n": true, "--namespace": true, "--context": true, "--kubeconfig": true})
		switch sub {
		case "get", "describe", "logs", "top", "version", "cluster-info", "api-resources":
		default:
			return false, fmt.Sprintf("kubectl subcommand %q is not read-only", sub)
		}
	case "docker":
		sub := firstPositional(args, map[string]bool{"-H": true, "--host": true, "--context": true})
		switch sub {
		case "ps", "inspect", "logs", "images", "stats", "info", "version":
		default:
			return false, fmt.Sprintf("docker subcommand %q is not read-only", sub)
		}
	}
	return true, ""
}

func validateGitArgs(args []string) (bool, string) {
	skipNext := map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true}
	sub := ""
	subIdx := -1
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--upload-pack=") || strings.HasPrefix(a, "--exec=") || strings.HasPrefix(a, "--receive-pack=") {
			return false, "git transport exec flags are blocked"
		}
		if skipNext[a] {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		sub = a
		subIdx = i
		break
	}
	if sub == "" || !allowedGitWatchSubcmds[sub] {
		return false, fmt.Sprintf("git subcommand %q is not in read-only watch allowlist", sub)
	}
	rest := args[subIdx+1:]
	if sub == "branch" {
		for _, a := range rest {
			if a == "-d" || a == "-D" || a == "-m" || a == "-M" || a == "-c" || a == "-C" ||
				a == "--delete" || a == "--move" || a == "--copy" || a == "--unset-upstream" || strings.HasPrefix(a, "--set-upstream-to") {
				return false, fmt.Sprintf("git branch mutating flag %q is blocked", a)
			}
		}
	}
	if sub == "tag" {
		for _, a := range rest {
			if a == "-d" || a == "--delete" || a == "-a" || a == "-s" || a == "-f" || a == "--annotate" || a == "--sign" {
				return false, fmt.Sprintf("git tag mutating flag %q is blocked", a)
			}
		}
	}
	return true, ""
}

func validateGHArgs(args []string) (bool, string) {
	if len(args) == 0 {
		return false, "gh subcommand required"
	}
	if args[0] == "api" {
		for i := 1; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "-X" || a == "--method":
				if i+1 < len(args) {
					m := strings.ToUpper(strings.TrimSpace(args[i+1]))
					if m != "GET" && m != "HEAD" {
						return false, fmt.Sprintf("gh api method %s is not read-only", m)
					}
					i++
				}
			case strings.HasPrefix(a, "--method="):
				m := strings.ToUpper(strings.TrimPrefix(a, "--method="))
				if m != "GET" && m != "HEAD" {
					return false, fmt.Sprintf("gh api method %s is not read-only", m)
				}
			case strings.HasPrefix(a, "-X") && len(a) > 2:
				m := strings.ToUpper(a[2:])
				if m != "GET" && m != "HEAD" {
					return false, fmt.Sprintf("gh api method %s is not read-only", m)
				}
			case a == "-f" || a == "-F" || a == "--field" || a == "--raw-field" || a == "--input" ||
				strings.HasPrefix(a, "--field=") || strings.HasPrefix(a, "--raw-field=") || strings.HasPrefix(a, "--input="):
				return false, fmt.Sprintf("gh api write flag %q is blocked in watch commands", a)
			}
		}
		return true, ""
	}
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		low := strings.ToLower(a)
		if blockedGHSubcmds[low] {
			// Allow `gh run list` / `gh run view` while blocking `gh workflow run`
			if low == "run" && len(args) > 0 && args[0] == "run" {
				continue
			}
			return false, fmt.Sprintf("gh action %q is blocked in read-only watch commands", a)
		}
	}
	return true, ""
}

func validateCurlArgs(args []string) (bool, string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-X" || a == "--request":
			if i+1 < len(args) {
				m := strings.ToUpper(strings.TrimSpace(args[i+1]))
				if m != "GET" && m != "HEAD" {
					return false, fmt.Sprintf("curl HTTP method %s is not read-only", m)
				}
				i++
			}
		case strings.HasPrefix(a, "--request="):
			m := strings.ToUpper(strings.TrimPrefix(a, "--request="))
			if m != "GET" && m != "HEAD" {
				return false, fmt.Sprintf("curl HTTP method %s is not read-only", m)
			}
		case strings.HasPrefix(a, "-X") && len(a) > 2:
			m := strings.ToUpper(a[2:])
			if m != "GET" && m != "HEAD" {
				return false, fmt.Sprintf("curl HTTP method %s is not read-only", m)
			}
		case a == "-d" || a == "--data" || a == "--data-raw" || a == "--data-binary" || a == "--data-urlencode" || a == "--data-ascii" ||
			a == "--json" || a == "-F" || a == "--form" || a == "--form-string" || a == "-T" || a == "--upload-file" ||
			a == "-o" || a == "--output" || a == "-O" || a == "--remote-name" ||
			strings.HasPrefix(a, "--data=") || strings.HasPrefix(a, "--data-raw=") || strings.HasPrefix(a, "--json=") ||
			strings.HasPrefix(a, "--output=") || strings.HasPrefix(a, "--upload-file="):
			return false, fmt.Sprintf("curl mutating/output flag %q is blocked in read-only watch commands", a)
		}
	}
	return true, ""
}

func firstPositional(args []string, valueFlags map[string]bool) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if valueFlags[a] {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		return a
	}
	return ""
}
