package telemetry

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"agy-orchestrator/internal/domain"
)

const (
	DefaultRetentionAge  = 30 * 24 * time.Hour
	DefaultMaxTraceFiles = 200
)

var ErrTracePayloadNotFound = errors.New("trace payload not found")

type TraceFileStore struct {
	dir             string
	redactor        *Redactor
	maxPayloadBytes int
	mu              sync.Mutex
	locks           map[string]*sync.Mutex
}

func NewTraceFileStore(dir string, redactor *Redactor) *TraceFileStore {
	if redactor == nil {
		redactor = NewRedactor()
	}
	return &TraceFileStore{
		dir:             strings.TrimSpace(dir),
		redactor:        redactor,
		maxPayloadBytes: DefaultMaxPayloadBytes,
		locks:           make(map[string]*sync.Mutex),
	}
}

func (s *TraceFileStore) SetMaxPayloadBytes(n int) {
	if n > 0 {
		s.maxPayloadBytes = n
	}
}

func isSafeTraceToken(v string) bool {
	if v == "" || len(v) > 128 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' {
			continue
		}
		return false
	}
	return !strings.Contains(v, "..")
}

func (s *TraceFileStore) lockFor(runID string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	lk := s.locks[runID]
	if lk == nil {
		lk = &sync.Mutex{}
		s.locks[runID] = lk
	}
	return lk
}

func (s *TraceFileStore) runFilePath(runID string) (string, error) {
	if s == nil || s.dir == "" {
		return "", fmt.Errorf("trace dir not configured")
	}
	clean := strings.TrimSpace(runID)
	if !isSafeTraceToken(clean) {
		return "", fmt.Errorf("invalid trace runId %q", runID)
	}
	return filepath.Join(s.dir, clean+".jsonl"), nil
}

func (s *TraceFileStore) AppendPayload(p domain.TracePayload) (string, error) {
	if s == nil || s.dir == "" {
		return "", nil
	}
	path, err := s.runFilePath(p.RunID)
	if err != nil {
		return "", err
	}
	if !isSafeTraceToken(p.SpanID) {
		return "", fmt.Errorf("invalid spanId %q", p.SpanID)
	}
	ref := p.RunID + "#" + p.SpanID
	p.Ref = ref
	if p.Timestamp == "" {
		p.Timestamp = domain.NowRFC3339()
	}
	p = s.redactor.RedactPayload(p, s.maxPayloadBytes)
	line, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	lk := s.lockFor(p.RunID)
	lk.Lock()
	defer lk.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return "", err
	}
	return ref, nil
}

func (s *TraceFileStore) ReadPayload(ref string) (domain.TracePayload, error) {
	parts := strings.SplitN(strings.TrimSpace(ref), "#", 2)
	if len(parts) != 2 || !isSafeTraceToken(parts[0]) || !isSafeTraceToken(parts[1]) {
		return domain.TracePayload{}, fmt.Errorf("invalid trace ref %q", ref)
	}
	payloads, err := s.ReadRunPayloads(parts[0])
	if err != nil {
		return domain.TracePayload{}, err
	}
	for _, p := range payloads {
		if p.SpanID == parts[1] {
			return p, nil
		}
	}
	return domain.TracePayload{}, fmt.Errorf("%w: %s", ErrTracePayloadNotFound, ref)
}

func (s *TraceFileStore) ReadRunPayloads(runID string) ([]domain.TracePayload, error) {
	path, err := s.runFilePath(runID)
	if err != nil {
		return nil, err
	}
	lk := s.lockFor(runID)
	lk.Lock()
	defer lk.Unlock()
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrTracePayloadNotFound, runID)
		}
		return nil, err
	}
	defer f.Close()
	var out []domain.TracePayload
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var p domain.TracePayload
		if json.Unmarshal(sc.Bytes(), &p) == nil {
			out = append(out, p)
		}
	}
	return out, sc.Err()
}

func (s *TraceFileStore) Prune(maxAge time.Duration, maxFiles int) error {
	if s == nil || s.dir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	type fileEntry struct {
		path string
		mod  time.Time
	}
	var files []fileEntry
	now := time.Now()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		p := filepath.Join(s.dir, e.Name())
		if maxAge > 0 && now.Sub(info.ModTime()) > maxAge {
			_ = os.Remove(p)
			continue
		}
		files = append(files, fileEntry{path: p, mod: info.ModTime()})
	}
	if maxFiles > 0 && len(files) > maxFiles {
		sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
		for _, fe := range files[:len(files)-maxFiles] {
			_ = os.Remove(fe.path)
		}
	}
	return nil
}
