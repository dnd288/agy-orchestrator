package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agy-orchestrator/internal/config"
)

func TestCLIExecLocalSearchAndJS(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		Port:         3095,
		AOHome:       tmp,
		DataDir:      tmp,
		DBPath:       filepath.Join(tmp, "test.db"),
		PlaybooksDir: filepath.Join(tmp, "playbooks"),
		SkillsDir:    filepath.Join(tmp, "skills"),
		AgyBinary:    "agy",
	}

	var searchOut bytes.Buffer
	err := execCodeMode(cfg, execOptions{
		Local:    true,
		Search:   true,
		Category: "pod",
		Args:     []string{"writeArtifact"},
	}, strings.NewReader(""), &searchOut)
	if err != nil {
		t.Fatalf("execCodeMode --search failed: %v", err)
	}
	if !strings.Contains(searchOut.String(), "ao.writeArtifact") {
		t.Fatalf("expected ao.writeArtifact in --search output, got:\n%s", searchOut.String())
	}

	var execOut bytes.Buffer
	err = execCodeMode(cfg, execOptions{
		Local:    true,
		Scope:    "read",
		Timeout:  5000,
		MaxBytes: 12288,
		Args:     []string{`({playbooks: ao.listPlaybooks().length, ctx: ao.ctx})`},
	}, strings.NewReader(""), &execOut)
	if err != nil {
		t.Fatalf("execCodeMode JS expression failed: %v", err)
	}
	var parsed struct {
		OK     bool `json:"ok"`
		Result struct {
			Playbooks int `json:"playbooks"`
		} `json:"result"`
	}
	if err := json.Unmarshal(execOut.Bytes(), &parsed); err != nil {
		t.Fatalf("decode execOut: %v\n%s", err, execOut.String())
	}
	if !parsed.OK || parsed.Result.Playbooks < 3 {
		t.Fatalf("unexpected CLI exec output: %s", execOut.String())
	}

	// Test --stdin & --file
	jsPath := filepath.Join(tmp, "script.js")
	if err := os.WriteFile(jsPath, []byte(`return ao.listArchetypes().map(a => a.name);`), 0o644); err != nil {
		t.Fatal(err)
	}
	var fileOut bytes.Buffer
	if err := execCodeMode(cfg, execOptions{Local: true, Scope: "read", Timeout: 5000, MaxBytes: 12288, File: jsPath}, strings.NewReader(""), &fileOut); err != nil {
		t.Fatalf("execCodeMode --file failed: %v", err)
	}
	if !strings.Contains(fileOut.String(), "scoped-builder") {
		t.Fatalf("expected scoped-builder from --file script, got:\n%s", fileOut.String())
	}

	var stdinOut bytes.Buffer
	if err := execCodeMode(cfg, execOptions{Local: true, Scope: "read", Timeout: 5000, MaxBytes: 12288, Stdin: true}, strings.NewReader(`ao.ctx.scope`), &stdinOut); err != nil {
		t.Fatalf("execCodeMode --stdin failed: %v", err)
	}
	if !strings.Contains(stdinOut.String(), `"result": "read"`) {
		t.Fatalf("expected result=read from --stdin, got:\n%s", stdinOut.String())
	}
}
