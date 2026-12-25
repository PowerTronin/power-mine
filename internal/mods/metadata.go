package mods

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"power-mine/internal/domain"
)

type dependency struct {
	id       string
	ranges   []string
	conflict bool
}

type manifest struct {
	id, version string
	provides    []string
	rules       []dependency
}

type jarMetadata struct {
	mods   []manifest
	nested []string
}

func constraints(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		var result []string
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil
			}
			result = append(result, s)
		}
		return result
	}
	return nil
}

func fabricJar(data []byte) (jarMetadata, error) {
	var f struct {
		ID, Version, Environment string
		Provides                 []string
		Depends, Breaks          map[string]any
		Jars                     []struct{ File string }
	}
	if err := json.Unmarshal(data, &f); err != nil || f.ID == "" {
		return jarMetadata{}, fmt.Errorf("invalid fabric.mod.json")
	}
	if f.Environment == "server" {
		return jarMetadata{}, nil
	}
	m := manifest{id: f.ID, version: f.Version, provides: f.Provides}
	for i, section := range []map[string]any{f.Depends, f.Breaks} {
		for _, id := range slices.Sorted(maps.Keys(section)) {
			m.rules = append(m.rules, dependency{id, constraints(section[id]), i == 1})
		}
	}
	result := jarMetadata{mods: []manifest{m}}
	for _, item := range f.Jars {
		result.nested = append(result.nested, item.File)
	}
	return result, nil
}

func quiltJar(data []byte) (jarMetadata, error) {
	var q struct {
		Loader struct {
			ID, Version               string
			Provides, Depends, Breaks []any
			Jars                      []string
		} `json:"quilt_loader"`
		Minecraft struct{ Environment string }
	}
	if err := json.Unmarshal(data, &q); err != nil || q.Loader.ID == "" {
		return jarMetadata{}, fmt.Errorf("invalid quilt.mod.json")
	}
	if q.Minecraft.Environment == "dedicated_server" {
		return jarMetadata{}, nil
	}
	m := manifest{id: q.Loader.ID, version: q.Loader.Version}
	for _, entry := range q.Loader.Provides {
		switch v := entry.(type) {
		case string:
			m.provides = append(m.provides, v)
		case map[string]any:
			if id, ok := v["id"].(string); ok {
				m.provides = append(m.provides, id)
			}
		}
	}
	for i, section := range [][]any{q.Loader.Depends, q.Loader.Breaks} {
		for _, entry := range section {
			switch v := entry.(type) {
			case string:
				m.rules = append(m.rules, dependency{v, []string{"*"}, i == 1})
			case map[string]any:
				id, _ := v["id"].(string)
				if id == "" || v["optional"] == true || v["unless"] != nil {
					continue
				}
				ranges := constraints(v["versions"])
				if v["versions"] == nil {
					ranges = []string{"*"}
				}
				m.rules = append(m.rules, dependency{id, ranges, i == 1})
			}
		}
	}
	return jarMetadata{mods: []manifest{m}, nested: q.Loader.Jars}, nil
}

func forgeJar(data []byte, files []*zip.File) (jarMetadata, error) {
	var f struct {
		Mods         []struct{ ModID, Version string }
		Dependencies map[string][]struct {
			ModID, VersionRange, Side, Type string
			Mandatory                       *bool
		}
	}
	if err := toml.Unmarshal(data, &f); err != nil || len(f.Mods) == 0 {
		return jarMetadata{}, fmt.Errorf("invalid mod TOML metadata")
	}
	var result jarMetadata
	for _, entry := range f.Mods {
		if entry.ModID == "" {
			continue
		}
		m := manifest{id: entry.ModID, version: entry.Version}
		for _, dep := range f.Dependencies[m.id] {
			if dep.ModID == "" || strings.EqualFold(dep.Side, "server") || (dep.Mandatory != nil && !*dep.Mandatory) {
				continue
			}
			if dep.Type != "" && dep.Type != "required" && dep.Type != "incompatible" {
				continue
			}
			m.rules = append(m.rules, dependency{dep.ModID, []string{dep.VersionRange}, dep.Type == "incompatible"})
		}
		result.mods = append(result.mods, m)
	}
	if raw, ok := readZipFile(files, "META-INF/jarjar/metadata.json"); ok {
		var bundle struct{ Jars []struct{ Path string } }
		if json.Unmarshal(raw, &bundle) == nil {
			for _, jar := range bundle.Jars {
				result.nested = append(result.nested, jar.Path)
			}
		}
	}
	return result, nil
}

// Select one descriptor in a multi-loader jar. Quilt also loads Fabric mods.
// Older NeoForge versions can use the shared Forge metadata name.
func readJar(files []*zip.File, loader domain.LoaderType) (jarMetadata, error) {
	type descriptor struct {
		name   string
		loader domain.LoaderType
	}
	order := []descriptor{
		{"quilt.mod.json", domain.LoaderQuilt},
		{"fabric.mod.json", domain.LoaderFabric},
		{"META-INF/neoforge.mods.toml", domain.LoaderNeoForge},
		{"META-INF/mods.toml", domain.LoaderForge},
	}
	var other []string
	for _, desc := range order {
		data, ok := readZipFile(files, desc.name)
		if !ok {
			continue
		}
		if desc.loader != loader && !(loader == domain.LoaderQuilt && desc.loader == domain.LoaderFabric) && !(loader == domain.LoaderNeoForge && desc.loader == domain.LoaderForge) {
			other = append(other, string(desc.loader))
			continue
		}
		switch desc.loader {
		case domain.LoaderFabric:
			return fabricJar(data)
		case domain.LoaderQuilt:
			return quiltJar(data)
		default:
			return forgeJar(data, files)
		}
	}
	if len(other) > 0 {
		return jarMetadata{}, fmt.Errorf("Declares %s, but the profile uses %s.", strings.Join(other, " / "), loader)
	}
	// Libraries without loader metadata are not necessarily broken mods.
	return jarMetadata{}, nil
}

// Index the bundled providers without treating their IDs as top-level
// duplicates. Bound decompression and recursion for user-supplied archives.
func bundledMods(files []*zip.File, paths []string, loader domain.LoaderType, budget *int64, depth int) []manifest {
	if depth >= 3 || len(paths) == 0 {
		return nil
	}
	requested := make(map[string]bool, len(paths))
	for _, path := range paths {
		requested[path] = true
	}
	var result []manifest
	for _, f := range files {
		if *budget <= 0 {
			break
		}
		if !requested[f.Name] || f.UncompressedSize64 > uint64(*budget) {
			continue
		}
		delete(requested, f.Name)
		r, err := f.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(r, *budget+1))
		r.Close()
		*budget -= int64(len(data))
		if err != nil || *budget < 0 {
			continue
		}
		child, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			continue
		}
		desc, err := readJar(child.File, loader)
		if err == nil {
			result = append(result, desc.mods...)
			result = append(result, bundledMods(child.File, desc.nested, loader, budget, depth+1)...)
		}
	}
	return result
}
