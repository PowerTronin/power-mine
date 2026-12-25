package mods

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"power-mine/internal/domain"
)

func testArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for name, text := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func putTestMod(t *testing.T, p domain.Profile, name string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(p.GameDir, "mods")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), testArchive(t, files), 0600); err != nil {
		t.Fatal(err)
	}
}

func checkTestMods(t *testing.T, p domain.Profile, expected ...string) domain.ModCheck {
	t.Helper()
	report, err := NewService().Check(p, "17.0.12")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != len(expected) {
		t.Fatalf("expected %v, got %+v", expected, report.Issues)
	}
	for _, part := range expected {
		found := false
		for _, issue := range report.Issues {
			if strings.Contains(issue.Message, part) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %q in %+v", part, report.Issues)
		}
	}
	return report
}

func TestModCheckFabric(t *testing.T) {
	p := domain.Profile{GameDir: t.TempDir(), MinecraftVersion: "1.20.1", Loader: domain.LoaderConfig{Type: domain.LoaderFabric, Version: "latest"}}
	p.Install.Message = "Installed Fabric loader 0.16.0"
	checkTestMods(t, p)
	if _, err := os.Stat(filepath.Join(p.GameDir, "mods")); !os.IsNotExist(err) {
		t.Fatal("check created mods directory")
	}
	putTestMod(t, p, "a.jar", map[string]string{"fabric.mod.json": `{"id":"test","version":"2.0","depends":{"java":">=21","minecraft":["1.19.x",">=1.21"],"fabricloader":">=0.17","fabric-api":"*","other":">=1.1"},"breaks":{"other":"<1.1"},"recommends":{"optional":"*"}}`})
	putTestMod(t, p, "b.jar", map[string]string{"fabric.mod.json": `{"id":"test","version":"1.0"}`})
	putTestMod(t, p, "c.jar", map[string]string{"fabric.mod.json": `{"id":"other","version":"1.0.0+build"}`})
	putTestMod(t, p, "api.jar.disabled", map[string]string{"fabric.mod.json": `{"id":"fabric-api"}`})
	putTestMod(t, p, "server.jar", map[string]string{"fabric.mod.json": `{"id":"test","environment":"server","depends":{"ignored":"*"}}`})
	report := checkTestMods(t, p, "Duplicate mod test", "requires java >=21", "requires minecraft", "requires fabricloader >=0.17", "requires fabric-api", "requires other", "conflicts with other")
	if report.Issues[1].MissingID != "fabric-api" {
		t.Fatalf("missing search ID: %+v", report.Issues)
	}
	p.Loader.Type = domain.LoaderVanilla
	checkTestMods(t, p)
}

func TestModCheckNestedAndMultiLoader(t *testing.T) {
	p := domain.Profile{GameDir: t.TempDir(), MinecraftVersion: "1.20.1", Loader: domain.LoaderConfig{Type: domain.LoaderQuilt, Version: "0.20.0"}}
	lib := testArchive(t, map[string]string{"fabric.mod.json": `{"id":"embedded","version":"1.2","provides":["alias"]}`})
	for _, name := range []string{"a", "b"} {
		putTestMod(t, p, name+".jar", map[string]string{"fabric.mod.json": `{"id":"` + name + `","depends":{"fabricloader":">=0.14"},"jars":[{"file":"libs/nested.jar"}]}`, "libs/nested.jar": string(lib)})
	}
	putTestMod(t, p, "multi.jar", map[string]string{
		"quilt.mod.json":  `{"quilt_loader":{"id":"multi","depends":["a",{"id":"alias","versions":">=1"},{"id":"embedded","versions":"1.x"},{"id":"missing","optional":true},{"id":"quilt_loader","versions":">=0.19"}]}}`,
		"fabric.mod.json": `{"id":"multi","depends":{"wrong-loader":"*"}}`})
	checkTestMods(t, p)
	putTestMod(t, p, "bad.jar", map[string]string{"quilt.mod.json": `{"quilt_loader":{"id":"bad","depends":[{"id":"quilt_loader","versions":">=0.21"}]}}`})
	checkTestMods(t, p, "requires quilt_loader")
}

func TestModCheckForge(t *testing.T) {
	p := domain.Profile{GameDir: t.TempDir(), MinecraftVersion: "1.20.1", Loader: domain.LoaderConfig{Type: domain.LoaderForge, Version: "1.20.1-47.4.20"}}
	putTestMod(t, p, "forge.jar", map[string]string{"META-INF/mods.toml": `
[[mods]]
modId="test"
version="1.0"
[[dependencies.test]]
modId="forge"
versionRange="[47.1,48)"
mandatory=true
[[dependencies.test]]
modId="minecraft"
versionRange="[1.21,)"
mandatory=true
[[dependencies.test]]
modId="optional"
mandatory=false
[[dependencies.test]]
modId="serverlib"
side="SERVER"
mandatory=true
[[dependencies.test]]
modId="required_lib"
mandatory=true
`})
	putTestMod(t, p, "fabric.jar", map[string]string{"fabric.mod.json": `{"id":"fabric"}`})
	checkTestMods(t, p, "requires minecraft", "requires required_lib", "profile uses forge")
}
func TestModCheckNeoForge(t *testing.T) {
	p := domain.Profile{GameDir: t.TempDir(), MinecraftVersion: "1.21.1", Loader: domain.LoaderConfig{Type: domain.LoaderNeoForge, Version: "21.1.50"}}
	putTestMod(t, p, "neo.jar", map[string]string{"META-INF/neoforge.mods.toml": `
[[mods]]
modId="test"
[[dependencies.test]]
modId="neoforge"
versionRange="[21.1.60,)"
type="required"
[[dependencies.test]]
modId="optional"
type="optional"
`})
	checkTestMods(t, p, "requires neoforge")
}

func TestModCheckVersions(t *testing.T) {
	for _, tc := range []struct {
		version, expr string
		want          verdict
	}{
		{"1.20.1", ">=1.20 <1.21", match}, {"1.21", "[1.20,1.21)", mismatch}, {"47.1.2", "[47,)", match},
		{"47", "(,47]", match}, {"1.20.1", "[1.20.1]", match}, {"1.20.1", "1.19.x || ~1.20", match},
		{"1.1.4", "^1.0.0", match}, {"1.20.1", "1.20.x", match}, {"1.20.1", "~1.20.2", mismatch},
		{"17.0.11", ">= 21", mismatch}, {"latest", ">=3", unknown}, {"1.2-beta", ">=1.0", unknown},
		{"1.2", "unparsed || >4", unknown}, {"1.2", "[1,2),[3,4)", unknown}, {"1.2", "[", unknown},
	} {
		if got := versionMatch(tc.version, []string{tc.expr}); got != tc.want {
			t.Errorf("%s %s: got %d want %d", tc.version, tc.expr, got, tc.want)
		}
	}
}
