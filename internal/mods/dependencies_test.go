package mods

import (
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"power-mine/internal/domain"
)

type fixtureCatalog struct {
	projects  []domain.ModrinthProject
	versions  map[string][]domain.ModrinthVersion
	files     map[string][]byte
	downloads int
}

func (f *fixtureCatalog) SearchModrinthMods(context.Context, domain.Profile, string, int) (domain.ModrinthSearchResult, error) {
	return domain.ModrinthSearchResult{Hits: f.projects}, nil
}

func (f *fixtureCatalog) ModrinthProjectVersions(_ context.Context, _ domain.Profile, project string) ([]domain.ModrinthVersion, error) {
	return f.versions[project], nil
}

func (f *fixtureCatalog) OpenDownload(_ context.Context, url string) (io.ReadCloser, error) {
	f.downloads++
	return io.NopCloser(bytes.NewReader(f.files[url])), nil
}

func (f *fixtureCatalog) add(t *testing.T, project, version, metadata string, deps ...domain.ModrinthDependency) {
	t.Helper()
	data := testArchive(t, map[string]string{"fabric.mod.json": metadata})
	id := project + "-" + version
	url := "https://cdn.modrinth.com/" + id + ".jar"
	f.files[url] = data
	v := domain.ModrinthVersion{ProjectID: project, Name: id, ID: id, VersionNumber: version, VersionType: "release",
		Loaders: []string{"fabric"}, GameVersions: []string{"1.20.1"}, Dependencies: deps,
		File: domain.ModrinthVersionFile{URL: url, FileName: id + ".jar", Size: int64(len(data)), SHA1: fmt.Sprintf("%x", sha1.Sum(data))}}
	f.versions[project] = append(f.versions[project], v)
	f.projects = append(f.projects, domain.ModrinthProject{ProjectID: project, Slug: project, Title: project})
}

func dependencyFixture(t *testing.T, requires string) (domain.Profile, *fixtureCatalog) {
	t.Helper()
	p := domain.Profile{GameDir: t.TempDir(), MinecraftVersion: "1.20.1", Loader: domain.LoaderConfig{Type: domain.LoaderFabric, Version: "0.16.0"}}
	putTestMod(t, p, "original.jar", map[string]string{"fabric.mod.json": `{"id":"original","version":"1","depends":` + requires + `}`})
	return p, &fixtureCatalog{files: map[string][]byte{}, versions: map[string][]domain.ModrinthVersion{}}
}

func TestDependencyPreviewAndInstall(t *testing.T) {
	p, f := dependencyFixture(t, `{"alpha_mod":">=2","beta":"*","other":"*","disabled":"*"}`)
	putTestMod(t, p, "second.jar", map[string]string{"fabric.mod.json": `{"id":"second","depends":{"alpha_mod":"<3"}}`})
	putTestMod(t, p, "old.jar.disabled", map[string]string{"fabric.mod.json": `{"id":"disabled","version":"1"}`})
	dep := domain.ModrinthDependency{ProjectID: "shared", VersionID: "shared-1", DependencyType: "required"}
	f.add(t, "other-tools", "1", `{"id":"other"}`)
	f.add(t, "disabled", "2", `{"id":"disabled"}`)
	f.add(t, "alpha-mod", "3", `{"id":"alpha_mod","version":"3"}`)
	f.add(t, "alpha-mod", "2", `{"id":"alpha_mod","version":"2","depends":{"shared":"*"}}`, dep)
	f.add(t, "shared", "2", `{"id":"shared","version":"2"}`)
	f.add(t, "shared", "1", `{"id":"shared","version":"1"}`, domain.ModrinthDependency{ProjectID: "alpha-mod", DependencyType: "required"})
	f.add(t, "beta", "1", `{"id":"beta","version":"1"}`, dep, domain.ModrinthDependency{ProjectID: "optional", DependencyType: "optional"})
	s := NewService()
	plan, batch, err := s.PlanDependencies(t.Context(), f, p, "17")
	if err != nil || len(plan.Files) != 3 || len(plan.Skipped) != 2 || f.downloads != 0 || plan.Files[0].Version != "2" || plan.Files[1].Version != "1" {
		t.Fatalf("preview %+v downloads %d: %v", plan, f.downloads, err)
	}
	checkTestMods(t, p, "alpha_mod", "beta", "other", "disabled", "alpha_mod")
	f.versions = nil // confirmation must use exactly the versions already shown
	if err := s.InstallDependencies(t.Context(), f, p, "17", batch); err != nil {
		t.Fatal(err)
	}
	checkTestMods(t, p, "disabled", "other")
	projects, err := s.ModrinthInstalledProjects(p)
	if err != nil || len(projects) != 3 || f.downloads != 3 {
		t.Fatalf("installed %+v: %v", projects, err)
	}
}

