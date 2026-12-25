package javasvc

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// A header-only fixture is enough to check format and architecture. Never
// execute the imported files during setup.
func mesaFixture(t *testing.T, arch uint16) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("MZ")
	buf.Write(make([]byte, 58))
	buf.Write([]byte{64, 0, 0, 0, 'P', 'E', 0, 0})
	optional := pe.OptionalHeader64{Magic: 0x20b, NumberOfRvaAndSizes: 16}
	h := pe.FileHeader{Machine: arch, Characteristics: pe.IMAGE_FILE_DLL, SizeOfOptionalHeader: uint16(binary.Size(optional))}
	for _, v := range []any{h, optional} {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestMesaRuntimeIsolation(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir)
	current := filepath.Join(dir, "runtimes", "temurin-17", "current")
	bin := filepath.Join(current, "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	java := filepath.Join(bin, "java.exe")
	write(java, []byte("original"))
	write(filepath.Join(current, "release"), []byte("version 1"))
	src := t.TempDir()
	if _, err := s.MesaJava(17, java); err == nil {
		t.Fatal("missing renderer accepted")
	}
	if err := s.InstallMesa(17, java, src); err == nil {
		t.Fatal("empty folder accepted")
	}
	dll := mesaFixture(t, pe.IMAGE_FILE_MACHINE_AMD64)
	for _, name := range mesaFiles {
		write(filepath.Join(src, name), dll)
	}
	write(filepath.Join(src, "unrelated.dll"), dll)
	if err := s.InstallMesa(17, java, src); err != nil {
		t.Fatal(err)
	}
	path, err := s.MesaJava(17, java)
	if err != nil || path == java {
		t.Fatalf("Mesa Java %q: %v", path, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatal("Java was not copied")
	}
	for _, name := range mesaFiles {
		if _, err := os.Stat(filepath.Join(bin, name)); !os.IsNotExist(err) {
			t.Fatal("default runtime modified")
		}
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(path), name)); err != nil || !bytes.Equal(b, dll) {
			t.Fatal("Mesa DLL not copied")
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "unrelated.dll")); !os.IsNotExist(err) {
		t.Fatal("imported unrelated file")
	}
	if err := s.InstallMesa(17, java, src); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{[]byte("invalid"), mesaFixture(t, pe.IMAGE_FILE_MACHINE_I386)} {
		write(filepath.Join(src, mesaFiles[1]), invalid)
		if err := s.InstallMesa(17, java, src); err == nil {
			t.Fatal("invalid DLL accepted")
		}
		if got, err := s.MesaJava(17, java); err != nil || got != path {
			t.Fatal("failed setup lost previous runtime")
		}
	}
	if _, err := s.MesaJava(17, filepath.Join(src, "java.exe")); err == nil {
		t.Fatal("unmanaged Java accepted")
	}
	write(filepath.Join(current, "release"), []byte("version 2"))
	if _, err := s.MesaJava(17, java); err == nil {
		t.Fatal("stale Java accepted")
	}
}
