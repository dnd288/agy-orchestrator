package catalog

import (
	"embed"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed all:kit
var KitFS embed.FS

type AssetEntry struct {
	Name    string `json:"name"`
	Category string `json:"category"` // meta | core
	RelPath string `json:"relPath"`
	Content string `json:"content"`
}

func ReadText(rel string) (string, error) {
	b, err := fs.ReadFile(KitFS, path.Join("kit", rel))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func ListArchetypes() ([]AssetEntry, error) {
	entries, err := fs.ReadDir(KitFS, "kit/archetypes")
	if err != nil {
		return nil, err
	}
	var out []AssetEntry
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		rel := path.Join("archetypes", e.Name(), "agent.md")
		txt, err := ReadText(rel)
		if err != nil {
			continue
		}
		out = append(out, AssetEntry{
			Name:     e.Name(),
			Category: "archetype",
			RelPath:  rel,
			Content:  txt,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func ListSkills() ([]AssetEntry, error) {
	var out []AssetEntry
	for _, cat := range []string{"meta", "core"} {
		base := path.Join("kit/skills", cat)
		entries, err := fs.ReadDir(KitFS, base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			rel := path.Join("skills", cat, e.Name(), "SKILL.md")
			txt, err := ReadText(rel)
			if err != nil {
				continue
			}
			out = append(out, AssetEntry{
				Name:     e.Name(),
				Category: cat,
				RelPath:  rel,
				Content:  txt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func ListPlaybooks() (map[string][]byte, error) {
	entries, err := fs.ReadDir(KitFS, "kit/playbooks")
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if !strings.HasSuffix(low, ".yaml") && !strings.HasSuffix(low, ".yml") {
			continue
		}
		b, err := fs.ReadFile(KitFS, path.Join("kit/playbooks", e.Name()))
		if err != nil {
			return nil, err
		}
		out[e.Name()] = b
	}
	return out, nil
}