func TestDependencyPreviewRejectsUnresolvedProjects(t *testing.T) {
	p, f := dependencyFixture(t, `{"ambiguous_id":"*","broken":"*","unsafe":"*","wrong":"*"}`)
	f.add(t, "ambiguous-id", "1", "{}")
	f.add(t, "ambiguous_id", "1", "{}")
	f.add(t, "broken", "1", "{}", domain.ModrinthDependency{ProjectID: "lib", DependencyType: "required"}, domain.ModrinthDependency{ProjectID: "missing", DependencyType: "required"})
	f.add(t, "lib", "1", "{}")
	f.add(t, "unsafe", "1", "{}")
	f.versions["unsafe"][0].File.FileName = "../unsafe.jar"
	f.add(t, "wrong", "1", "{}")
	f.versions["wrong"][0].Loaders = []string{"forge"}
	plan, _, err := NewService().PlanDependencies(t.Context(), f, p, "17")
	if err != nil || len(plan.Files) != 0 || len(plan.Skipped) != 4 || f.downloads != 0 {
		t.Fatalf("got %+v: %v", plan, err)
	}
}

func TestDependencyInstallRejectsInvalidBatch(t *testing.T) {
	for _, test := range []struct{ name, metadata, want string }{
		{"checksum", `{"id":"beta"}`, "checksum"},
		{"wrong mod", `{"id":"different"}`, "does not provide"},
		{"wrong version", `{"id":"beta","version":"1"}`, "requires beta"},
		{"conflict", `{"id":"beta","version":"2","breaks":{"original":"*"}}`, "conflicts"},
		{"missing requirement", `{"id":"beta","version":"2","depends":{"extra":"*"}}`, "requires extra"},
		{"changed profile", `{"id":"beta"}`, "profile changed"},
		{"changed mods", `{"id":"beta"}`, "mods changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			p, f := dependencyFixture(t, `{"alpha":"*","beta":">=2"}`)
			f.add(t, "alpha", "1", `{"id":"alpha","version":"1"}`)
			f.add(t, "beta", "2", test.metadata)
			s := NewService()
			plan, batch, err := s.PlanDependencies(t.Context(), f, p, "17")
			if err != nil || len(plan.Files) != 2 {
				t.Fatalf("plan %+v: %v", plan, err)
			}
			originals := 1
			switch test.name {
			case "checksum":
				f.files[f.versions["beta"][0].File.URL][0] ^= 1
			case "changed profile":
				p.MinecraftVersion = "1.21"
			case "changed mods":
				putTestMod(t, p, "extra.jar", map[string]string{"fabric.mod.json": `{"id":"extra"}`})
				originals++
			}
			err = s.InstallDependencies(t.Context(), f, p, "17", batch)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
			entries, err := os.ReadDir(plan.ModsDir)
			if err != nil || len(entries) != originals {
				t.Fatalf("unexpected files %v: %v", entries, err)
			}
		})
	}
}

func TestDependencyRollbackOnCollision(t *testing.T) {
	p, f := dependencyFixture(t, `{"alpha":"*","beta":"*"}`)
	f.add(t, "alpha", "1", `{"id":"alpha"}`)
	f.add(t, "beta", "1", `{"id":"beta"}`)
	temp := t.TempDir()
	versions := []domain.ModrinthVersion{f.versions["alpha"][0], f.versions["beta"][0]}
	for _, v := range versions {
		if err := stageDependency(t.Context(), f, temp, v.File); err != nil {
			t.Fatal(err)
		}
	}
	existing := filepath.Join(p.GameDir, "mods", "beta-1.jar")
	if err := os.WriteFile(existing, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := NewService().publishDependencies(p, temp, &DependencyBatch{versions: versions}); err == nil {
		t.Fatal("expected collision")
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "original" {
		t.Fatal("overwritten file")
	}
	if _, err := os.Stat(filepath.Join(p.GameDir, "mods", "alpha-1.jar")); !os.IsNotExist(err) {
		t.Fatal("partial installation")
	}
}

func TestDependencyKeepsManuallyImportedLibrary(t *testing.T) {
	p, f := dependencyFixture(t, `{"alpha":"*"}`)
	f.add(t, "alpha", "1", `{"id":"alpha","depends":{"shared":"*"}}`, domain.ModrinthDependency{ProjectID: "shared", DependencyType: "required"})
	f.add(t, "shared", "1", `{"id":"shared"}`)
	file := f.versions["shared"][0].File
	if err := os.WriteFile(filepath.Join(p.GameDir, "mods", file.FileName), f.files[file.URL], 0600); err != nil {
		t.Fatal(err)
	}
	s := NewService()
	plan, batch, err := s.PlanDependencies(t.Context(), f, p, "17")
	if err != nil || len(plan.Files) != 1 || plan.Files[0].ProjectID != "alpha" {
		t.Fatalf("plan %+v: %v", plan, err)
	}
	if err := s.InstallDependencies(t.Context(), f, p, "17", batch); err != nil {
		t.Fatal(err)
	}
	checkTestMods(t, p)
}
